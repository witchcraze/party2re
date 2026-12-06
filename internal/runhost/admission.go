package runhost

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/economy"
)

func (s *Service[R, P]) authorize(ctx context.Context, player, actor string) error {
	if player == "" || actor == "" {
		return ErrForbidden
	}
	c, err := s.cfg.Characters.FindByID(ctx, actor)
	if err != nil {
		return err
	}
	if c.ID != actor || c.PlayerID != player {
		return ErrForbidden
	}
	return nil
}

// Enroll enrolls a.ActorID alone without creating an encounter. The caller
// retains key on retries.
// Transaction: WithRunForUpdate. Lock Order: run(0) -> characters(2, sorted) -> enrollment/recipients(8).
func (s *Service[R, P]) Enroll(ctx context.Context, player, key string, a Admission) (Receipt, error) {
	if err := s.authorize(ctx, player, a.ActorID); err != nil {
		return Receipt{}, err
	}
	if !validSoloKey(key) {
		return Receipt{}, ErrConflict
	}
	hash, err := HashPassword(a.Password)
	if err != nil {
		return Receipt{}, err
	}
	a.PasswordHash, a.Password = hash, ""
	return s.enter(ctx, player, soloAdmission(a, key))
}

func validSoloKey(key string) bool {
	return strings.TrimSpace(key) != "" && len(key) <= 128
}

func soloAdmission(a Admission, key string) Admission {
	a.Generation, a.PartyID, a.CharacterIDs, a.MaxMembers = "solo:"+a.ActorID+":"+key, "", []string{a.ActorID}, 1
	return a
}

// ReplaySolo returns only the actor's committed enrollment for the same input.
func (s *Service[R, P]) ReplaySolo(ctx context.Context, player, key string, a Admission) (*Receipt, error) {
	if !validSoloKey(key) {
		return nil, nil
	}
	omitted := a.AllowSpectatorsOmitted
	a = soloAdmission(a, key)
	a.AllowSpectatorsOmitted = false
	saved, err := s.GetRunReceipt(ctx, player, a.ActorID, s.ID(a.Generation), "enroll")
	if err != nil || saved == nil {
		return saved, err
	}
	if err := s.cfg.Room.Prepare(&a); err != nil {
		return nil, ErrConflict
	}
	cmd, err := s.enrollmentCommand(player, a)
	if err != nil {
		return nil, err
	}
	if !sameEnrollmentCommand(saved.Command, cmd, omitted) {
		return nil, ErrConflict
	}
	return saved, nil
}

// EnterParty resolves committed admission before reading the expiring lobby.
// Transaction: WithRunForUpdate, inside waiting admission coordination; SQL commit precedes lobby cleanup.
func (s *Service[R, P]) EnterParty(ctx context.Context, player, actor, partyID string) (Receipt, error) {
	if err := s.authorize(ctx, player, actor); err != nil {
		return Receipt{}, err
	}
	if partyID == "" || s.cfg.Lobby == nil {
		return Receipt{}, ErrUnavailable
	}
	generation := "party:" + partyID
	a, err := s.cfg.Store.FindAdmission(ctx, s.ID(generation))
	if err != nil {
		return Receipt{}, err
	}
	if a != nil {
		if a.ActorID != actor {
			return Receipt{}, ErrForbidden
		}
		result, err := s.enter(ctx, player, *a)
		if err == nil {
			err = s.cfg.Lobby.CleanupLobby(ctx, *a)
		}
		return result, err
	}
	var result Receipt
	err = s.cfg.Lobby.WithRoster(ctx, actor, partyID, func(ctx context.Context, a Admission) error {
		if a.PartyID != partyID || a.ActorID != actor || a.Generation != generation {
			return ErrConflict
		}
		var err error
		result, err = s.enter(ctx, player, a)
		return err
	})
	if err != nil {
		committed, readErr := s.cfg.Store.FindAdmission(ctx, s.ID(generation))
		if readErr != nil {
			return Receipt{}, errors.Join(err, readErr)
		}
		if committed == nil {
			return Receipt{}, err
		}
		if committed.ActorID != actor {
			return Receipt{}, ErrForbidden
		}
		result, err = s.enter(ctx, player, *committed)
		if err != nil {
			return Receipt{}, err
		}
	}
	a, err = s.cfg.Store.FindAdmission(ctx, s.ID(generation))
	if err != nil {
		return result, err
	}
	if a == nil {
		return result, ErrRecovery
	}
	return result, s.cfg.Lobby.CleanupLobby(ctx, *a)
}

func (s *Service[R, P]) enter(ctx context.Context, player string, a Admission) (Receipt, error) {
	a.AllowSpectatorsOmitted = false
	if err := s.cfg.Room.Prepare(&a); err != nil {
		return Receipt{}, err
	}
	if a.Speed != 3 && a.Speed != 18 && a.Speed != 25 {
		return Receipt{}, ErrConflict
	}
	if len(a.CharacterIDs) < 1 || len(a.CharacterIDs) > s.maxMembers() || a.CharacterIDs[0] != a.ActorID {
		return Receipt{}, ErrNoParticipants
	}
	if len(a.Actors) != 0 && len(a.Actors) != len(a.CharacterIDs) {
		return Receipt{}, ErrConflict
	}
	// Admission must reject duplicate/empty participants rather than deduplicate them.
	ids := slices.Clone(a.CharacterIDs)
	slices.Sort(ids)
	for i, id := range ids {
		if id == "" || (i > 0 && ids[i-1] == id) {
			return Receipt{}, ErrConflict
		}
	}
	cmd, err := s.enrollmentCommand(player, a)
	if err != nil {
		return Receipt{}, err
	}
	var result Receipt
	var release func(context.Context) error
	var rolledBack bool
	err = s.cfg.Store.WithRunForUpdate(ctx, cmd.RunID, true, func(ctx context.Context) error {
		old, err := s.cfg.Store.FindRunReceipt(ctx, cmd.RunID, cmd.ID)
		if err != nil {
			return err
		}
		if old != nil {
			if !sameEnrollmentCommand(old.Command, cmd, false) {
				return ErrConflict
			}
			result = *old
			return nil
		}
		var run R
		r := P(&run).Host()
		*r = State{ID: cmd.RunID, Encoding: 1, Version: 1, Kind: s.cfg.Kind, Admission: a, LeaderID: a.ActorID, Roster: slices.Clone(a.CharacterIDs), LastActions: map[string]time.Time{}, Recipients: map[string]Recipient{}, StartedAt: s.cfg.Clock.Now(), LastActivity: s.cfg.Clock.Now()}
		if err := economy.LockInOrder(ctx, ids, func(ctx context.Context, id string) error {
			c, err := s.cfg.Characters.FindByIDForUpdate(ctx, id)
			if err != nil {
				return err
			}
			if c.PendingWake {
				return ErrBusy
			}
			if c.Stats.HP <= 0 {
				return ErrCharacterUnconscious
			}
			if c.Tired >= 100 {
				return ErrCharacterExhausted
			}
			if id == a.ActorID && c.PlayerID != player {
				return ErrForbidden
			}
			r.Recipients[id] = Recipient{PlayerID: c.PlayerID}
			return nil
		}); err != nil {
			return err
		}
		for _, id := range ids {
			active, err := s.cfg.Store.FindActorRun(ctx, id)
			if err != nil {
				return err
			}
			if active != nil {
				return ErrBusy
			}
			if s.cfg.CheckEntry != nil {
				if err := s.cfg.CheckEntry(ctx, id); err != nil {
					return err
				}
			}
			if err := s.cfg.Room.AdmitMember(ctx, &run, id); err != nil {
				return err
			}
		}
		if a.PartyID == "" && s.cfg.Lobby != nil {
			if err := s.cfg.Lobby.CheckSoloAdmission(ctx, a.ActorID); err != nil {
				return err
			}
		}
		for i, id := range a.CharacterIDs {
			var actor corebattle.LifetimeActor
			if i < len(a.Actors) && a.Actors[i].ID != "" {
				if a.Actors[i].ID != id {
					return ErrConflict
				}
				actor = a.Actors[i].Clone()
			} else {
				var err error
				actor, err = s.cfg.Builder.BuildLifetimeActor(ctx, id, "")
				if err != nil {
					return err
				}
			}
			actor.TeamID = "allies"
			r.Battle.Actors = append(r.Battle.Actors, actor)
		}
		if release, err = s.cfg.Room.Open(ctx, &run); err != nil {
			return err
		}
		if release != nil {
			// Run compensating release inside the root transaction's rollback scope so
			// SQL row locks stay held until the Valkey token is released.
			economy.OnRollback(ctx, func(rbCtx context.Context) error {
				rolledBack = true
				rctx, cancel := context.WithTimeout(rbCtx, 5*time.Second)
				defer cancel()
				if releaseErr := release(rctx); releaseErr != nil {
					return errors.Join(ErrRecovery, releaseErr)
				}
				return nil
			})
		}
		if err := s.cfg.Store.EnrollRun(ctx, r); err != nil {
			return err
		}
		if err := s.cfg.Store.SaveRun(ctx, run, 0); err != nil {
			return err
		}
		result = Receipt{Command: cmd, Version: r.Version, Round: r.Round, Recipient: r.Recipients[a.ActorID]}
		return s.cfg.Store.SaveRunReceipt(ctx, result)
	})
	// The outer waiting-admission transaction must resolve before receipts can prove commit.
	if ctx.Value(admissionContext{}) == cmd.RunID {
		return result, err
	}
	if rolledBack {
		return Receipt{}, err
	}
	if err != nil && release != nil {
		return s.resolveRolledBackRelease(ctx, cmd, err, release)
	}
	return s.resolveReceipt(ctx, cmd, result, err)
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

// enrollmentInput always serializes allow_spectators so new receipts
// distinguish explicit false from pre-#3212 receipts that omitted the field.
type enrollmentInput struct {
	Admission
	AllowSpectators bool `json:"allow_spectators"`
}

func (s *Service[R, P]) enrollmentCommand(player string, a Admission) (Command, error) {
	// The verifier is no input identity: a replay carries no password to compare.
	a.PasswordHash = ""
	input, err := json.Marshal(enrollmentInput{Admission: a, AllowSpectators: a.AllowSpectators})
	if err != nil {
		return Command{}, err
	}
	return Command{PlayerID: player, ActorID: a.ActorID, RunID: s.ID(a.Generation), ID: "enroll", Action: "enroll", Input: string(input)}, nil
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
	return *saved, nil
}

func actorRun(r *State, actor string, now time.Time) *ActorRun {
	role := "member"
	switch {
	case r.Watching(actor):
		role = "spectator"
	case r.LeaderID == actor:
		role = "leader"
	}
	return &ActorRun{
		RunID:        r.ID,
		PartyID:      r.Admission.PartyID,
		Version:      r.Version,
		Round:        r.Round,
		LeaderID:     r.LeaderID,
		Role:         role,
		IdleDue:      now.After(r.LastActivity.Add(idleTimeout)),
		LastActivity: r.LastActivity,
		Recipient:    r.Recipients[actor],
	}
}

func (s *Service[R, P]) ownedActorRun(ctx context.Context, player, actor string) (*R, *State, error) {
	if err := s.authorize(ctx, player, actor); err != nil {
		return nil, nil, err
	}
	run, err := s.cfg.Store.FindActorRun(ctx, actor)
	if err != nil || run == nil {
		return nil, nil, err
	}
	r := P(run).Host()
	p := r.Recipients[actor]
	if !r.Enrolled(actor) {
		return nil, nil, ErrRecovery
	}
	if p.PlayerID != player {
		return nil, nil, ErrForbidden
	}
	return run, r, nil
}

func (s *Service[R, P]) GetActorRun(ctx context.Context, player, actor string) (*ActorRun, error) {
	_, r, err := s.ownedActorRun(ctx, player, actor)
	if err != nil || r == nil {
		return nil, err
	}
	return actorRun(r, actor, s.cfg.Clock.Now()), nil
}

// HasActiveRun exposes admission only; full run observations still require ownership.
func (s *Service[R, P]) HasActiveRun(ctx context.Context, actor string) (bool, error) {
	run, err := s.cfg.Store.FindActorRun(ctx, actor)
	return run != nil, err
}

// GetRunReceipt waits for an in-flight commit without advancing any game state.
// Transaction: WithRunForUpdate. Lock Order: run(0), no asset mutation.
func (s *Service[R, P]) GetRunReceipt(ctx context.Context, player, actor, runID, key string) (*Receipt, error) {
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

// ReplayParty returns the actor's committed admission after finishing the
// original lobby's cleanup. An absent receipt leaves admission to EnterParty.
func (s *Service[R, P]) ReplayParty(ctx context.Context, player, actor, partyID string) (*Receipt, error) {
	if partyID == "" || s.cfg.Lobby == nil {
		return nil, nil
	}
	runID := s.ID("party:" + partyID)
	receipt, err := s.GetRunReceipt(ctx, player, actor, runID, "enroll")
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

// HandedOffError is WithWaitingLobby's ErrBusy for a lobby whose admission
// committed; it carries the admission so the lobby can finish its cleanup.
type HandedOffError struct{ Admission Admission }

func (HandedOffError) Error() string { return ErrBusy.Error() }
func (HandedOffError) Unwrap() error { return ErrBusy }

// WithWaitingLobby serializes roster writers with the one-way SQL handoff, even
// when the Valkey coordination lease expires during an in-flight admission.
// Transaction: WithRunForUpdate. Lock Order: run(0) -> callback characters/assets(2+).
func (s *Service[R, P]) WithWaitingLobby(ctx context.Context, partyID string, fn func(context.Context) error) error {
	id := s.ID("party:" + partyID)
	return s.cfg.Store.WithRunForUpdate(ctx, id, true, func(ctx context.Context) error {
		a, err := s.cfg.Store.FindAdmission(ctx, id)
		if err != nil {
			return err
		}
		if a != nil {
			return HandedOffError{Admission: *a}
		}
		return fn(context.WithValue(ctx, admissionContext{}, id))
	})
}
