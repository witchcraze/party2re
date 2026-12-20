package runhost

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
)

// SoloAnnouncement holds the public facts of a fresh, committed solo
// admission for its quest-lobby creation announcement (no passwords or hashes).
type SoloAnnouncement struct {
	Name        string
	StageName   string
	Speed       int
	HasPassword bool
}

// StartKeyStore maps a solo start retry identity to its committed run ID for
// the duration of retention without reusing the run ID after retirement.
type StartKeyStore interface {
	WithSoloStartForUpdate(ctx context.Context, startKey, newRunID string, fn func(context.Context, string) error) error
	FindStartKey(ctx context.Context, startKey string) (string, error)
}

// LobbyTimeoutStore checks and records waiting-lobby idle timeout settlement on
// the lobby's coordination row.
type LobbyTimeoutStore interface {
	IsLobbyTimedOut(ctx context.Context, id string) (bool, error)
	MarkLobbyTimedOut(ctx context.Context, id string) error
}

func (s *Service[R, P]) authorize(ctx context.Context, player, actor string) error {
	_, err := s.ownedCharacter(ctx, player, actor)
	return err
}

func (s *Service[R, P]) ownedCharacter(ctx context.Context, player, actor string) (corecharacter.Character, error) {
	if player == "" || actor == "" {
		return corecharacter.Character{}, ErrForbidden
	}
	c, err := s.cfg.Characters.FindByID(ctx, actor)
	if err != nil {
		return corecharacter.Character{}, err
	}
	if c.ID != actor || c.PlayerID != player {
		return corecharacter.Character{}, ErrForbidden
	}
	return c, nil
}

// Enroll enrolls a.ActorID alone without creating an encounter. The caller
// retains key on retries.
// Transaction: WithSoloStartForUpdate. Lock Order: run(0) -> characters(2, sorted) -> enrollment/recipients(8).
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
	return s.enter(ctx, player, soloAdmission(a, key), nil)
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
	runID, err := s.cfg.Store.FindStartKey(ctx, s.ID(a.Generation))
	if err != nil || runID == "" {
		return nil, err
	}
	saved, err := s.readRunReceipt(ctx, player, a.ActorID, runID, "enroll")
	if err != nil || saved == nil {
		return saved, err
	}
	if err := s.cfg.Room.Prepare(&a); err != nil {
		return nil, ErrConflict
	}
	cmd, err := s.enrollmentCommand(player, runID, a)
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
		result, err := s.enter(ctx, player, *a, nil)
		if err == nil {
			err = s.cfg.Lobby.CleanupLobby(ctx, *a)
		}
		return result, err
	}
	// Pre-read before WithRoster because WithLobbyRoster opens WithWaitingLobby's SQL lock before calling enter.
	var adoptScenes func(context.Context, string) error
	if s.cfg.WaitingScenes != nil {
		adoptScenes, err = s.cfg.WaitingScenes(ctx, partyID)
		if err != nil {
			return Receipt{}, err
		}
	}
	var result Receipt
	err = s.cfg.Lobby.WithRoster(ctx, actor, partyID, func(ctx context.Context, a Admission) error {
		if a.PartyID != partyID || a.ActorID != actor || a.Generation != generation {
			return ErrConflict
		}
		var err error
		result, err = s.enter(ctx, player, a, adoptScenes)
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
		result, err = s.enter(ctx, player, *committed, nil)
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

func (s *Service[R, P]) enter(ctx context.Context, player string, a Admission, adoptScenes func(context.Context, string) error) (Receipt, error) {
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
	cmd, err := s.enrollmentCommand(player, "", a)
	if err != nil {
		return Receipt{}, err
	}
	var result Receipt
	var release func(context.Context) error
	var rolledBack bool
	var attempt string
	var announced *SoloAnnouncement
	if a.PartyID == "" {
		attempt = id.New()
	}
	admit := func(ctx context.Context, runID string) error {
		cmd.RunID = runID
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
		if s.cfg.BattleSummary && len(a.JoinedAt) > 0 {
			r.seedBattleStartTimes(a.JoinedAt)
		}
		if a.PartyID != "" {
			// Legacy keeps one log from round 0 (_battle.cgi:20): the waiting
			// room's rows, newest first, open the run's log before the first かいし.
			var waiting []LogRow
			if s.cfg.WaitingLog != nil {
				rows, err := s.cfg.WaitingLog(ctx, a.PartyID)
				if err != nil {
					return err
				}
				waiting = make([]LogRow, 0, len(rows)+len(a.WaitingRows))
				for i := len(rows) - 1; i >= 0; i-- {
					waiting = append(waiting, LogRow{Entry: rows[i]})
				}
			}
			if len(a.WaitingRows) > 0 {
				waiting = append(waiting, a.WaitingRows...)
				slices.SortStableFunc(waiting, func(x, y LogRow) int {
					return x.OccurredAt.Compare(y.OccurredAt)
				})
			}
			if len(waiting) > 0 {
				r.writeLog(s.logLimit(), waiting...)
			}
			r.Admission.WaitingRows = nil
		}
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
		if a.PartyID != "" && adoptScenes != nil {
			if err := adoptScenes(ctx, cmd.RunID); err != nil {
				return err
			}
		}
		result = Receipt{Command: cmd, Version: r.Version, Round: r.Round, Recipient: r.Recipients[a.ActorID], EnrollAttempt: attempt}
		if attempt != "" {
			announced = &SoloAnnouncement{
				Name:        r.Admission.Name,
				StageName:   r.Admission.StageName,
				Speed:       r.Admission.Speed,
				HasPassword: r.Admission.PasswordHash != "",
			}
		}
		return s.cfg.Store.SaveRunReceipt(ctx, result)
	}
	if a.PartyID == "" {
		// Every solo start after retirement gets a new run ID; startKey deduplicates retries within retention.
		startKey := s.ID(a.Generation)
		newRunID := s.ID(a.Generation + ":" + id.New())
		err = s.cfg.Store.WithSoloStartForUpdate(ctx, startKey, newRunID, admit)
	} else {
		runID := s.ID(a.Generation)
		err = s.cfg.Store.WithRunForUpdate(ctx, runID, true, func(ctx context.Context) error {
			return admit(ctx, runID)
		})
	}
	// The outer waiting-admission transaction must resolve before receipts can prove commit.
	if cmd.RunID != "" && ctx.Value(admissionContext{}) == cmd.RunID {
		return result, err
	}
	if rolledBack || cmd.RunID == "" {
		return Receipt{}, err
	}
	var resolved Receipt
	if err != nil && release != nil {
		resolved, err = s.resolveRolledBackRelease(ctx, cmd, err, release)
	} else {
		resolved, err = s.resolveReceipt(ctx, cmd, result, err)
	}
	if err != nil {
		return Receipt{}, err
	}
	if attempt != "" && resolved.EnrollAttempt == attempt {
		resolved.SoloAnnouncement = announced
	}
	return resolved, nil
}

func actorRun(r *State, actor string, now time.Time) *ActorRun {
	role := RoleMember
	switch {
	case r.Watching(actor):
		role = RoleSpectator
	case r.LeaderID == actor:
		role = RoleLeader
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

// HandedOffError is WithWaitingLobby's ErrBusy for a lobby whose admission
// committed; it carries the admission so the lobby can finish its cleanup.
type HandedOffError struct{ Admission Admission }

func (HandedOffError) Error() string { return ErrBusy.Error() }
func (HandedOffError) Unwrap() error { return ErrBusy }

// ErrLobbyTimedOut is WithWaitingLobby's ErrBusy for a lobby whose idle timeout
// already committed on its coordination row and only awaits Valkey cleanup.
var ErrLobbyTimedOut = fmt.Errorf("waiting lobby timed out: %w", ErrBusy)

type lobbyTimeoutMarkerKey struct{}

// MarkWaitingLobbyTimedOut records waiting-lobby timeout settlement on the
// locked coordination row inside a WithWaitingLobby transaction.
func MarkWaitingLobbyTimedOut(ctx context.Context) error {
	mark, ok := ctx.Value(lobbyTimeoutMarkerKey{}).(func(context.Context) error)
	if !ok {
		return nil
	}
	return mark(ctx)
}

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
		timedOut, err := s.cfg.Store.IsLobbyTimedOut(ctx, id)
		if err != nil {
			return err
		}
		if timedOut {
			return ErrLobbyTimedOut
		}
		ctx = context.WithValue(ctx, admissionContext{}, id)
		ctx = context.WithValue(ctx, lobbyTimeoutMarkerKey{}, func(ctx context.Context) error {
			return s.cfg.Store.MarkLobbyTimedOut(ctx, id)
		})
		return fn(ctx)
	})
}
