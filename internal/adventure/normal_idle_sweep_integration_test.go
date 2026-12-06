package adventure_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
)

// ListRuns keeps the sweep on this test's runs; the shared DB holds other tests' runs.
func (r *normalStore) ListRuns(ctx context.Context, kind string) ([]runhost.State, error) {
	runs, err := r.Store.ListRuns(ctx, kind)
	if err != nil || r.owned == nil {
		return runs, err
	}
	return slices.DeleteFunc(runs, func(s runhost.State) bool { return !r.owned[s.ID] }), nil
}

// ListIdleCandidates keeps the sweep on this test's runs without scanning unrelated shared-DB rows.
func (r *normalStore) ListIdleCandidates(ctx context.Context, kind string, cutoff time.Time, afterCursor string, limit int) ([]runhost.IdleCandidate, error) {
	if r.owned == nil {
		return r.Store.ListIdleCandidates(ctx, kind, cutoff, afterCursor, limit)
	}
	if limit <= 0 {
		return nil, nil
	}
	var items []runhost.State
	for id := range r.owned {
		run, err := r.Store.FindRun(ctx, id)
		if err != nil {
			return nil, err
		}
		if run == nil {
			continue
		}
		s := run.Host()
		if s.Kind != kind {
			continue
		}
		hasMembers := len(s.Roster) > 0
		if (hasMembers && (s.TimedOut || s.LastActivity.Before(cutoff))) || (!hasMembers && s.Retained && s.LastActivity.Before(cutoff)) {
			items = append(items, *s)
		}
	}
	slices.SortFunc(items, func(a, b runhost.State) int {
		if a.TimedOut != b.TimedOut {
			if a.TimedOut {
				return -1
			}
			return 1
		}
		if c := a.LastActivity.UTC().Compare(b.LastActivity.UTC()); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	var cPhase bool
	var cAct, cID string
	hasCursor := false
	if parts := strings.SplitN(afterCursor, "|", 3); len(parts) == 3 {
		cPhase, cAct, cID, hasCursor = parts[0] == "1", parts[1], parts[2], true
	}
	var out []runhost.IdleCandidate
	for _, s := range items {
		act := s.LastActivity.UTC().Format("2006-01-02T15:04:05.000000000")
		if hasCursor {
			if s.TimedOut && !cPhase {
				continue
			}
			if s.TimedOut == cPhase && (act < cAct || (act == cAct && s.ID <= cID)) {
				continue
			}
		}
		phase := "0"
		if s.TimedOut {
			phase = "1"
		}
		out = append(out, runhost.IdleCandidate{
			ID:         s.ID,
			Cursor:     phase + "|" + act + "|" + s.ID,
			HasMembers: len(s.Roster) > 0,
			Retained:   s.Retained,
		})
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// RetireDisposedRuns would delete other tests' rows in the shared DB; run_retention_test.go owns it.
func (r *normalStore) RetireDisposedRuns(context.Context, time.Duration, int) error { return nil }

// sweepParty enrolls both actors in a Try party in which each holds 5 conditional gold.
func sweepParty(t *testing.T) (*normalFixture, string) {
	t.Helper()
	f := newNormalFixture(t, 2)
	_, lobby := f.waitingParty(t, "try")
	c := f.actors[0]
	entry, err := f.svc.EnterParty(context.Background(), c.PlayerID, c.ID, lobby)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	f.store.owned = map[string]bool{runID: true}
	f.earn(t, runID, 0)
	return f, runID
}

func assertSweptRun(t *testing.T, f *normalFixture, deadline time.Time) {
	t.Helper()
	ctx := context.Background()
	for i, c := range f.actors {
		if active, err := f.svc.GetActorRun(ctx, c.PlayerID, c.ID); err != nil || active != nil {
			t.Fatalf("actor %d still enrolled: %+v %v", i, active, err)
		}
		facts, err := f.svc.GetActorPenalty(ctx, c.PlayerID, c.ID)
		if err != nil || facts == nil || facts.Recipient.Disposition != "timeout" || !facts.Recipient.PenaltyUntil.Equal(deadline) || facts.Recipient.TimerPending {
			t.Fatalf("actor %d penalty = %+v %v", i, facts, err)
		}
		if facts.Recipient.Pending.Gold != 0 || facts.Recipient.Conditional.Gold != 5 {
			t.Fatalf("retained stock changed: %+v", facts.Recipient)
		}
		after, err := f.chars.FindByID(ctx, c.ID)
		if err != nil || !after.PendingWake || after.Money != c.Money {
			t.Fatalf("actor %d after sweep: %+v %v", i, after, err)
		}
	}
	if got := time.Unix(0, f.penalty.deadline.Load()).UTC(); !got.Equal(deadline) {
		t.Fatalf("projected deadline = %v, want %v", got, deadline)
	}
}

// The sweep stands in for legacy's quest-list cleanup (quest.cgi:80–91): no member acts.
func TestNormalRunIdleSweep(t *testing.T) {
	f, runID := sweepParty(t)
	ctx := context.Background()

	f.clock.add(1800 * time.Second)
	if err := f.svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if r, err := f.store.FindRun(ctx, runID); err != nil || r == nil || r.TimedOut {
		t.Fatalf("run timed out at the inclusive 1800s boundary: %+v %v", r, err)
	}

	f.clock.add(time.Nanosecond)
	deadline := f.clock.Now().Add(time.Hour)
	if err := f.svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	assertSweptRun(t, f, deadline)

	calls := f.penalty.calls.Load()
	f.clock.add(time.Minute)
	if err := f.svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if f.penalty.calls.Load() != calls {
		t.Fatal("repeated sweep projected the penalty again")
	}
}

// A failed projection stays pending with its fixed deadline; the next tick completes it.
func TestNormalRunIdleSweepRetriesProjection(t *testing.T) {
	f, _ := sweepParty(t)
	ctx := context.Background()
	f.clock.add(1801 * time.Second)
	deadline := f.clock.Now().Add(time.Hour)
	f.penalty.fail.Store(true)
	if err := f.svc.SweepIdle(ctx); err == nil {
		t.Fatal("sweep hid the projection failure")
	}
	member := f.actors[1]
	if active, err := f.svc.GetActorRun(ctx, member.PlayerID, member.ID); err != nil || active == nil || !active.Recipient.TimerPending {
		t.Fatalf("failed projection not left pending: %+v %v", active, err)
	}
	f.penalty.fail.Store(false)
	f.clock.add(10 * time.Minute)
	if err := f.svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	assertSweptRun(t, f, deadline)
}

// Between phase-one timeout commit and penalty projection, a stale command
// receives ErrConflict without writing a receipt, and later recovery keeps
// the original deadline and stock.
func TestNormalRunIdleSweepRejectsStaleCommandBeforeRecovery(t *testing.T) {
	f, runID := sweepParty(t)
	ctx := context.Background()
	compete := f.idleCommand(t, runID, 1)
	f.clock.add(1801 * time.Second)
	deadline := f.clock.Now().Add(time.Hour)

	f.penalty.fail.Store(true)
	if err := f.svc.SweepIdle(ctx); err == nil {
		t.Fatal("sweep hid the projection failure")
	}
	r, err := f.store.FindRun(ctx, runID)
	if err != nil || r == nil || !r.TimedOut || r.Version != compete.Version+1 {
		t.Fatalf("run after phase-one timeout = %+v (compete v%d), err=%v", r, compete.Version, err)
	}
	if _, err := f.svc.Command(ctx, compete); !errors.Is(err, runhost.ErrConflict) {
		t.Fatalf("stale command after committed timeout = %v, want ErrConflict", err)
	}
	if receipt, err := f.store.FindRunReceipt(ctx, runID, compete.ID); err != nil || receipt != nil {
		t.Fatalf("stale command wrote receipt: %+v %v", receipt, err)
	}

	f.penalty.fail.Store(false)
	f.clock.add(10 * time.Minute)
	if err := f.svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	assertSweptRun(t, f, deadline)
}

func verifyTimeoutConflict(ctx context.Context, f *normalFixture, runID string, compete runhost.Command, deadline time.Time, cause error) error {
	receipt, err := f.store.FindRunReceipt(ctx, runID, compete.ID)
	if err != nil {
		return err
	}
	if receipt != nil {
		return fmt.Errorf("conflict after competing command applied (%+v): %w", receipt, cause)
	}
	r, err := f.store.FindRun(ctx, runID)
	if err != nil {
		return err
	}
	if r != nil {
		p := r.Recipients[compete.ActorID]
		if !r.TimedOut || r.Version <= compete.Version || p.Disposition != "timeout" || !p.PenaltyUntil.Equal(deadline) {
			return fmt.Errorf("conflict without committed timeout (timedOut=%v version=%d recipient=%+v): %w", r.TimedOut, r.Version, p, cause)
		}
		return nil
	}
	facts, err := f.svc.GetActorPenalty(ctx, compete.PlayerID, compete.ActorID)
	if err != nil {
		return err
	}
	if facts == nil || facts.RunID != runID || facts.Recipient.Disposition != "timeout" || !facts.Recipient.PenaltyUntil.Equal(deadline) {
		return fmt.Errorf("conflict after disposal without timeout penalty (%+v): %w", facts, cause)
	}
	return nil
}

func TestNormalRunIdleSweepRacesCommands(t *testing.T) {
	for _, phase := range []string{"live", "overdue"} {
		t.Run(phase, func(t *testing.T) {
			f, runID := sweepParty(t)
			ctx := context.Background()
			compete := f.idleCommand(t, runID, 1)
			if phase == "live" {
				f.clock.add(1700 * time.Second)
			} else {
				f.clock.add(1801 * time.Second)
			}
			deadline := f.clock.Now().Add(time.Hour)
			stats := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
				isCommand := (worker+op)%2 != 0
				var err error
				if !isCommand {
					err = f.svc.SweepIdle(ctx)
				} else {
					_, err = f.svc.Command(ctx, compete)
				}
				if phase == "overdue" && isCommand {
					if errors.Is(err, runhost.ErrRecovery) || errors.Is(err, runhost.ErrNotFound) || errors.Is(err, runhost.ErrForbidden) {
						return nil // the sweep disposed or timed out the run before the command
					}
					if errors.Is(err, runhost.ErrConflict) {
						return verifyTimeoutConflict(ctx, f, runID, compete, deadline, err)
					}
				}
				return err
			})
			if stats.Failures != 0 {
				t.Fatal(stats)
			}
			receipt, err := f.store.FindRunReceipt(ctx, runID, compete.ID)
			if err != nil {
				t.Fatal(err)
			}
			r, err := f.store.FindRun(ctx, runID)
			if err != nil {
				t.Fatal(err)
			}
			swept := r == nil
			if phase == "live" && (swept || receipt == nil) {
				t.Fatalf("live run swept or command lost: run=%v receipt=%v", r, receipt)
			}
			if swept == (receipt != nil) {
				t.Fatalf("want exactly one winner: swept=%v receipt=%v", swept, receipt)
			}
			if swept {
				assertSweptRun(t, f, deadline)
				return
			}
			if r.TimedOut || f.penalty.calls.Load() != 0 {
				t.Fatalf("command-won run recorded timeout: run=%+v penaltyCalls=%d", r, f.penalty.calls.Load())
			}
			for _, before := range f.actors {
				after, err := f.chars.FindByID(ctx, before.ID)
				if err != nil {
					t.Fatal(err)
				}
				if after.PendingWake {
					t.Fatalf("command-won actor %s marked PendingWake", before.ID)
				}
				recipient := r.Recipients[before.ID]
				// The earned 5 gold is credited to every living ally (_battle.cgi:199–274).
				if after.Money-before.Money+recipient.Pending.Gold+recipient.Conditional.Gold != 5 {
					t.Fatalf("asset conservation failed for %s: %+v %+v", before.ID, after, recipient)
				}
			}
		})
	}
}
