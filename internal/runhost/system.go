package runhost

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
)

// Open opens a system-owned run with no members and no character leader
// (vs_monster.cgi make_vs_king): init sets the room's own state, such as its
// enemies. While a live run holds slot, Open returns that run instead.
// Transaction: WithRunForUpdate. Lock Order: runs(0); no character locks.
func (s *Service[R, P]) Open(ctx context.Context, slot string, a Admission, init func(*R)) (string, error) {
	if s.cfg.SystemRoom == nil {
		return "", ErrMissingDependency
	}
	if strings.TrimSpace(slot) == "" || len(slot) > 128 {
		return "", ErrUnavailable
	}
	if live, err := s.cfg.Store.FindSlot(ctx, slot); err != nil || live != "" {
		return live, err
	}
	// Every opening is a new identity, so a reopened room never inherits receipts or recipients.
	a.Generation = "system:" + slot + ":" + id.New()
	a.PartyID, a.ActorID, a.CharacterIDs, a.Actors = "", "", nil, nil
	runID := s.ID(a.Generation)
	err := s.cfg.Store.WithRunForUpdate(ctx, runID, true, func(ctx context.Context) error {
		var run R
		now := s.cfg.Clock.Now()
		*P(&run).Host() = State{ID: runID, Encoding: 1, Version: 1, Kind: s.cfg.Kind, Admission: a, LastActions: map[string]time.Time{}, Recipients: map[string]Recipient{}, StartedAt: now, LastActivity: now, Retained: true}
		if init != nil {
			init(&run)
		}
		return s.cfg.Store.OpenRun(ctx, run, slot)
	})
	if errors.Is(err, ErrConflict) {
		// A concurrent opening committed first; its run is the room.
		live, findErr := s.cfg.Store.FindSlot(ctx, slot)
		if findErr != nil || live == "" {
			return "", errors.Join(err, findErr)
		}
		return live, nil
	}
	if err != nil {
		return "", err
	}
	return runID, nil
}

// FindSlot reads the live run holding slot without changing it.
func (s *Service[R, P]) FindSlot(ctx context.Context, slot string) (*R, error) {
	runID, err := s.cfg.Store.FindSlot(ctx, slot)
	if err != nil || runID == "" {
		return nil, err
	}
	return s.cfg.Store.FindRun(ctx, runID)
}

// Join admits actor into runID's running battle as a new ally (quest.cgi
// add_member, type 6). key is the caller-retained request identity: a retry
// returns the committed receipt and never repeats the room's join effects.
// Joining is not room activity; legacy add_member never writes the room log.
// Transaction: WithRunForUpdate. Lock Order: runs(0) -> characters(2) -> enrollment/recipients(8).
func (s *Service[R, P]) Join(ctx context.Context, player, actor, runID, key string) (Receipt, error) {
	if s.cfg.SystemRoom == nil {
		return Receipt{}, ErrMissingDependency
	}
	if err := s.authorize(ctx, player, actor); err != nil {
		return Receipt{}, err
	}
	if strings.TrimSpace(key) == "" || len(key) > 128 || runID == "" {
		return Receipt{}, ErrConflict
	}
	cmd := Command{PlayerID: player, ActorID: actor, RunID: runID, ID: key, Action: "join"}
	attempt := id.New()
	var result Receipt
	var roomName string
	err := s.cfg.Store.WithRunForUpdate(ctx, runID, false, func(ctx context.Context) error {
		roomName = ""
		old, err := s.cfg.Store.FindRunReceipt(ctx, runID, key)
		if err != nil {
			return err
		}
		if old != nil {
			if old.Command.PlayerID != player || old.Command.ActorID != actor {
				return ErrForbidden
			}
			if old.Command != cmd {
				return ErrConflict
			}
			result = *old
			return nil
		}
		run, err := s.cfg.Store.FindRun(ctx, runID)
		if err != nil {
			return err
		}
		if run == nil {
			return ErrNotFound
		}
		r := P(run).Host()
		// Another kind's run is no room of this kind to join.
		if r.Kind != s.cfg.Kind {
			return ErrNotFound
		}
		if r.Encoding != 1 || r.TimedOut {
			return ErrRecovery
		}
		if slices.Contains(r.Roster, actor) {
			return ErrBusy
		}
		// add_member refuses a name the room still lists (quest.cgi:977).
		if r.HoldsPlace(actor) {
			return ErrPlaceHeld
		}
		if r.Occupied() >= s.maxMembers() {
			return ErrRoomFull
		}
		// JoinRun replaces exited or removed recipients and carries their
		// unreleased earnings over (legacy stock.cgi outlives the room).
		if left, ok := r.Recipients[actor]; ok && (left.Disposition != "exit" && left.Disposition != DispositionRemoved || left.Conditional != (Earnings{})) {
			return ErrConflict
		}
		c, err := s.cfg.Characters.FindByIDForUpdate(ctx, actor)
		if err != nil {
			return err
		}
		switch {
		case c.PlayerID != player:
			return ErrForbidden
		case c.PendingWake:
			return ErrBusy
		case c.Stats.HP <= 0:
			return ErrCharacterUnconscious
		case c.Tired >= 100:
			return ErrCharacterExhausted
		}
		active, err := s.cfg.Store.FindActorRun(ctx, actor)
		if err != nil {
			return err
		}
		if active != nil {
			return ErrBusy
		}
		if err := s.cfg.CheckEntry(ctx, actor); err != nil {
			return err
		}
		if err := s.cfg.SystemRoom.Join(run, &c); err != nil {
			return err
		}
		if err := s.cfg.Characters.Update(ctx, c); err != nil {
			return err
		}
		a, err := s.cfg.Builder.BuildLifetimeActor(ctx, actor, "")
		if err != nil {
			return err
		}
		a.TeamID = "allies"
		r.Battle.Actors = append(r.Battle.Actors, a)
		r.Roster = append(r.Roster, actor)
		joined, err := s.cfg.Store.JoinRun(ctx, runID, actor, len(r.Roster)-1, Recipient{PlayerID: player})
		if err != nil {
			return err
		}
		r.Recipients[actor] = joined
		// A joiner's battle row is new (get_battle_line), so no earlier action time carries over.
		delete(r.LastActions, actor)
		version := r.Version
		r.Version++
		if err := s.cfg.Store.SaveRun(ctx, *run, version); err != nil {
			return err
		}
		result = Receipt{Command: cmd, Version: r.Version, Round: r.Round, Recipient: r.Recipients[actor], JoinAttempt: attempt}
		roomName = r.Admission.Name
		return s.cfg.Store.SaveRunReceipt(ctx, result)
	})
	resolved, err := s.resolveReceipt(ctx, cmd, result, err)
	if err != nil {
		return Receipt{}, err
	}
	if resolved.JoinAttempt == attempt {
		resolved.JoinedRoomName = roomName
	}
	return resolved, nil
}

// disposeIdle deletes a retained run that has had no members and no room
// activity for the idle timeout (quest.cgi:86–90). A run with members keeps
// its member-requested timeout, which applies their penalties.
// Transaction: WithRunForUpdate. Lock Order: runs(0); no character locks.
func (s *Service[R, P]) disposeIdle(ctx context.Context, runID string) error {
	return s.cfg.Store.WithRunForUpdate(ctx, runID, false, func(ctx context.Context) error {
		run, err := s.cfg.Store.FindRun(ctx, runID)
		if err != nil || run == nil {
			return err
		}
		r := P(run).Host()
		if len(r.Roster) > 0 || !s.cfg.Clock.Now().After(r.LastActivity.Add(s.cfg.Idle.Timeout)) {
			return ErrConflict
		}
		version := r.Version
		r.Version++
		r.Retained = false
		if err := s.saveReleasedWatchers(ctx, r); err != nil {
			return err
		}
		return s.cfg.Store.SaveRun(ctx, *run, version)
	})
}

// sweepBatchLimit bounds the rooms one scheduled sweep tick cleans up.
const sweepBatchLimit = 50

// retention keeps a disposed run's receipts for late acknowledgement recovery
// (decision #2891), and at least for the lobby safety TTL, so a stale lobby cannot
// re-admit into a retired run identity, and long enough for overnight retries.
const retention = 24 * time.Hour

// retireBatchLimit bounds the runs and receipts one sweep tick retires.
const retireBatchLimit = 500

func (s *Service[R, P]) getSweepAfter() string {
	if p := s.sweepAfter.Load(); p != nil {
		return *p
	}
	return ""
}

func (s *Service[R, P]) setSweepAfter(id string) {
	if id == "" {
		s.sweepAfter.Store(nil)
		return
	}
	s.sweepAfter.Store(&id)
}

// SweepIdle cleans up this kind's idle rooms without a member command, standing in
// for legacy's cleanup on every quest-list view (quest.cgi:80–91, auto_delete_quest
// 172–184) because GET stays read-only. It also finishes timeouts whose penalty
// projection failed, then retires one batch of runs disposed past retention. Each
// room is re-checked under its run lock, so racing commands and repeated sweeps are safe.
func (s *Service[R, P]) SweepIdle(ctx context.Context) error {
	cutoff := s.cfg.Clock.Now().Add(-s.cfg.Idle.Timeout)
	after := s.getSweepAfter()
	candidates, err := s.cfg.Store.ListIdleCandidates(ctx, s.cfg.Kind, cutoff, after, sweepBatchLimit)
	if err == nil && len(candidates) == 0 && after != "" {
		s.setSweepAfter("")
		candidates, err = s.cfg.Store.ListIdleCandidates(ctx, s.cfg.Kind, cutoff, "", sweepBatchLimit)
	}
	if err != nil {
		return err
	}
	var errs []error
	completed := true
	lastCursor := ""
	advance := func(c IdleCandidate) {
		if c.Cursor != "" {
			lastCursor = c.Cursor
		} else {
			lastCursor = c.ID
		}
	}
	for _, c := range candidates {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			completed = false
			break
		}
		var err error
		switch {
		case c.HasMembers:
			err = s.timeoutIdle(ctx, c.ID)
		case c.Retained:
			err = s.disposeIdle(ctx, c.ID)
		default:
			advance(c)
			continue
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			if errors.Is(err, context.DeadlineExceeded) {
				advance(c)
			}
			errs = append(errs, fmt.Errorf("run %s: %w", c.ID, err))
			completed = false
			break
		}
		advance(c)
		// ErrConflict: a racing command renewed or finished the room first.
		if err != nil && !errors.Is(err, ErrConflict) {
			errs = append(errs, fmt.Errorf("run %s: %w", c.ID, err))
		}
	}
	if completed && len(candidates) < sweepBatchLimit {
		s.setSweepAfter("")
	} else if lastCursor != "" {
		s.setSweepAfter(lastCursor)
	}
	if ctx.Err() == nil {
		if err := s.cfg.Store.RetireDisposedRuns(ctx, max(retention, s.cfg.Idle.SafetyTTL()), retireBatchLimit); err != nil {
			errs = append(errs, fmt.Errorf("retire disposed runs: %w", err))
		}
	}
	return errors.Join(errs...)
}

// timeoutIdle commits the idle timeout a member's cleanup command would, then
// projects its fixed penalties.
// Transaction: WithRunForUpdate. Lock Order: runs(0) -> characters(2, sorted) -> recipients(8).
func (s *Service[R, P]) timeoutIdle(ctx context.Context, runID string) error {
	err := s.cfg.Store.WithRunForUpdate(ctx, runID, false, func(ctx context.Context) error {
		run, err := s.cfg.Store.FindRun(ctx, runID)
		if err != nil || run == nil {
			return err
		}
		r := P(run).Host()
		if r.TimedOut || len(r.Roster) == 0 {
			return nil
		}
		now := s.cfg.Clock.Now()
		if !now.After(r.LastActivity.Add(s.cfg.Idle.Timeout)) {
			return ErrConflict
		}
		ctx = commandContext(ctx, r.ID)
		var alive []string
		if err := economy.LockInOrder(ctx, r.Roster, func(ctx context.Context, id string) error {
			if _, err := s.cfg.Characters.FindByIDForUpdate(ctx, id); errors.Is(err, corecharacter.ErrNotFound) {
				return nil // a deleted member is skipped (system.cgi regist_you_data)
			} else if err != nil {
				return err
			}
			alive = append(alive, id)
			return nil
		}); err != nil {
			return err
		}
		if err := s.timeout(ctx, run, now); err != nil {
			return err
		}
		version := r.Version
		r.Version++
		for _, id := range alive {
			if err := s.cfg.Store.SaveRunRecipient(ctx, r.ID, id, r.Recipients[id]); err != nil {
				return err
			}
		}
		if err := s.saveReleasedWatchers(ctx, r); err != nil {
			return err
		}
		return s.cfg.Store.SaveRun(ctx, *run, version)
	})
	if err != nil {
		return err
	}
	return s.recoverTimeout(ctx, runID, nil)
}

func (s *Service[R, P]) saveReleasedWatchers(ctx context.Context, r *State) error {
	for _, id := range r.releaseWatchers() {
		if _, err := s.cfg.Characters.FindByID(ctx, id); errors.Is(err, corecharacter.ErrNotFound) {
			continue // a deleted watcher is skipped (system.cgi regist_you_data)
		} else if err != nil {
			return err
		}
		if err := s.cfg.Store.SaveRunRecipient(ctx, r.ID, id, r.Recipients[id]); err != nil {
			return err
		}
	}
	return nil
}
