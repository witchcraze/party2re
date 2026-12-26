package pvp_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
)

// ownedSweepStore keeps the sweep on this test's rooms; the shared DB may hold other tests' rooms.
type ownedSweepStore struct {
	pvp.TransitionRepository
	owned map[string]bool
}

func (s ownedSweepStore) ListOverdueRooms(ctx context.Context, cutoff time.Time, after pvp.OverdueCursor, limit int) ([]pvp.OverdueCursor, error) {
	var owned []pvp.OverdueCursor
	cursor := after
	for len(owned) < limit {
		page, err := s.TransitionRepository.ListOverdueRooms(ctx, cutoff, cursor, 1000)
		if err != nil {
			return nil, err
		}
		for _, item := range page {
			if s.owned[item.RoomID] {
				owned = append(owned, item)
				if len(owned) == limit {
					return owned, nil
				}
			}
		}
		if len(page) < 1000 {
			break
		}
		cursor = page[len(page)-1]
	}
	return owned, nil
}

func newSweepFixture(t *testing.T) (*transitionFixture, *atomic.Int64, *faultTimer, time.Time) {
	t.Helper()
	f := newTransitionFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	timers := &faultTimer{Service: timer.NewService(f.client), err: errors.New("sleep timer unavailable")}
	cleanupSleepTimers(t, timers.Service, f.leader.ID, f.member.ID)
	clock := &atomic.Int64{}
	clock.Store(now.UnixNano())
	svc, err := pvp.NewService(f.rooms, f.chars,
		pvptest.WithStubs(),
		pvp.WithTransactionProvider(database.NewTransactionProvider(f.db)),
		pvp.WithTransitionRepository(ownedSweepStore{TransitionRepository: f.store, owned: f.roomIDs}),
		pvp.WithTimerService(timers),
		pvp.WithClock(func() time.Time { return time.Unix(0, clock.Load()).UTC() }),
	)
	if err != nil {
		t.Fatal(err)
	}
	f.service = svc
	room, err := svc.CreateRoom(ctx, f.leader.ID, pvp.CreateRoomRequest{Name: "SweepIdle", Bet: 100, MaxMembers: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.room = room
	f.roomIDs[room.Room.ID] = true
	if _, err := svc.JoinRoom(ctx, f.member.ID, room.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	return f, clock, timers, now
}

func assertSweptTimeout(t *testing.T, f *transitionFixture, timeoutAt time.Time) {
	t.Helper()
	ctx := context.Background()
	assertPvPForfeited(t, f)
	tr, err := f.store.LastTransition(ctx, f.room.Room.ID)
	wantUntil := timeoutAt.Add(timer.DefaultIdleSleep)
	if err != nil || tr.Pending || tr.Kind != pvp.TransitionTimeout || tr.Detail.Room.Status != pvp.StatusDisbanded || !tr.PenaltyUntil.Equal(wantUntil) {
		t.Fatalf("unexpected timeout transition: %+v %v", tr, err)
	}
	for _, actor := range []string{f.leader.ID, f.member.ID} {
		c, err := f.chars.FindByID(ctx, actor)
		if err != nil || !c.PendingWake {
			t.Fatalf("actor %s missing PendingWake: %v", actor, err)
		}
		if exp := pexpireAt(t, f.client, timer.PrefixTimer+timer.CategorySleep+":"+actor); exp != wantUntil.UnixMilli() {
			t.Fatalf("actor %s sleep deadline=%d, want %d", actor, exp, wantUntil.UnixMilli())
		}
		if claim, err := f.service.GetCharacterClaim(ctx, actor); err != nil || claim != "" {
			t.Fatalf("actor %s retained claim: %q %v", actor, claim, err)
		}
	}
}

// The sweep stands in for legacy's quest-list cleanup (quest.cgi:80-91): no member acts.
func TestPvPSweepInactiveRoomsIntegration(t *testing.T) {
	t.Parallel()
	f, clock, _, now := newSweepFixture(t)
	ctx := context.Background()

	clock.Store(now.Add(timer.DefaultIdleTimeout).UnixNano())
	if err := f.service.SweepInactiveRooms(ctx); err != nil {
		t.Fatal(err)
	}
	if tr, err := f.store.LastTransition(ctx, f.room.Room.ID); err != nil || tr.Kind == pvp.TransitionTimeout {
		t.Fatalf("room timed out at the inclusive 1800s boundary: %+v %v", tr, err)
	}

	timeoutAt := now.Add(timer.DefaultIdleTimeout + time.Second)
	clock.Store(timeoutAt.UnixNano())
	if err := f.service.SweepInactiveRooms(ctx); err != nil {
		t.Fatal(err)
	}
	assertSweptTimeout(t, f, timeoutAt)
	if _, err := f.rooms.GetRoom(ctx, f.room.Room.ID); !errors.Is(err, pvp.ErrRoomNotFound) {
		t.Fatalf("swept room still published: %v", err)
	}

	before, _ := f.store.LastTransition(ctx, f.room.Room.ID)
	clock.Store(timeoutAt.Add(time.Minute).UnixNano())
	if err := f.service.SweepInactiveRooms(ctx); err != nil {
		t.Fatal(err)
	}
	if after, err := f.store.LastTransition(ctx, f.room.Room.ID); err != nil || after.Version != before.Version {
		t.Fatalf("repeated sweep changed the room: %d -> %+v %v", before.Version, after, err)
	}
	assertSweptTimeout(t, f, timeoutAt)
}

func TestPvPSweepRacesLiveMutationsIntegration(t *testing.T) {
	t.Parallel()
	f, clock, _, now := newSweepFixture(t)
	// Without a deadline, the contended room lock gives up after its 5s fallback.
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	roomID := f.room.Room.ID
	colors := []string{pvp.ColorRed, pvp.ColorBlue}

	// Live room: concurrent sweeps never time out a room that activity keeps renewing.
	active := now.Add(timer.DefaultIdleTimeout - 100*time.Second)
	clock.Store(active.UnixNano())
	live := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		switch worker % 3 {
		case 0:
			return f.service.SweepInactiveRooms(ctx)
		case 1:
			_, err := f.service.SelectTeam(ctx, f.member.ID, roomID, colors[op%2])
			return err
		default:
			_, err := f.service.SelectTeam(ctx, f.leader.ID, roomID, colors[(op+1)%2])
			return err
		}
	})
	if live.Failures != 0 || live.Successes == 0 {
		t.Fatalf("live race failed: %+v", live)
	}
	if tr, err := f.store.LastTransition(ctx, roomID); err != nil || tr.Kind == pvp.TransitionTimeout || !tr.LastActivityAt.Equal(active) {
		t.Fatalf("live room was timed out or lost activity: %+v %v", tr, err)
	}

	// Overdue room: the sweep and every mutating path race; exactly one timeout applies.
	timeoutAt := active.Add(timer.DefaultIdleTimeout + time.Second)
	clock.Store(timeoutAt.UnixNano())
	overdue := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		var err error
		switch worker % 3 {
		case 0:
			err = f.service.SweepInactiveRooms(ctx)
		case 1:
			_, err = f.service.SelectTeam(ctx, f.member.ID, roomID, colors[op%2])
		default:
			_, err = f.service.LeaveRoom(ctx, f.member.ID, roomID)
		}
		if errors.Is(err, pvp.ErrRoomNotFound) || errors.Is(err, pvp.ErrRoomInactive) {
			return nil
		}
		return err
	})
	if overdue.Failures != 0 || overdue.Successes == 0 {
		t.Fatalf("overdue race failed: %+v", overdue)
	}
	assertSweptTimeout(t, f, timeoutAt)
}

// A publisher delayed past its lock can index a room that is already gone; only the sweep's prune finds it.
func TestPvPSweepPrunesOrphanedIndexEntriesIntegration(t *testing.T) {
	t.Parallel()
	f, clock, _, now := newSweepFixture(t)
	ctx := context.Background()
	const orphan = "orphan"
	if err := f.client.Do(ctx, f.client.B().Zadd().Key(pvp.DefaultRoomsActiveIndexKey).ScoreMember().ScoreMember(float64(now.Unix()), orphan).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	indexed := func() bool {
		t.Helper()
		err := f.client.Do(ctx, f.client.B().Zscore().Key(pvp.DefaultRoomsActiveIndexKey).Member(orphan).Build()).Error()
		if err != nil && !valkey.IsValkeyNil(err) {
			t.Fatal(err)
		}
		return err == nil
	}

	clock.Store(now.Add(timer.DefaultIdleTimeout).UnixNano())
	if err := f.service.SweepInactiveRooms(ctx); err != nil || !indexed() {
		t.Fatalf("entry pruned at the inclusive 1800s boundary: indexed=%t err=%v", indexed(), err)
	}

	timeoutAt := now.Add(timer.DefaultIdleTimeout + time.Second)
	clock.Store(timeoutAt.UnixNano())
	wrongTypeKey := pvp.DefaultRoomKeyPrefix + f.room.Room.ID + ":fault"
	if err := f.client.Do(ctx, f.client.B().Set().Key(wrongTypeKey).Value("wrongtype").Ex(timer.DefaultIdleTimeout).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	healthy := f.rooms.RoomRepository
	faulty, err := pvp.NewValkeyRoomRepository(&pvpCommandFailure{Client: f.client, command: "ZREMRANGEBYSCORE",
		key: pvp.DefaultRoomsActiveIndexKey, wrongTypeKey: wrongTypeKey})
	if err != nil {
		t.Fatal(err)
	}
	f.rooms.RoomRepository = faulty
	if err := f.service.SweepInactiveRooms(ctx); err == nil || !indexed() {
		t.Fatalf("sweep hid the pruning failure: indexed=%t err=%v", indexed(), err)
	}
	assertSweptTimeout(t, f, timeoutAt)
	f.rooms.RoomRepository = healthy

	if err := f.service.SweepInactiveRooms(ctx); err != nil || indexed() {
		t.Fatalf("retried sweep kept the orphan: indexed=%t err=%v", indexed(), err)
	}
}

// A failed sweep publication stays pending with its fixed deadline; the next tick completes it.
func TestPvPSweepRetriesFailedPublicationIntegration(t *testing.T) {
	t.Parallel()
	f, clock, timers, now := newSweepFixture(t)
	ctx := context.Background()
	timeoutAt := now.Add(timer.DefaultIdleTimeout + time.Second)
	clock.Store(timeoutAt.UnixNano())
	timers.failOnID = f.member.ID
	timers.armed.Store(true)
	if err := f.service.SweepInactiveRooms(ctx); err == nil {
		t.Fatal("sweep hid the sleep-timer failure")
	}
	if tr, err := f.store.LastTransition(ctx, f.room.Room.ID); err != nil || !tr.Pending || tr.Kind != pvp.TransitionTimeout {
		t.Fatalf("failed publication not left pending: %+v %v", tr, err)
	}

	clock.Store(timeoutAt.Add(10 * time.Second).UnixNano())
	if err := f.service.SweepInactiveRooms(ctx); err != nil {
		t.Fatal(err)
	}
	assertSweptTimeout(t, f, timeoutAt)
}

func TestPvPSweepInactiveRoomsContinuesPastContendedLockIntegration(t *testing.T) {
	t.Parallel()
	f := newTransitionFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	timers := timer.NewService(f.client)
	cleanupSleepTimers(t, timers, f.leader.ID, f.member.ID)
	clock := &atomic.Int64{}
	clock.Store(now.UnixNano())

	svc, err := pvp.NewService(f.rooms, f.chars,
		pvptest.WithStubs(),
		pvp.WithTransactionProvider(database.NewTransactionProvider(f.db)),
		pvp.WithTransitionRepository(ownedSweepStore{TransitionRepository: f.store, owned: f.roomIDs}),
		pvp.WithTimerService(timers),
		pvp.WithClock(func() time.Time { return time.Unix(0, clock.Load()).UTC() }),
	)
	if err != nil {
		t.Fatal(err)
	}

	busyRoom, err := svc.CreateRoom(ctx, f.leader.ID, pvp.CreateRoomRequest{Name: "BusyRoom", Bet: 100, MaxMembers: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.roomIDs[busyRoom.Room.ID] = true

	clock.Store(now.Add(time.Minute).UnixNano())
	freeRoom, err := svc.CreateRoom(ctx, f.member.ID, pvp.CreateRoomRequest{Name: "FreeRoom", Bet: 100, MaxMembers: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.roomIDs[freeRoom.Room.ID] = true

	timeoutAtFree := now.Add(time.Minute + timer.DefaultIdleTimeout + time.Second)
	clock.Store(timeoutAtFree.UnixNano())

	held := make(chan struct{})
	release := make(chan struct{})
	holderErr := make(chan error, 1)
	go func() {
		holderErr <- f.rooms.WithRoomLock(context.Background(), busyRoom.Room.ID, func(context.Context) error {
			close(held)
			<-release
			return nil
		})
	}()
	select {
	case <-held:
	case err := <-holderErr:
		t.Fatalf("holder returned before acquiring lock: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("holder did not acquire room lock")
	}
	released := false
	t.Cleanup(func() {
		if !released {
			close(release)
			<-holderErr
		}
	})

	sweepCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if err := svc.SweepInactiveRooms(sweepCtx); err != nil {
		t.Fatalf("SweepInactiveRooms failed with busy room: %v", err)
	}

	// Free room converges with fixed sleep deadline and released claim.
	wantUntilFree := timeoutAtFree.Add(timer.DefaultIdleSleep)
	trFree, err := f.store.LastTransition(ctx, freeRoom.Room.ID)
	if err != nil || trFree.Pending || trFree.Kind != pvp.TransitionTimeout || trFree.Detail.Room.Status != pvp.StatusDisbanded || !trFree.PenaltyUntil.Equal(wantUntilFree) {
		t.Fatalf("unexpected free room transition: %+v %v", trFree, err)
	}
	memberChar, err := f.chars.FindByID(ctx, f.member.ID)
	if err != nil || !memberChar.PendingWake || memberChar.Money != 900 {
		t.Fatalf("unexpected swept member state: %+v %v", memberChar, err)
	}
	if exp := pexpireAt(t, f.client, timer.PrefixTimer+timer.CategorySleep+":"+f.member.ID); exp != wantUntilFree.UnixMilli() {
		t.Fatalf("free room member sleep deadline=%d, want %d", exp, wantUntilFree.UnixMilli())
	}
	if claim, err := svc.GetCharacterClaim(ctx, f.member.ID); err != nil || claim != "" {
		t.Fatalf("free room member retained claim: %q %v", claim, err)
	}

	// Busy room stays in create with its claim intact.
	trBusy, err := f.store.LastTransition(ctx, busyRoom.Room.ID)
	if err != nil || trBusy.Pending || trBusy.Kind != pvp.TransitionCreate || trBusy.Version != 1 {
		t.Fatalf("unexpected busy room transition while locked: %+v %v", trBusy, err)
	}
	if claim, err := svc.GetCharacterClaim(ctx, f.leader.ID); err != nil || claim != busyRoom.Room.ID {
		t.Fatalf("busy room leader lost claim: %q %v", claim, err)
	}

	// Release the busy lock and verify subsequent sweep recovers it without repeating penalties.
	close(release)
	released = true
	if err := <-holderErr; err != nil {
		t.Fatalf("lock holder error: %v", err)
	}

	timeoutAtBusy := timeoutAtFree.Add(10 * time.Second)
	clock.Store(timeoutAtBusy.UnixNano())
	if err := svc.SweepInactiveRooms(ctx); err != nil {
		t.Fatalf("recovery sweep failed: %v", err)
	}

	wantUntilBusy := timeoutAtBusy.Add(timer.DefaultIdleSleep)
	trBusy, err = f.store.LastTransition(ctx, busyRoom.Room.ID)
	if err != nil || trBusy.Pending || trBusy.Kind != pvp.TransitionTimeout || trBusy.Detail.Room.Status != pvp.StatusDisbanded || !trBusy.PenaltyUntil.Equal(wantUntilBusy) {
		t.Fatalf("unexpected recovered busy room transition: %+v %v", trBusy, err)
	}
	leaderChar, err := f.chars.FindByID(ctx, f.leader.ID)
	if err != nil || !leaderChar.PendingWake || leaderChar.Money != 900 {
		t.Fatalf("unexpected recovered leader state: %+v %v", leaderChar, err)
	}
	if exp := pexpireAt(t, f.client, timer.PrefixTimer+timer.CategorySleep+":"+f.leader.ID); exp != wantUntilBusy.UnixMilli() {
		t.Fatalf("busy room leader sleep deadline=%d, want %d", exp, wantUntilBusy.UnixMilli())
	}
	if claim, err := svc.GetCharacterClaim(ctx, f.leader.ID); err != nil || claim != "" {
		t.Fatalf("busy room leader retained claim: %q %v", claim, err)
	}

	// Repeated sweep does not republish penalties or mutate versions/assets.
	clock.Store(timeoutAtBusy.Add(time.Minute).UnixNano())
	if err := svc.SweepInactiveRooms(ctx); err != nil {
		t.Fatalf("repeated sweep failed: %v", err)
	}
	if afterBusy, err := f.store.LastTransition(ctx, busyRoom.Room.ID); err != nil || afterBusy.Version != trBusy.Version {
		t.Fatalf("repeated sweep changed busy room version: %d -> %+v %v", trBusy.Version, afterBusy, err)
	}
	if afterFree, err := f.store.LastTransition(ctx, freeRoom.Room.ID); err != nil || afterFree.Version != trFree.Version {
		t.Fatalf("repeated sweep changed free room version: %d -> %+v %v", trFree.Version, afterFree, err)
	}
	if exp := pexpireAt(t, f.client, timer.PrefixTimer+timer.CategorySleep+":"+f.member.ID); exp != wantUntilFree.UnixMilli() {
		t.Fatalf("free room member sleep deadline mutated on repeat sweep: %d != %d", exp, wantUntilFree.UnixMilli())
	}
}

func TestPvPSweepUsesConfiguredIdle(t *testing.T) {
	t.Parallel()
	f, clock, _, now := newSweepFixture(t)
	ctx := t.Context()
	idle := timer.RoomIdle{Timeout: 3 * time.Hour, Sleep: 5 * time.Hour}
	pvp.WithRoomIdle(idle)(f.service)

	// Activity past the default timeout still renews the room.
	active := now.Add(2 * time.Hour)
	clock.Store(active.UnixNano())
	if _, err := f.service.SelectTeam(ctx, f.member.ID, f.room.Room.ID, pvp.ColorRed); err != nil {
		t.Fatal(err)
	}
	clock.Store(active.Add(idle.Timeout).UnixNano())
	if err := f.service.SweepInactiveRooms(ctx); err != nil {
		t.Fatal(err)
	}
	if tr, err := f.store.LastTransition(ctx, f.room.Room.ID); err != nil || tr.Kind == pvp.TransitionTimeout {
		t.Fatalf("timed out at the boundary: %+v %v", tr, err)
	}
	timeoutAt := active.Add(idle.Timeout + time.Second)
	clock.Store(timeoutAt.UnixNano())
	if err := f.service.SweepInactiveRooms(ctx); err != nil {
		t.Fatal(err)
	}
	if tr, err := f.store.LastTransition(ctx, f.room.Room.ID); err != nil || tr.Kind != pvp.TransitionTimeout || !tr.PenaltyUntil.Equal(timeoutAt.Add(idle.Sleep)) {
		t.Fatalf("past the timeout: %+v %v", tr, err)
	}
}
