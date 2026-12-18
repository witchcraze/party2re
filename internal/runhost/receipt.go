package runhost

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
)

// DeliveryOutcome records the structured result of settling a standing Tavern delivery.
type DeliveryOutcome struct {
	ItemName string `json:"item_name"`
	Paid     bool   `json:"paid"`
}

// Receipt contains only the executing actor's result, including after exit.
type Receipt struct {
	Command      Command                    `json:"command"`
	Version      int                        `json:"version"`
	Round        int                        `json:"round"`
	Disposition  string                     `json:"disposition"`
	Box          *TreasureBox               `json:"box,omitempty"`
	Recipient    Recipient                  `json:"recipient"`
	MonsterTames []battle.MonsterTameResult `json:"monster_tames,omitempty"`
	// BlockedByStatus identifies the status that prevented room dispatch, even if it cleared.
	BlockedByStatus string           `json:"blocked_by_status,omitempty"`
	Delivery        *DeliveryOutcome `json:"delivery,omitempty"`
	// BattleSummary is the exiting member's legacy battle result summary (types 1–3).
	BattleSummary *BattleSummary `json:"battle_summary,omitempty"`
	Kick          *KickNotice    `json:"kick,omitempty"`
	KickAttempt   string         `json:"kick_attempt,omitempty"`
	// KickApplied is true only when this Command call newly committed Kick.
	KickApplied bool `json:"-"`
	// ReplayCopy is the personal Replay copy an exit froze; ReplayPending
	// reports that its publication has not completed.
	ReplayCopy    string `json:"replay_copy,omitempty"`
	ReplayPending bool   `json:"-"`
	// JoinAttempt/EnrollAttempt restore transient lobby announcements only for the committing call.
	JoinAttempt      string            `json:"join_attempt,omitempty"`
	JoinedRoomName   string            `json:"-"`
	EnrollAttempt    string            `json:"enroll_attempt,omitempty"`
	SoloAnnouncement *SoloAnnouncement `json:"-"`
}

// enrollmentInput always serializes allow_spectators so new receipts
// distinguish explicit false from pre-#3212 receipts that omitted the field.
type enrollmentInput struct {
	Admission
	AllowSpectators bool `json:"allow_spectators"`
}

func (s *Service[R, P]) enrollmentCommand(player, runID string, a Admission) (Command, error) {
	// The verifier is no input identity: a replay carries no password to compare.
	a.PasswordHash = ""
	input, err := json.Marshal(enrollmentInput{Admission: a, AllowSpectators: a.AllowSpectators})
	if err != nil {
		return Command{}, err
	}
	return Command{PlayerID: player, ActorID: a.ActorID, RunID: runID, ID: "enroll", Action: "enroll", Input: string(input)}, nil
}

func sameEnrollmentCommand(saved, cmd Command, allowSpectatorsOmitted bool) bool {
	if saved == cmd {
		return true
	}
	if cmd.Action != "enroll" {
		return false
	}
	savedMeta, cmdMeta := saved, cmd
	savedMeta.Input, cmdMeta.Input = "", ""
	if savedMeta != cmdMeta {
		return false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(saved.Input), &fields); err != nil || fields == nil {
		return false
	}
	var stored Admission
	if err := json.Unmarshal([]byte(saved.Input), &stored); err != nil {
		return false
	}
	// Pre-#3212 (and #3212 false) receipts omit allow_spectators; accept an
	// omitted Gateway flag for those receipts while keeping explicit flags
	// and current-format receipts strict.
	if _, hasFlag := fields["allow_spectators"]; !hasFlag && allowSpectatorsOmitted {
		stored.AllowSpectators = true
	}
	normalized, err := json.Marshal(enrollmentInput{Admission: stored, AllowSpectators: stored.AllowSpectators})
	if err != nil {
		return false
	}
	return string(normalized) == cmd.Input
}

func (s *Service[R, P]) resolveReceipt(ctx context.Context, cmd Command, result Receipt, cause error) (Receipt, error) {
	if cause == nil {
		return result, nil
	}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var saved *Receipt
	// Serialize the read against the transaction that may still be committing.
	err := s.cfg.Store.WithRunForUpdate(rctx, cmd.RunID, false, func(ctx context.Context) error {
		var err error
		saved, err = s.cfg.Store.FindRunReceipt(ctx, cmd.RunID, cmd.ID)
		return err
	})
	if err != nil {
		return Receipt{}, errors.Join(ErrRecovery, cause, err)
	}
	if saved == nil || !sameEnrollmentCommand(saved.Command, cmd, false) {
		return Receipt{}, cause
	}
	res := *saved
	res.KickApplied = false
	return res, nil
}

func (s *Service[R, P]) resolveRolledBackRelease(ctx context.Context, cmd Command, cause error, release func(context.Context) error) (Receipt, error) {
	if errors.Is(cause, ErrRecovery) {
		return Receipt{}, cause
	}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var saved *Receipt
	// Re-acquire the run coordination lock across receipt verification and
	// release when OnRollback was skipped (e.g. commit-time failure).
	err := s.cfg.Store.WithRunForUpdate(rctx, cmd.RunID, true, func(ctx context.Context) error {
		var err error
		saved, err = s.cfg.Store.FindRunReceipt(ctx, cmd.RunID, cmd.ID)
		if err != nil {
			return errors.Join(ErrRecovery, cause, err)
		}
		if saved != nil {
			if !sameEnrollmentCommand(saved.Command, cmd, false) {
				return cause
			}
			return nil
		}
		if releaseErr := release(rctx); releaseErr != nil {
			return errors.Join(ErrRecovery, cause, releaseErr)
		}
		return cause
	})
	if err != nil {
		return Receipt{}, err
	}
	return *saved, nil
}

// readRunReceipt waits for an in-flight commit and reads an owned receipt
// without advancing game state or resuming Replay publication.
// Transaction: WithRunForUpdate. Lock Order: run(0), no asset mutation.
func (s *Service[R, P]) readRunReceipt(ctx context.Context, player, actor, runID, key string) (*Receipt, error) {
	if err := s.authorize(ctx, player, actor); err != nil {
		return nil, err
	}
	var receipt *Receipt
	err := s.cfg.Store.WithRunForUpdate(ctx, runID, false, func(ctx context.Context) error {
		var err error
		receipt, err = s.cfg.Store.FindRunReceipt(ctx, runID, key)
		return err
	})
	if err != nil || receipt == nil {
		return receipt, err
	}
	if receipt.Command.PlayerID != player || receipt.Command.ActorID != actor {
		return nil, ErrForbidden
	}
	return receipt, nil
}

// GetRunReceipt waits for an in-flight commit without advancing any game state,
// verifies the exact command, and resumes an exit's pending Replay publication.
// Transaction: WithRunForUpdate. Lock Order: run(0), no asset mutation.
func (s *Service[R, P]) GetRunReceipt(ctx context.Context, cmd Command) (*Receipt, error) {
	receipt, err := s.readRunReceipt(ctx, cmd.PlayerID, cmd.ActorID, cmd.RunID, cmd.ID)
	if err != nil || receipt == nil {
		return receipt, err
	}
	if receipt.Command != cmd {
		return nil, ErrConflict
	}
	s.publishReplay(ctx, receipt)
	return receipt, nil
}

// ReplayParty returns the actor's committed admission after finishing the
// original lobby's cleanup. An absent receipt leaves admission to EnterParty.
func (s *Service[R, P]) ReplayParty(ctx context.Context, player, actor, partyID string) (*Receipt, error) {
	if partyID == "" || s.cfg.Lobby == nil {
		return nil, nil
	}
	runID := s.ID("party:" + partyID)
	receipt, err := s.readRunReceipt(ctx, player, actor, runID, "enroll")
	if err != nil || receipt == nil {
		return nil, err
	}
	a, err := s.cfg.Store.FindAdmission(ctx, runID)
	if err != nil {
		return nil, err
	}
	if a == nil || a.ActorID != actor || a.PartyID != partyID {
		return nil, ErrRecovery
	}
	if err := s.cfg.Lobby.CleanupLobby(ctx, *a); err != nil {
		return nil, errors.Join(ErrRecovery, err)
	}
	return receipt, nil
}
