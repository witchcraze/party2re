package pvp_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type stubActivityReader map[string]time.Time

func (r stubActivityReader) LastSave(_ context.Context, characterID string) (time.Time, error) {
	return r[characterID], nil
}

func TestPvPInactivity_SleepDeadlineAnchoredToLastSave(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// Use a fixed clock anchored in the future relative to wall clock so memory timer
	// (which compares against time.Now()) records unexpired locks accurately.
	t0 := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second)
	now := t0

	charRepo := newMockCharRepo()
	roomRepo := newMemoryRoomRepository()
	transRepo := pvptest.NewMemoryTransitionRepository()
	baseTimers := timertest.NewMemoryService()
	timers := &failingTimer{Service: baseTimers}

	alice := createTestCharacter("char-a", "Alice", 500)
	bob := createTestCharacter("char-b", "Bob", 500)
	carol := createTestCharacter("char-c", "Carol", 500)
	dave := createTestCharacter("char-d", "Dave", 500)
	charRepo.add(alice)
	charRepo.add(bob)
	charRepo.add(carol)
	charRepo.add(dave)

	// Room created at t0; last room activity (RenewRoom) at t0+10m; cleanup at t0+40m+1s.
	// - Alice: last save BEFORE last room activity (t0+5m) -> deadline t0+65m (unexpired)
	// - Bob:   last save AFTER last room activity  (t0+25m) -> deadline t0+85m (unexpired)
	// - Carol: last save > 1h before cleanup       (t0-25m) -> deadline t0+35m (already elapsed at t0+40m+1s)
	// - Dave:  last save BEFORE last room activity (t0+5m), but holds an existing longer sleep (t0+180m)
	activity := stubActivityReader{
		alice.ID: t0.Add(5 * time.Minute),
		bob.ID:   t0.Add(25 * time.Minute),
		carol.ID: t0.Add(-25 * time.Minute),
		dave.ID:  t0.Add(5 * time.Minute),
	}

	svc, err := pvp.NewService(
		roomRepo,
		charRepo,
		pvptest.WithStubs(),
		pvp.WithTransitionRepository(transRepo),
		pvp.WithTimerService(timers),
		pvp.WithActivityReader(activity),
		pvp.WithClock(func() time.Time { return now }),
		pvp.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	room, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "LastSave", Bet: 100, MaxMembers: 4, TargetWins: 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{bob.ID, carol.ID, dave.ID} {
		if _, err := svc.JoinRoom(ctx, id, room.Room.ID, ""); err != nil {
			t.Fatal(err)
		}
	}

	// Advance to t0+10m and renew room activity.
	now = t0.Add(10 * time.Minute)
	if err := svc.RenewRoom(ctx, room.Room.ID, alice.ID, runhosttest.Idle{}.PublishRow); err != nil {
		t.Fatal(err)
	}

	// Pre-seed Dave with a longer sleep lock (t0+180m) that must never be shortened.
	daveLonger := t0.Add(180 * time.Minute)
	if err := baseTimers.SetLockUntil(ctx, timer.CategorySleep, dave.ID, daveLonger); err != nil {
		t.Fatal(err)
	}

	// Inject a transient timer failure on Bob during cleanup so retry freezes per-member deadlines.
	timers.failOnID = bob.ID
	timers.failErr = errors.New("valkey timeout")

	cleanupAt := t0.Add(10*time.Minute + timer.DefaultIdleTimeout + time.Second)
	now = cleanupAt
	if err := svc.SweepInactiveRooms(ctx); !errors.Is(err, timers.failErr) {
		t.Fatalf("SweepInactiveRooms err = %v, want %v", err, timers.failErr)
	}

	// Pending penalty reader reports each member's frozen per-member deadline.
	for id, want := range map[string]time.Time{
		alice.ID: t0.Add(65 * time.Minute),
		bob.ID:   t0.Add(85 * time.Minute),
		carol.ID: t0.Add(35 * time.Minute),
		dave.ID:  t0.Add(65 * time.Minute),
	} {
		got, pending, err := svc.GetPendingSleepPenalty(ctx, id)
		if err != nil || !pending || !got.Equal(want) {
			t.Fatalf("GetPendingSleepPenalty(%s) = (%s, %v, %v), want (%s, true, nil)", id, got, pending, err, want)
		}
	}

	// Advance clock and mutate last_save before retry; retry MUST reuse frozen deadlines.
	now = cleanupAt.Add(10 * time.Minute)
	activity[alice.ID] = now
	activity[bob.ID] = now
	activity[carol.ID] = now
	activity[dave.ID] = now
	timers.failErr = nil

	if err := svc.SweepInactiveRooms(ctx); err != nil {
		t.Fatalf("retry SweepInactiveRooms: %v", err)
	}

	// Every remaining member has pending_wake = true.
	for _, id := range []string{alice.ID, bob.ID, carol.ID, dave.ID} {
		c, err := charRepo.FindByID(ctx, id)
		if err != nil || !c.PendingWake {
			t.Fatalf("member %s PendingWake=%v err=%v, want true", id, c.PendingWake, err)
		}
	}

	// Carol's deadline already passed -> no sleep lock imposed.
	if locked, err := baseTimers.IsLocked(ctx, timer.CategorySleep, carol.ID); err != nil || locked {
		t.Fatalf("Carol (elapsed) IsLocked=%v err=%v, want false", locked, err)
	}

	// Alice and Bob have their frozen lastSave+1h deadlines; Dave keeps his longer sleep.
	assertApproxDeadline := func(id string, want time.Time) {
		t.Helper()
		rem, err := baseTimers.GetRemainingLock(ctx, timer.CategorySleep, id)
		if err != nil {
			t.Fatalf("GetRemainingLock(%s): %v", id, err)
		}
		got := time.Now().UTC().Add(rem)
		diff := got.Sub(want)
		if diff < -2*time.Second || diff > 2*time.Second {
			t.Fatalf("member %s deadline=%s want=%s (diff=%s)", id, got, want, diff)
		}
	}
	assertApproxDeadline(alice.ID, t0.Add(65*time.Minute))
	assertApproxDeadline(bob.ID, t0.Add(85*time.Minute))
	assertApproxDeadline(dave.ID, daveLonger)
}
