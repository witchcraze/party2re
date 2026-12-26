package pvp_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type sweepSpyRooms struct {
	pvp.RoomRepository
	mu          sync.Mutex
	lockHandler func(ctx context.Context, roomID string) error
	pruneCalls  int
	pruneCtxErr error
	attempted   []string
}

func (r *sweepSpyRooms) WithRoomLock(ctx context.Context, roomID string, fn func(context.Context) error) error {
	r.mu.Lock()
	r.attempted = append(r.attempted, roomID)
	handler := r.lockHandler
	r.mu.Unlock()
	if handler != nil {
		if err := handler(ctx, roomID); err != nil {
			return err
		}
	}
	return r.RoomRepository.WithRoomLock(ctx, roomID, fn)
}

func (r *sweepSpyRooms) PruneIndex(ctx context.Context, cutoff time.Time) error {
	r.mu.Lock()
	r.pruneCalls++
	r.pruneCtxErr = ctx.Err()
	r.mu.Unlock()
	return r.RoomRepository.PruneIndex(ctx, cutoff)
}

func TestPvPSweepInactiveRooms_CursorProgressesPastFailingBatch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	now := t0

	chars := newMockCharRepo()
	baseRooms := pvptest.NewMemoryRoomRepository()
	trans := pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())
	timers := timertest.NewMemoryService()

	failing := make(map[string]bool)
	rooms := &sweepSpyRooms{
		RoomRepository: baseRooms,
		lockHandler: func(_ context.Context, roomID string) error {
			if failing[roomID] {
				return errors.New("persistent lock failure")
			}
			return nil
		},
	}

	svc, err := pvp.NewService(rooms, chars,
		pvptest.WithStubs(),
		pvp.WithTransitionRepository(trans),
		pvp.WithTimerService(timers),
		pvp.WithClock(func() time.Time { return now }),
		pvp.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}

	roomIDs := make([]string, 0, 55)
	for i := range 55 {
		now = t0.Add(time.Duration(i) * time.Second)
		c := createTestCharacter(fmt.Sprintf("char-%03d", i), fmt.Sprintf("P%03d", i), 500)
		chars.add(c)
		created, err := svc.CreateRoom(ctx, c.ID, pvp.CreateRoomRequest{
			Name:       fmt.Sprintf("Room-%03d", i),
			Bet:        100,
			MaxMembers: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		roomIDs = append(roomIDs, created.Room.ID)
		if i < 50 {
			failing[created.Room.ID] = true
		}
	}

	now = t0.Add(time.Hour)

	// Tick 1: first 50 rooms fail; cursor advances past room 49, tail rooms are not yet swept.
	if err := svc.SweepInactiveRooms(ctx); err == nil {
		t.Fatal("tick 1 unexpectedly succeeded on failing batch")
	}
	for _, id := range roomIDs[50:] {
		if tr, _ := trans.LastTransition(ctx, id); tr.Kind == pvp.TransitionTimeout {
			t.Fatalf("tail room %s swept during tick 1", id)
		}
	}

	// Tick 2: cursor starts after room 49 and sweeps all 5 healthy tail rooms, then wraps to head.
	if err := svc.SweepInactiveRooms(ctx); err != nil {
		t.Fatalf("tick 2 error = %v", err)
	}
	for _, id := range roomIDs[50:] {
		if tr, _ := trans.LastTransition(ctx, id); tr.Kind != pvp.TransitionTimeout || tr.Pending {
			t.Fatalf("tail room %s not swept on tick 2: %+v", id, tr)
		}
	}

	// Tick 3: wrapped back to head; hits the 50 failing rooms and parks cursor at room 49.
	if err := svc.SweepInactiveRooms(ctx); err == nil {
		t.Fatal("tick 3 did not wrap back to failing head")
	}

	// Tick 4: room 0 recovers while no rooms remain past room 49; empty tail page wraps immediately in the same tick.
	failing[roomIDs[0]] = false
	if err := svc.SweepInactiveRooms(ctx); err == nil {
		t.Fatal("tick 4 should still report remaining 49 failing rooms")
	}
	if tr, _ := trans.LastTransition(ctx, roomIDs[0]); tr.Kind != pvp.TransitionTimeout || tr.Pending {
		t.Fatalf("recovered head room %s not swept on wraparound tick: %+v", roomIDs[0], tr)
	}
}

func TestPvPSweepInactiveRooms_DeadlineAndCanceledContext(t *testing.T) {
	t.Parallel()

	t.Run("pre-expired context skips rooms and PruneIndex without advancing cursor", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		t0 := time.Now().UTC().Truncate(time.Second)
		now := t0

		chars := newMockCharRepo()
		rooms := &sweepSpyRooms{RoomRepository: pvptest.NewMemoryRoomRepository()}
		trans := pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())
		timers := timertest.NewMemoryService()
		svc, err := pvp.NewService(rooms, chars,
			pvptest.WithStubs(),
			pvp.WithTransitionRepository(trans),
			pvp.WithTimerService(timers),
			pvp.WithClock(func() time.Time { return now }),
			pvp.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}

		alice := createTestCharacter("char-1", "Alice", 500)
		chars.add(alice)
		r1, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "R1", Bet: 100, MaxMembers: 2})
		if err != nil {
			t.Fatal(err)
		}

		now = t0.Add(time.Hour)
		rooms.attempted = nil
		rooms.pruneCalls = 0

		expiredCtx, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
		defer cancel()
		if err := svc.SweepInactiveRooms(expiredCtx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("pre-expired sweep error = %v, want context.DeadlineExceeded", err)
		}
		if len(rooms.attempted) != 0 {
			t.Fatalf("pre-expired sweep attempted %v, want none", rooms.attempted)
		}
		if rooms.pruneCalls != 0 {
			t.Fatalf("pre-expired sweep called PruneIndex %d times, want 0", rooms.pruneCalls)
		}

		// Next healthy tick still sweeps r1 and calls PruneIndex.
		if err := svc.SweepInactiveRooms(ctx); err != nil {
			t.Fatalf("healthy tick error = %v", err)
		}
		if tr, _ := trans.LastTransition(ctx, r1.Room.ID); tr.Kind != pvp.TransitionTimeout || tr.Pending {
			t.Fatalf("r1 not swept on healthy tick: %+v", tr)
		}
		if rooms.pruneCalls != 1 || rooms.pruneCtxErr != nil {
			t.Fatalf("PruneIndex calls=%d ctxErr=%v, want 1 and nil", rooms.pruneCalls, rooms.pruneCtxErr)
		}
	})

	t.Run("mid-loop DeadlineExceeded advances cursor past slow room and skips PruneIndex", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		t0 := time.Now().UTC().Truncate(time.Second)
		now := t0

		chars := newMockCharRepo()
		trans := pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())
		timers := timertest.NewMemoryService()
		var slowRoomID string
		var cancelTick context.CancelCauseFunc
		rooms := &sweepSpyRooms{
			RoomRepository: pvptest.NewMemoryRoomRepository(),
			lockHandler: func(_ context.Context, roomID string) error {
				if roomID == slowRoomID && cancelTick != nil {
					cancelTick(context.DeadlineExceeded)
					return context.DeadlineExceeded
				}
				return nil
			},
		}
		svc, err := pvp.NewService(rooms, chars,
			pvptest.WithStubs(),
			pvp.WithTransitionRepository(trans),
			pvp.WithTimerService(timers),
			pvp.WithClock(func() time.Time { return now }),
			pvp.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}

		alice := createTestCharacter("char-1", "Alice", 500)
		bob := createTestCharacter("char-2", "Bob", 500)
		chars.add(alice)
		chars.add(bob)
		r1, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "Slow", Bet: 100, MaxMembers: 2})
		if err != nil {
			t.Fatal(err)
		}
		now = t0.Add(time.Minute)
		r2, err := svc.CreateRoom(ctx, bob.ID, pvp.CreateRoomRequest{Name: "Fast", Bet: 100, MaxMembers: 2})
		if err != nil {
			t.Fatal(err)
		}

		slowRoomID = r1.Room.ID
		now = t0.Add(time.Hour)
		rooms.attempted = nil
		rooms.pruneCalls = 0

		tickCtx, cancel := context.WithCancelCause(ctx)
		cancelTick = cancel
		defer cancel(nil)

		if err := svc.SweepInactiveRooms(tickCtx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("tick 1 error = %v, want context.DeadlineExceeded", err)
		}
		if !slices.Equal(rooms.attempted, []string{r1.Room.ID}) {
			t.Fatalf("tick 1 attempted = %v, want [%s]", rooms.attempted, r1.Room.ID)
		}
		if rooms.pruneCalls != 0 {
			t.Fatalf("tick 1 called PruneIndex %d times on expired ctx, want 0", rooms.pruneCalls)
		}

		// Tick 2: cursor advanced past r1, so r2 is swept without retrying r1 first.
		cancelTick = nil
		rooms.attempted = nil
		if err := svc.SweepInactiveRooms(ctx); err != nil {
			t.Fatalf("tick 2 error = %v", err)
		}
		if !slices.Equal(rooms.attempted, []string{r2.Room.ID}) {
			t.Fatalf("tick 2 attempted = %v, want [%s]", rooms.attempted, r2.Room.ID)
		}
		if tr, _ := trans.LastTransition(ctx, r2.Room.ID); tr.Kind != pvp.TransitionTimeout || tr.Pending {
			t.Fatalf("r2 not swept on tick 2: %+v", tr)
		}
		if rooms.pruneCalls != 1 {
			t.Fatalf("tick 2 PruneIndex calls = %d, want 1", rooms.pruneCalls)
		}
	})

	t.Run("parent Canceled exits cleanly without PruneIndex or advancing cursor", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		t0 := time.Now().UTC().Truncate(time.Second)
		now := t0

		chars := newMockCharRepo()
		trans := pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())
		timers := timertest.NewMemoryService()
		var cancelRoomID string
		var cancelParent context.CancelFunc
		rooms := &sweepSpyRooms{
			RoomRepository: pvptest.NewMemoryRoomRepository(),
			lockHandler: func(_ context.Context, roomID string) error {
				if roomID == cancelRoomID && cancelParent != nil {
					cancelParent()
					return context.Canceled
				}
				return nil
			},
		}
		svc, err := pvp.NewService(rooms, chars,
			pvptest.WithStubs(),
			pvp.WithTransitionRepository(trans),
			pvp.WithTimerService(timers),
			pvp.WithClock(func() time.Time { return now }),
			pvp.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}

		alice := createTestCharacter("char-1", "Alice", 500)
		bob := createTestCharacter("char-2", "Bob", 500)
		chars.add(alice)
		chars.add(bob)
		r1, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "R1", Bet: 100, MaxMembers: 2})
		if err != nil {
			t.Fatal(err)
		}
		now = t0.Add(time.Minute)
		r2, err := svc.CreateRoom(ctx, bob.ID, pvp.CreateRoomRequest{Name: "R2", Bet: 100, MaxMembers: 2})
		if err != nil {
			t.Fatal(err)
		}

		cancelRoomID = r1.Room.ID
		now = t0.Add(time.Hour)
		rooms.attempted = nil
		rooms.pruneCalls = 0

		parentCtx, cancel := context.WithCancel(ctx)
		cancelParent = cancel
		defer cancel()

		if err := svc.SweepInactiveRooms(parentCtx); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled tick error = %v, want context.Canceled", err)
		}
		if rooms.pruneCalls != 0 {
			t.Fatalf("canceled tick called PruneIndex %d times, want 0", rooms.pruneCalls)
		}

		// Next tick does not skip r1 because parent cancellation is not a slow-room timeout.
		cancelParent = nil
		rooms.attempted = nil
		if err := svc.SweepInactiveRooms(ctx); err != nil {
			t.Fatalf("recovery tick error = %v", err)
		}
		if !slices.Equal(rooms.attempted, []string{r1.Room.ID, r2.Room.ID}) {
			t.Fatalf("recovery tick attempted = %v, want [%s %s]", rooms.attempted, r1.Room.ID, r2.Room.ID)
		}
		if rooms.pruneCalls != 1 {
			t.Fatalf("recovery tick PruneIndex calls = %d, want 1", rooms.pruneCalls)
		}
	})
}
