package gvg

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/placelog"
)

// ActionWaitWriter imposes the kick's legacy action wait.
type ActionWaitWriter interface {
	ImposeActionWaitUntil(ctx context.Context, characterID string, until time.Time) error
}

// WithActionWait configures the kick wait writer.
func WithActionWait(writer ActionWaitWriter) Option {
	return func(s *Service) {
		s.actionWait = writer
	}
}

// WithKickWait overrides timer.DefaultKickWait for new kicks; a non-positive wait is ignored.
func WithKickWait(wait time.Duration) Option {
	return func(s *Service) {
		if wait > 0 {
			s.kickWait = wait
		}
	}
}

// WithKickLog configures the publisher of a kick's lobby and room rows.
func WithKickLog(publish placelog.KickPublisher) Option {
	return func(s *Service) {
		s.publishKick = publish
	}
}

type kickPublication struct {
	LeaderID, TargetID, JoinID string
	OccurredAt, Until          time.Time
	Result                     KickResult
}

type kickReceipt struct {
	kickPublication
	// AwaitingRetry keeps the outcome of a kick another command completed for
	// the leader's retry, even after the target rejoins.
	AwaitingRetry bool `json:",omitempty"`
}

// expiry is that of the room saved with the kick, so the claim on the rows
// outlasts every room that still names it.
func (r kickReceipt) expiry(safetyTTL time.Duration) time.Time { return r.OccurredAt.Add(safetyTTL) }

// KickMember is the leader's pre-start ＠きっく (_skill.cgi:796–837). Under the
// room lock and the run host's waiting-lobby boundary it removes the target
// with the kick wait. Unlike ＠にげる it settles no exit and keeps
// the target's join GP in the pool. A committed first かいし rejects it.
// Transaction: WithWaitingLobby. Lock Order: runs(0) -> gvg_exit_claims(0) -> characters(2).
func (s *Service) KickMember(ctx context.Context, roomID, leaderID, targetID string) (KickResult, error) {
	result, err := s.kickMember(ctx, roomID, leaderID, targetID, false)
	if err != nil {
		return KickResult{}, err
	}
	return *result, nil
}

// ReplayKick returns an owned kick outcome even when the leader has left the lobby.
func (s *Service) ReplayKick(ctx context.Context, roomID, leaderID, targetID string) (*KickResult, error) {
	return s.kickMember(ctx, roomID, leaderID, targetID, true)
}

func (s *Service) kickMember(ctx context.Context, roomID, leaderID, targetID string, replayOnly bool) (*KickResult, error) {
	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return nil, ErrRoomNotFound
	}
	var result *KickResult
	err := s.withRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		if replayOnly {
			detail, err := s.repo.GetRoom(lockedCtx, roomID)
			if err != nil && !errors.Is(err, ErrRoomNotFound) {
				return err
			}
			if err != nil || !matchesKick(detail.Room.kick, leaderID, targetID) {
				result, err = s.readKickResult(lockedCtx, roomID, leaderID, targetID, detail.Members)
				return err
			}
		}
		err := s.withWaitingLobby(lockedCtx, roomID, func(ctx context.Context) error {
			detail, err := s.repo.GetRoom(ctx, roomID)
			if err != nil {
				return err
			}
			if matchesKick(detail.Room.kick, leaderID, targetID) {
				completed, _, err := s.finishKick(ctx, &detail, false)
				if err != nil {
					return err
				}
				result = s.reportKickResult(ctx, roomID, completed, detail.Members)
			} else {
				result, err = s.readKickResult(ctx, roomID, leaderID, targetID, detail.Members)
			}
			if result != nil || err != nil || replayOnly {
				return err
			}
			if _, err := s.recoverCommittedDepartures(ctx, &detail, ""); err != nil {
				return err
			}
			// Legacy sets each message in turn, so the last failing check wins.
			switch {
			case detail.Room.Status != StatusRecruiting || detail.Room.Round > 0:
				return ErrMatchAlreadyStarted
			case detail.Room.LeaderCharacterID != leaderID:
				return ErrNotRoomLeader
			case targetID == leaderID:
				return ErrCannotKickSelf
			}
			target, found := findMember(detail.Members, targetID)
			if !found {
				return ErrCharacterNotInRoom
			}
			leader, _ := findMember(detail.Members, leaderID)
			now := time.Now().UTC()
			detail.Room.kick = &kickPublication{
				LeaderID: leaderID, TargetID: targetID, JoinID: target.JoinID,
				OccurredAt: now, Until: now.Add(s.kickWait),
				Result: KickResult{RoomName: detail.Room.Name, LeaderName: detail.Room.LeaderName, LeaderColor: leader.characterColor, TargetName: target.CharacterName},
			}
			removeMemberAndTransferLeader(&detail, targetID, false)
			detail.Room.UpdatedAt = now
			if err := s.repo.SaveRoom(ctx, detail.Room, detail.Members); err != nil {
				return fmt.Errorf("publish gvg kick roster: %w", err)
			}
			completed, _, err := s.finishKick(ctx, &detail, false)
			if err != nil {
				return err
			}
			result = s.reportKickResult(ctx, roomID, completed, detail.Members)
			return nil
		})
		if errors.Is(err, errHandedOff) || errors.Is(err, ErrRoomNotFound) {
			var readErr error
			result, readErr = s.readKickResult(lockedCtx, roomID, leaderID, targetID, nil)
			if result != nil || readErr != nil || replayOnly {
				return readErr
			}
		}
		if errors.Is(err, errHandedOff) {
			return ErrMatchAlreadyStarted
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) getKickReceipt(ctx context.Context, roomID, targetID string) (kickReceipt, error) {
	if repo, ok := unwrapRepo[kickReceiptRepository](s.repo); ok {
		return repo.getKickReceipt(ctx, roomID, targetID)
	}
	return kickReceipt{}, ErrInvalidDependencies
}

func (s *Service) saveKickReceipt(ctx context.Context, roomID string, receipt kickReceipt) error {
	if repo, ok := unwrapRepo[kickReceiptRepository](s.repo); ok {
		return repo.saveKickReceipt(ctx, roomID, receipt)
	}
	return ErrInvalidDependencies
}

// finishKick completes the pending publication and reports whether this call
// did. The receipt is the once-only claim on the kick's log rows, which are in
// the waiting room's log before a first かいし copies it.
func (s *Service) finishKick(ctx context.Context, detail *RoomDetail, awaitingRetry bool) (kickReceipt, bool, error) {
	pending := detail.Room.kick
	if pending == nil {
		return kickReceipt{}, false, nil
	}
	roomID := detail.Room.ID
	receipt, err := s.getKickReceipt(ctx, roomID, pending.TargetID)
	if err != nil {
		return kickReceipt{}, false, err
	}
	completed := receipt.JoinID != pending.JoinID
	if completed {
		mapped, err := s.repo.GetCharacterRoom(ctx, pending.TargetID)
		if err != nil && !errors.Is(err, ErrRoomNotFound) {
			return kickReceipt{}, false, err
		}
		if _, present := findMember(detail.Members, pending.TargetID); !present && (mapped == "" || mapped == roomID) {
			if err := s.actionWait.ImposeActionWaitUntil(ctx, pending.TargetID, pending.Until); err != nil {
				return kickReceipt{}, false, err
			}
			if err := s.repo.DeleteCharacterRoom(ctx, pending.TargetID, roomID); err != nil {
				return kickReceipt{}, false, err
			}
		}
		receipt = kickReceipt{kickPublication: *pending, AwaitingRetry: awaitingRetry}
		if err := s.saveKickReceipt(ctx, roomID, receipt); err != nil {
			return kickReceipt{}, false, err
		}
		s.publishKick(ctx, placelog.Kick{
			Lobby:       placelog.QuestLobbyPlace,
			Room:        placelog.Place{Kind: placelog.KindQuestRoom, ID: roomID},
			RoomName:    pending.Result.RoomName,
			LeaderID:    pending.LeaderID,
			LeaderName:  pending.Result.LeaderName,
			LeaderColor: pending.Result.LeaderColor,
			TargetID:    pending.TargetID,
			TargetName:  pending.Result.TargetName,
			OccurredAt:  pending.OccurredAt,
		})
	}
	detail.Room.kick = nil
	return receipt, completed, nil
}

func matchesKick(kick *kickPublication, leaderID, targetID string) bool {
	return kick != nil && kick.JoinID != "" && kick.LeaderID == leaderID && kick.TargetID == targetID
}

func (s *Service) readKickResult(ctx context.Context, roomID, leaderID, targetID string, members []GvGMember) (*KickResult, error) {
	receipt, err := s.getKickReceipt(ctx, roomID, targetID)
	if err != nil || !matchesKick(&receipt.kickPublication, leaderID, targetID) {
		return nil, err
	}
	return s.reportKickResult(ctx, roomID, receipt, members), nil
}

func (s *Service) reportKickResult(ctx context.Context, roomID string, receipt kickReceipt, members []GvGMember) *KickResult {
	// An interrupted publication can still belong to the leader's retry after a rejoin.
	if _, present := findMember(members, receipt.TargetID); present && !receipt.AwaitingRetry {
		return nil
	}
	if receipt.AwaitingRetry {
		receipt.AwaitingRetry = false
		if err := s.saveKickReceipt(ctx, roomID, receipt); err != nil {
			// The kick has committed; only a rejoined target could meet this outcome again.
			slog.WarnContext(ctx, "gvg kick retry claim failed", slog.Any("error", err))
		}
	}
	return &receipt.Result
}
