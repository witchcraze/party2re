package pvp_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

type failingTimer struct {
	timer.Service
	failOnID  string
	failCalls atomic.Int32
	failErr   error
}

func (f *failingTimer) ExtendLockUntil(ctx context.Context, category, targetID string, until time.Time) error {
	if f.failErr != nil && (f.failOnID == "" || f.failOnID == targetID) {
		if f.failCalls.Add(1) == 1 {
			return f.failErr
		}
	}
	return f.Service.ExtendLockUntil(ctx, category, targetID, until)
}

type failingReadRooms struct {
	pvp.RoomRepository
	err error
}

func (r failingReadRooms) GetRoom(context.Context, string) (pvp.RoomDetail, error) {
	return pvp.RoomDetail{}, r.err
}

func newClockedService(t *testing.T, outcome corebattle.Outcome, start time.Time) (*pvp.Service, *mockCharRepo, *memoryRoomRepository, *pvptest.Recorder, timer.Service, *time.Time) {
	t.Helper()
	now := start
	charRepo := newMockCharRepo()
	roomRepo := newMemoryRoomRepository()
	transRepo := pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())
	timers := timertest.NewMemoryService()
	svc, err := pvp.NewService(
		roomRepo,
		charRepo,
		pvptest.WithStubs(),
		pvp.WithTransitionRepository(transRepo),
		pvp.WithTimerService(timers),
		pvp.WithClock(func() time.Time { return now }),
		pvp.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc, charRepo, roomRepo, transRepo, timers, &now
}

func TestPvPInactivity_ClockBoundariesAndRefreshingEvents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	svc, chars, _, trans, timers, now := newClockedService(t, corebattle.OutcomeWin, t0)

	alice := createTestCharacter("char-1", "Alice", 500)
	bob := createTestCharacter("char-2", "Bob", 500)
	chars.add(alice)
	chars.add(bob)

	room, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "Clock", Bet: 100, MaxMembers: 2, TargetWins: 2})
	if err != nil {
		t.Fatal(err)
	}

	// JoinRoom does NOT refresh LastActivityAt (legacy quest.cgi:add_member writes quest.cgi, not room log.cgi).
	*now = t0.Add(10 * time.Minute)
	if _, err := svc.JoinRoom(ctx, bob.ID, room.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	tr, err := trans.LastTransition(ctx, room.Room.ID)
	if err != nil || !tr.LastActivityAt.Equal(t0) {
		t.Fatalf("JoinRoom changed LastActivityAt: %s want %s (err=%v)", tr.LastActivityAt, t0, err)
	}

	// GETs never refresh LastActivityAt.
	*now = t0.Add(20 * time.Minute)
	if _, err := svc.GetCharacterRoom(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListRooms(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetCharacterRoom(ctx, alice.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetCharacterClaim(ctx, alice.ID); err != nil {
		t.Fatal(err)
	}
	tr, _ = trans.LastTransition(ctx, room.Room.ID)
	if !tr.LastActivityAt.Equal(t0) {
		t.Fatalf("GET refreshed LastActivityAt: %s want %s", tr.LastActivityAt, t0)
	}

	// SelectTeam refreshes LastActivityAt.
	*now = t0.Add(25 * time.Minute)
	if _, err := svc.SelectTeam(ctx, alice.ID, room.Room.ID, pvp.ColorRed); err != nil {
		t.Fatal(err)
	}
	tr, _ = trans.LastTransition(ctx, room.Room.ID)
	if !tr.LastActivityAt.Equal(*now) {
		t.Fatalf("SelectTeam did not refresh LastActivityAt: %s want %s", tr.LastActivityAt, *now)
	}

	// At exactly +1800s from SelectTeam, room is NOT inactive yet (strictly > 1800s).
	*now = now.Add(timer.DefaultIdleTimeout)
	if _, err := svc.SelectTeam(ctx, bob.ID, room.Room.ID, pvp.ColorBlue); err != nil {
		t.Fatalf("expected active at exact 1800s boundary, got %v", err)
	}

	lastAct := *now

	// At lastAct + 1801s, LeaveRoom triggers inactivity cleanup for both participants.
	*now = lastAct.Add(timer.DefaultIdleTimeout + time.Second)
	if _, err := svc.LeaveRoom(ctx, bob.ID, room.Room.ID); err != nil {
		t.Fatalf("LeaveRoom timeout cleanup: %v", err)
	}
	// The room is gone for the other member too, without a second penalty.
	if _, err := svc.LeaveRoom(ctx, alice.ID, room.Room.ID); !errors.Is(err, pvp.ErrRoomNotFound) {
		t.Fatalf("second LeaveRoom after timeout = %v, want ErrRoomNotFound", err)
	}

	tr, _ = trans.LastTransition(ctx, room.Room.ID)
	if tr.Kind != pvp.TransitionTimeout || tr.Detail.Room.Status != pvp.StatusDisbanded || tr.ForfeitedPool != 200 || tr.Pending {
		t.Fatalf("unexpected timeout transition: %+v", tr)
	}
	for _, id := range []string{alice.ID, bob.ID} {
		c, _ := chars.FindByID(ctx, id)
		if c.Money != 400 || !c.PendingWake {
			t.Fatalf("actor %s money=%d pendingWake=%v; want 400/true", id, c.Money, c.PendingWake)
		}
		if locked, err := timers.IsLocked(ctx, timer.CategorySleep, id); err != nil || !locked {
			t.Fatalf("actor %s missing sleep lock: locked=%v err=%v", id, locked, err)
		}
		if claim, err := svc.GetCharacterClaim(ctx, id); err != nil || claim != "" {
			t.Fatalf("actor %s retained claim: %q %v", id, claim, err)
		}
	}
}

func TestPvPInactivity_ConnectivityErrorAndInterruptedRetry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)

	t.Run("connectivity failure does not become inactivity penalty", func(t *testing.T) {
		now := t0
		chars := newMockCharRepo()
		alice := createTestCharacter("char-1", "Alice", 500)
		chars.add(alice)
		rooms := newMemoryRoomRepository()
		trans := pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())
		timers := timertest.NewMemoryService()
		storageErr := errors.New("valkey unavailable")

		svc, _ := pvp.NewService(rooms, chars, pvptest.WithStubs(), pvp.WithTransitionRepository(trans), pvp.WithTimerService(timers), pvp.WithClock(func() time.Time { return now }), pvp.WithTransactionProvider(txtest.Passthrough{}))
		room, _ := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "ConnErr", Bet: 100})

		now = t0.Add(timer.DefaultIdleTimeout + time.Minute)
		downSvc, _ := pvp.NewService(failingReadRooms{RoomRepository: rooms, err: storageErr}, chars, pvptest.WithStubs(), pvp.WithTransitionRepository(trans), pvp.WithTimerService(timers), pvp.WithClock(func() time.Time { return now }), pvp.WithTransactionProvider(txtest.Passthrough{}))
		if _, err := downSvc.LeaveRoom(ctx, alice.ID, room.Room.ID); !errors.Is(err, storageErr) {
			t.Fatalf("expected storageErr, got %v", err)
		}
		tr, _ := trans.LastTransition(ctx, room.Room.ID)
		if tr.Kind != pvp.TransitionCreate || tr.Pending {
			t.Fatalf("connectivity failure mutated transition: %+v", tr)
		}
		c, _ := chars.FindByID(ctx, alice.ID)
		if c.PendingWake {
			t.Fatal("connectivity failure set PendingWake")
		}
	})

	t.Run("timer failure preserves fixed deadline and retry does not extend", func(t *testing.T) {
		now := t0
		chars := newMockCharRepo()
		alice := createTestCharacter("char-1", "Alice", 500)
		bob := createTestCharacter("char-2", "Bob", 500)
		chars.add(alice)
		chars.add(bob)
		rooms := newMemoryRoomRepository()
		trans := pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())
		baseTimer := timertest.NewMemoryService()
		timerErr := errors.New("timer down")
		ft := &failingTimer{Service: baseTimer, failOnID: bob.ID, failErr: timerErr}

		svc, _ := pvp.NewService(rooms, chars, pvptest.WithStubs(), pvp.WithTransitionRepository(trans), pvp.WithTimerService(ft), pvp.WithClock(func() time.Time { return now }), pvp.WithTransactionProvider(txtest.Passthrough{}))
		room, _ := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "Retry", Bet: 100})
		_, _ = svc.JoinRoom(ctx, bob.ID, room.Room.ID, "")

		timeoutAt := t0.Add(timer.DefaultIdleTimeout + time.Second)
		now = timeoutAt
		if _, err := svc.LeaveRoom(ctx, alice.ID, room.Room.ID); !errors.Is(err, timerErr) {
			t.Fatalf("expected timerErr, got %v", err)
		}
		until, pending, err := svc.GetPendingSleepPenalty(ctx, bob.ID)
		wantUntil := timeoutAt.Add(timer.DefaultIdleSleep)
		if err != nil || !pending || !until.Equal(wantUntil) {
			t.Fatalf("pending penalty=(%s, %v, %v), want (%s, true, nil)", until, pending, err, wantUntil)
		}

		// Retry 10 minutes later: uses saved PenaltyUntil without adding another 3600s.
		now = timeoutAt.Add(10 * time.Minute)
		if _, err := svc.LeaveRoom(ctx, bob.ID, room.Room.ID); err != nil {
			t.Fatalf("retry LeaveRoom: %v", err)
		}
		_, pendingAfter, err := svc.GetPendingSleepPenalty(ctx, bob.ID)
		if err != nil || pendingAfter {
			t.Fatalf("expected pending cleared after retry, got %v %v", pendingAfter, err)
		}
		tr, _ := trans.LastTransition(ctx, room.Room.ID)
		if !tr.PenaltyUntil.Equal(wantUntil) || tr.Pending {
			t.Fatalf("transition after retry: %+v", tr)
		}
		if _, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "Blocked", Bet: 100}); !errors.Is(err, pvp.ErrCharacterSleeping) {
			t.Fatalf("expected ErrCharacterSleeping on CreateRoom while sleeping, got %v", err)
		}
	})
}

func TestPvPInactivity_LazyCleanupOnOtherMutations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)

	for _, op := range []string{"select", "join", "create"} {
		t.Run(op, func(t *testing.T) {
			svc, chars, _, trans, timers, now := newClockedService(t, corebattle.OutcomeWin, t0)
			alice := createTestCharacter("char-1", "Alice", 500)
			bob := createTestCharacter("char-2", "Bob", 500)
			charlie := createTestCharacter("char-3", "Charlie", 500)
			chars.add(alice)
			chars.add(bob)
			chars.add(charlie)

			room, _ := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "Lazy-" + op, Bet: 100, MaxMembers: 3})

			*now = t0.Add(timer.DefaultIdleTimeout + time.Second)
			var err error
			switch op {
			case "select":
				_, err = svc.SelectTeam(ctx, alice.ID, room.Room.ID, pvp.ColorRed)
			case "join":
				_, err = svc.JoinRoom(ctx, charlie.ID, room.Room.ID, "")
			case "create":
				_, err = svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "New", Bet: 100})
			}

			wantErr := pvp.ErrRoomNotFound
			if op == "create" {
				wantErr = pvp.ErrCharacterSleeping
			}
			if !errors.Is(err, wantErr) {
				t.Fatalf("%s err=%v, want %v", op, err, wantErr)
			}
			tr, _ := trans.LastTransition(ctx, room.Room.ID)
			if tr.Kind != pvp.TransitionTimeout || tr.Detail.Room.Status != pvp.StatusDisbanded {
				t.Fatalf("expected timeout transition, got %+v", tr)
			}
			if locked, _ := timers.IsLocked(ctx, timer.CategorySleep, alice.ID); !locked {
				t.Fatal("Alice should be sleeping after lazy cleanup")
			}
			if op == "join" {
				charlieChar, _ := chars.FindByID(ctx, charlie.ID)
				if charlieChar.Money != 500 || charlieChar.PendingWake {
					t.Fatalf("non-member Charlie affected by room timeout: %+v", charlieChar)
				}
			}
		})
	}
}

func TestPvPInactivity_LongerSleepAndPendingLeaveBeforeTimeout(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("preserves existing longer sleep", func(t *testing.T) {
		t0 := time.Now().UTC().Truncate(time.Second)
		svc, chars, _, _, timers, now := newClockedService(t, corebattle.OutcomeWin, t0)
		alice := createTestCharacter("char-1", "Alice", 500)
		chars.add(alice)
		room, _ := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "LongSleep", Bet: 100})

		longer := time.Now().UTC().Add(2 * time.Hour)
		if err := timers.SetLockUntil(ctx, timer.CategorySleep, alice.ID, longer); err != nil {
			t.Fatal(err)
		}
		*now = t0.Add(timer.DefaultIdleTimeout + time.Second)
		if _, err := svc.LeaveRoom(ctx, alice.ID, room.Room.ID); err != nil {
			t.Fatal(err)
		}
		rem, err := timers.GetRemainingLock(ctx, timer.CategorySleep, alice.ID)
		if err != nil || rem <= timer.DefaultIdleSleep+5*time.Minute {
			t.Fatalf("longer sleep was shortened: rem=%s err=%v", rem, err)
		}
	})

	t.Run("pending non-timeout leave resolves before timing out remaining members", func(t *testing.T) {
		t0 := time.Now().UTC().Truncate(time.Second)
		now := t0
		chars := newMockCharRepo()
		alice := createTestCharacter("char-1", "Alice", 500)
		bob := createTestCharacter("char-2", "Bob", 500)
		chars.add(alice)
		chars.add(bob)
		rooms := newMemoryRoomRepository()
		trans := pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())
		timers := timertest.NewMemoryService()

		svc, _ := pvp.NewService(rooms, chars, pvptest.WithStubs(), pvp.WithTransitionRepository(trans), pvp.WithTimerService(timers), pvp.WithClock(func() time.Time { return now }), pvp.WithTransactionProvider(txtest.Passthrough{}))
		room, _ := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "PendingLeave", Bet: 100})
		_, _ = svc.JoinRoom(ctx, bob.ID, room.Room.ID, "")

		// Simulate Bob committing LeaveRoom (refunded) at T0+5m with failed Valkey publication.
		now = t0.Add(5 * time.Minute)
		failErr := errors.New("save failed")
		faultRooms := &failingDeleteRooms{RoomRepository: rooms, failSave: failErr}
		faultSvc, _ := pvp.NewService(faultRooms, chars, pvptest.WithStubs(), pvp.WithTransitionRepository(trans), pvp.WithTimerService(timers), pvp.WithClock(func() time.Time { return now }), pvp.WithTransactionProvider(txtest.Passthrough{}))
		if _, err := faultSvc.LeaveRoom(ctx, bob.ID, room.Room.ID); !errors.Is(err, failErr) {
			t.Fatalf("expected failErr, got %v", err)
		}

		// After T0+5m+1801s, Alice triggers LeaveRoom -> Bob's pending leave finishes without penalty, Alice times out.
		now = now.Add(timer.DefaultIdleTimeout + time.Second)
		if _, err := svc.LeaveRoom(ctx, alice.ID, room.Room.ID); err != nil {
			t.Fatalf("LeaveRoom: %v", err)
		}
		bobAfter, _ := chars.FindByID(ctx, bob.ID)
		aliceAfter, _ := chars.FindByID(ctx, alice.ID)
		if bobAfter.Money != 500 || bobAfter.PendingWake {
			t.Fatalf("Bob should be refunded without PendingWake: %+v", bobAfter)
		}
		if locked, _ := timers.IsLocked(ctx, timer.CategorySleep, bob.ID); locked {
			t.Fatal("departed Bob must not receive sleep penalty")
		}
		if aliceAfter.Money != 400 || !aliceAfter.PendingWake {
			t.Fatalf("Alice should forfeit bet and have PendingWake: %+v", aliceAfter)
		}
		if locked, _ := timers.IsLocked(ctx, timer.CategorySleep, alice.ID); !locked {
			t.Fatal("remaining Alice should receive sleep lock")
		}
	})

	t.Run("retry after penalty deadline expired does not recreate sleep timer", func(t *testing.T) {
		t0 := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
		now := t0
		chars := newMockCharRepo()
		alice := createTestCharacter("char-1", "Alice", 500)
		chars.add(alice)
		rooms := newMemoryRoomRepository()
		trans := pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())
		baseTimer := timertest.NewMemoryService()
		timerErr := errors.New("timer down")
		ft := &failingTimer{Service: baseTimer, failErr: timerErr}

		svc, _ := pvp.NewService(rooms, chars, pvptest.WithStubs(), pvp.WithTransitionRepository(trans), pvp.WithTimerService(ft), pvp.WithClock(func() time.Time { return now }), pvp.WithTransactionProvider(txtest.Passthrough{}))
		room, _ := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "ExpiredPenalty", Bet: 100})
		now = t0.Add(timer.DefaultIdleTimeout + time.Second) // still in past (> 90m ago), so PenaltyUntil < time.Now()
		if _, err := svc.LeaveRoom(ctx, alice.ID, room.Room.ID); !errors.Is(err, timerErr) {
			t.Fatalf("expected timerErr, got %v", err)
		}
		if _, err := svc.LeaveRoom(ctx, alice.ID, room.Room.ID); err != nil {
			t.Fatalf("retry after expiry: %v", err)
		}
		if locked, _ := baseTimer.IsLocked(ctx, timer.CategorySleep, alice.ID); locked {
			t.Fatal("expired penalty deadline must not recreate sleep timer")
		}
	})
}

type failingDeleteRooms struct {
	pvp.RoomRepository
	failSave error
}

func (r *failingDeleteRooms) SaveRoom(ctx context.Context, room pvp.ColosseumRoom, members []pvp.RoomMember) error {
	if r.failSave != nil {
		err := r.failSave
		r.failSave = nil
		return err
	}
	return r.RoomRepository.SaveRoom(ctx, room, members)
}

func TestPvPSweepInactiveRooms_OnlyOverdueRooms(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	svc, chars, _, trans, timers, now := newClockedService(t, corebattle.OutcomeWin, t0)
	alice := createTestCharacter("char-1", "Alice", 500)
	bob := createTestCharacter("char-2", "Bob", 500)
	chars.add(alice)
	chars.add(bob)

	old, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "Old", Bet: 100, MaxMembers: 2})
	if err != nil {
		t.Fatal(err)
	}
	*now = t0.Add(10 * time.Minute)
	fresh, err := svc.CreateRoom(ctx, bob.ID, pvp.CreateRoomRequest{Name: "Fresh", Bet: 100, MaxMembers: 2})
	if err != nil {
		t.Fatal(err)
	}

	*now = t0.Add(timer.DefaultIdleTimeout + time.Second)
	if err := svc.SweepInactiveRooms(ctx); err != nil {
		t.Fatal(err)
	}
	if tr, _ := trans.LastTransition(ctx, old.Room.ID); tr.Kind != pvp.TransitionTimeout || tr.Pending {
		t.Fatalf("overdue room not swept: %+v", tr)
	}
	if locked, err := timers.IsLocked(ctx, timer.CategorySleep, alice.ID); err != nil || !locked {
		t.Fatalf("swept member not sleeping: %v %v", locked, err)
	}
	if tr, _ := trans.LastTransition(ctx, fresh.Room.ID); tr.Kind == pvp.TransitionTimeout {
		t.Fatalf("fresh room swept early: %+v", tr)
	}
	if claim, _ := svc.GetCharacterClaim(ctx, bob.ID); claim != fresh.Room.ID {
		t.Fatalf("fresh room claim lost: %q", claim)
	}
}

func TestPvPSweepInactiveRooms_SkipsContendedRoomAndSurfacesStorageErrors(t *testing.T) {
	t.Parallel()
	t.Run("skips occupied memory lock and sweeps next room within bounded context", func(t *testing.T) {
		ctx := context.Background()
		t0 := time.Now().UTC().Truncate(time.Second)
		svc, chars, rooms, trans, timers, now := newClockedService(t, corebattle.OutcomeWin, t0)
		alice := createTestCharacter("char-1", "Alice", 500)
		bob := createTestCharacter("char-2", "Bob", 500)
		chars.add(alice)
		chars.add(bob)

		first, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "Busy", Bet: 100, MaxMembers: 2})
		if err != nil {
			t.Fatal(err)
		}
		*now = t0.Add(time.Minute)
		second, err := svc.CreateRoom(ctx, bob.ID, pvp.CreateRoomRequest{Name: "Free", Bet: 100, MaxMembers: 2})
		if err != nil {
			t.Fatal(err)
		}

		*now = t0.Add(time.Minute + timer.DefaultIdleTimeout + time.Second)
		held := make(chan struct{})
		release := make(chan struct{})
		holderDone := make(chan error, 1)
		go func() {
			holderDone <- rooms.WithRoomLock(context.Background(), first.Room.ID, func(context.Context) error {
				close(held)
				select {
				case <-release:
				case <-time.After(500 * time.Millisecond):
				}
				return nil
			})
		}()
		<-held

		sweepCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		if err := svc.SweepInactiveRooms(sweepCtx); err != nil {
			close(release)
			<-holderDone
			t.Fatalf("SweepInactiveRooms failed on busy room: %v", err)
		}

		if tr, _ := trans.LastTransition(ctx, second.Room.ID); tr.Kind != pvp.TransitionTimeout || tr.Pending {
			close(release)
			<-holderDone
			t.Fatalf("free overdue room not swept: %+v", tr)
		}
		if locked, err := timers.IsLocked(ctx, timer.CategorySleep, bob.ID); err != nil || !locked {
			close(release)
			<-holderDone
			t.Fatalf("swept member not sleeping: %v %v", locked, err)
		}
		if tr, _ := trans.LastTransition(ctx, first.Room.ID); tr.Kind != pvp.TransitionCreate {
			close(release)
			<-holderDone
			t.Fatalf("busy room changed unexpectedly: %+v", tr)
		}

		close(release)
		if err := <-holderDone; err != nil {
			t.Fatal(err)
		}
		if err := svc.SweepInactiveRooms(ctx); err != nil {
			t.Fatalf("recovery sweep failed: %v", err)
		}
		if tr, _ := trans.LastTransition(ctx, first.Room.ID); tr.Kind != pvp.TransitionTimeout || tr.Pending {
			t.Fatalf("previously busy room not recovered: %+v", tr)
		}
	})

	t.Run("surfaces unexpected valkey lock error immediately", func(t *testing.T) {
		ctx := context.Background()
		storageErr := errors.New("valkey connection refused")
		baseClient := newTestValkeyClient()
		faultClient := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(c context.Context, cmd valkey.Completed) valkey.ValkeyResult {
			args := cmd.Commands()
			if args[0] == "SET" && strings.HasPrefix(args[1], pvp.DefaultRoomLockKeyPrefix) && len(args) > 3 && args[3] == "NX" {
				if strings.HasSuffix(args[1], "room-err") {
					return valkeytest.MakeErrorResult(storageErr)
				}
			}
			return baseClient.Do(c, cmd)
		}))

		rooms, err := pvp.NewValkeyRoomRepository(faultClient)
		if err != nil {
			t.Fatal(err)
		}
		lockCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		err = rooms.WithRoomLock(lockCtx, "room-err", func(context.Context) error { return nil })
		if !errors.Is(err, storageErr) {
			t.Fatalf("WithRoomLock returned %v, want %v", err, storageErr)
		}

		// Also verify SweepInactiveRooms surfaces unexpected lock storage errors.
		t0 := time.Now().UTC().Truncate(time.Second)
		now := t0
		chars := newMockCharRepo()
		alice := createTestCharacter("char-err", "Alice", 500)
		chars.add(alice)
		trans := pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())
		timers := timertest.NewMemoryService()
		var failLocks atomic.Bool
		sweepClient := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(c context.Context, cmd valkey.Completed) valkey.ValkeyResult {
			args := cmd.Commands()
			if failLocks.Load() && args[0] == "SET" && strings.HasPrefix(args[1], pvp.DefaultRoomLockKeyPrefix) && len(args) > 3 && args[3] == "NX" {
				return valkeytest.MakeErrorResult(storageErr)
			}
			return baseClient.Do(c, cmd)
		}))
		valkeyRooms, err := pvp.NewValkeyRoomRepository(sweepClient)
		if err != nil {
			t.Fatal(err)
		}
		svc, err := pvp.NewService(valkeyRooms, chars,
			pvptest.WithStubs(),
			pvp.WithTransitionRepository(trans),
			pvp.WithTimerService(timers),
			pvp.WithClock(func() time.Time { return now }),
			pvp.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "ErrRoom", Bet: 100}); err != nil {
			t.Fatal(err)
		}
		now = t0.Add(timer.DefaultIdleTimeout + time.Second)
		failLocks.Store(true)
		if err := svc.SweepInactiveRooms(ctx); !errors.Is(err, storageErr) {
			t.Fatalf("SweepInactiveRooms returned %v, want %v", err, storageErr)
		}
	})
}

// lostLockRooms loses the lock of the first room it works on once armed.
type lostLockRooms struct {
	*pvp.ValkeyRoomRepository
	armed bool
}

func (r *lostLockRooms) WithRoomLock(ctx context.Context, roomID string, fn func(context.Context) error) error {
	if r.armed {
		r.armed = false
		return fmt.Errorf("%w: %w", timer.ErrLockLost, context.Canceled)
	}
	return r.ValkeyRoomRepository.WithRoomLock(ctx, roomID, fn)
}

func TestPvPSweepContinuesAfterALostLock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	valkeyRooms, err := pvp.NewValkeyRoomRepository(newTestValkeyClient())
	if err != nil {
		t.Fatal(err)
	}
	rooms := &lostLockRooms{ValkeyRoomRepository: valkeyRooms}
	chars := newMockCharRepo()
	trans := pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())
	svc, err := pvp.NewService(rooms, chars, pvptest.WithStubs(),
		pvp.WithTransitionRepository(trans),
		pvp.WithTimerService(timertest.NewMemoryService()),
		pvp.WithClock(func() time.Time { return now }),
		pvp.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, name := range []string{"One", "Two"} {
		c := createTestCharacter("char-"+name, name, 500)
		chars.add(c)
		created, err := svc.CreateRoom(ctx, c.ID, pvp.CreateRoomRequest{Name: name, Bet: 100})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, created.Room.ID)
	}
	timedOut := func() (n int) {
		for _, id := range ids {
			if tr, err := trans.LastTransition(ctx, id); err == nil && tr.Kind == pvp.TransitionTimeout {
				n++
			}
		}
		return n
	}

	now = now.Add(timer.DefaultIdleTimeout + time.Second)
	rooms.armed = true
	if err := svc.SweepInactiveRooms(ctx); !errors.Is(err, timer.ErrLockLost) {
		t.Fatalf("sweep = %v, want the lost lock reported", err)
	}
	if got := timedOut(); got != 1 {
		t.Fatalf("%d rooms timed out beside the one that lost its lock, want 1", got)
	}
	if err := svc.SweepInactiveRooms(ctx); err != nil {
		t.Fatal(err)
	}
	if got := timedOut(); got != 2 {
		t.Fatalf("%d rooms timed out after the next sweep, want 2", got)
	}
}

// Talk renews a waiting room for its members, and for visitors only where
// the room allows spectators.
func TestPvPRenewRoom(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	svc, chars, _, trans, _, now := newClockedService(t, corebattle.OutcomeWin, t0)
	alice, bob := createTestCharacter("char-1", "Alice", 500), createTestCharacter("char-2", "Bob", 500)
	chars.add(alice)
	chars.add(bob)
	closed, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "Closed", Bet: 100, MaxMembers: 2, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	open, err := svc.CreateRoom(ctx, bob.ID, pvp.CreateRoomRequest{Name: "Open", Bet: 100, MaxMembers: 2, TargetWins: 1, AllowSpectators: true})
	if err != nil {
		t.Fatal(err)
	}

	*now = t0.Add(10 * time.Minute)
	if err := svc.RenewRoom(ctx, closed.Room.ID, "outsider", runhosttest.Idle{}.PublishRow); !errors.Is(err, pvp.ErrCharacterNotInRoom) {
		t.Fatalf("outsider renewed a closed room: %v", err)
	}
	for _, tc := range []struct{ room, actor string }{{closed.Room.ID, alice.ID}, {open.Room.ID, "outsider"}} {
		if err := svc.RenewRoom(ctx, tc.room, tc.actor, runhosttest.Idle{}.PublishRow); err != nil {
			t.Fatalf("renew %s by %s: %v", tc.room, tc.actor, err)
		}
		if tr, err := trans.LastTransition(ctx, tc.room); err != nil || !tr.LastActivityAt.Equal(*now) {
			t.Fatalf("renew %s left LastActivityAt %s (err=%v)", tc.room, tr.LastActivityAt, err)
		}
	}
}

// けんがく checks only the visitor flag and password, so a full room admits a
// spectator; a timed-out one is gone (quest.cgi:86–91,1109–1156).
func TestPvPWaitingRoomSpectating(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	svc, chars, rooms, _, _, now := newClockedService(t, corebattle.OutcomeWin, t0)
	alice, bob := createTestCharacter("char-1", "Alice", 500), createTestCharacter("char-2", "Bob", 500)
	chars.add(alice)
	chars.add(bob)
	created, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "Full", Password: "pw", Bet: 100, MaxMembers: 2, TargetWins: 3, AllowSpectators: true})
	if err != nil {
		t.Fatal(err)
	}
	roomID := created.Room.ID
	if _, err := svc.JoinRoom(ctx, bob.ID, roomID, "pw"); err != nil {
		t.Fatal(err)
	}
	before, err := rooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	waiting := runhost.WaitingRooms(svc.WaitingRoom)
	if err := waiting.AdmitSpectator(ctx, roomID, "bad"); !errors.Is(err, runhost.ErrInvalidPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := waiting.AdmitSpectator(ctx, roomID, "pw"); err != nil {
		t.Fatal(err)
	}
	view, err := waiting.SpectateRoom(ctx, "viewer", roomID)
	if err != nil || view == nil || len(view.Actors) != 2 || !view.Actors[0].Leader || view.Actors[1].ID != bob.ID || !reflect.DeepEqual(view.Room, pvp.MatchObservation{Name: "Full", TargetWins: 3, Background: "bg_stage0"}) {
		t.Fatalf("spectation: %+v %v", view, err)
	}
	if after, err := rooms.GetRoom(ctx, roomID); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("spectating changed the room:\n%+v\n%+v %v", before, after, err)
	}
	if err := waiting.AdmitSpectator(ctx, "gone", ""); !errors.Is(err, runhost.ErrNotFound) {
		t.Fatalf("missing room: %v", err)
	}
	*now = t0.Add(timer.DefaultIdleTimeout + time.Second)
	if view, err := waiting.SpectateRoom(ctx, "viewer", roomID); err != nil || view != nil {
		t.Fatalf("timed-out room: %+v %v", view, err)
	}
}

type failingSaveRoomRepo struct {
	pvp.RoomRepository
	failSaveRemaining int
	saveCalls         int
	saveErr           error
}

func (f *failingSaveRoomRepo) SaveRoom(ctx context.Context, room pvp.ColosseumRoom, members []pvp.RoomMember) error {
	f.saveCalls++
	if f.failSaveRemaining > 0 {
		f.failSaveRemaining--
		return f.saveErr
	}
	return f.RoomRepository.SaveRoom(ctx, room, members)
}

type failingCommitTransitionRepo struct {
	*pvptest.Recorder
	failCommitRemaining int
	commitCalls         int
	commitErr           error
}

func (f *failingCommitTransitionRepo) CommitTransition(ctx context.Context, t pvp.Transition, mutate func(context.Context) error) error {
	f.commitCalls++
	if f.failCommitRemaining > 0 {
		f.failCommitRemaining--
		return f.commitErr
	}
	return f.Recorder.CommitTransition(ctx, t, mutate)
}

func TestPvPRenewRoomSpeechPublishAndBoundedRecovery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	now := t0
	baseRooms := newMemoryRoomRepository()
	rooms := &failingSaveRoomRepo{RoomRepository: baseRooms}
	baseTrans := pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())
	trans := &failingCommitTransitionRepo{Recorder: baseTrans}
	chars := newMockCharRepo()
	alice := createTestCharacter("char-pvp-speech-1", "Alice", 500)
	chars.add(alice)
	svc, err := pvp.NewService(
		rooms, chars,
		pvptest.WithStubs(),
		pvp.WithTransitionRepository(trans),
		pvp.WithTimerService(timertest.NewMemoryService()),
		pvp.WithClock(func() time.Time { return now }),
		pvp.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	created, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "SpeechPvP", Bet: 100, MaxMembers: 2, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	trBefore, err := trans.LastTransition(ctx, created.Room.ID)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Outsider is rejected without calling publish or advancing transition.
	now = t0.Add(10 * time.Minute)
	pubCalls := 0
	if err := svc.RenewRoom(ctx, created.Room.ID, "outsider", func(context.Context) error { pubCalls++; return nil }); !errors.Is(err, pvp.ErrCharacterNotInRoom) {
		t.Fatalf("outsider renew = %v, want ErrCharacterNotInRoom", err)
	}
	if pubCalls != 0 {
		t.Fatalf("outsider called publish %d times", pubCalls)
	}

	// 2. Known publish failure leaves PvP transition version and LastActivityAt unchanged.
	appendErr := errors.New("placelog append failed")
	if err := svc.RenewRoom(ctx, created.Room.ID, alice.ID, func(context.Context) error { pubCalls++; return appendErr }); !errors.Is(err, appendErr) {
		t.Fatalf("publish failure = %v, want %v", err, appendErr)
	}
	trAfterFail, err := trans.LastTransition(ctx, created.Room.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pubCalls != 1 || trAfterFail.Version != trBefore.Version || !trAfterFail.LastActivityAt.Equal(trBefore.LastActivityAt) {
		t.Fatalf("publish failure mutated transition: before=(v%d,%s) after=(v%d,%s)", trBefore.Version, trBefore.LastActivityAt, trAfterFail.Version, trAfterFail.LastActivityAt)
	}

	// 3. Publication failure after committed append + SQL commit retries once, returns bounded nil,
	//    leaves the new LastActivityAt durably pending, and self-heals on next room access.
	rooms.saveCalls = 0
	rooms.failSaveRemaining = 5
	rooms.saveErr = errors.New("valkey save down")
	if err := svc.RenewRoom(ctx, created.Room.ID, alice.ID, func(context.Context) error { pubCalls++; return nil }); err != nil {
		t.Fatalf("publication failure after publish = %v, want bounded nil", err)
	}
	if rooms.saveCalls != 2 {
		t.Fatalf("publication retry count = %d, want 2", rooms.saveCalls)
	}
	trPending, err := trans.LastTransition(ctx, created.Room.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !trPending.Pending || !trPending.LastActivityAt.Equal(now) {
		t.Fatalf("expected pending renewed transition at %s, got pending=%v last=%s", now, trPending.Pending, trPending.LastActivityAt)
	}
	// Once Valkey recovers, next access acknowledges the pending renewal.
	rooms.failSaveRemaining = 0
	now = t0.Add(15 * time.Minute)
	if err := svc.RenewRoom(ctx, created.Room.ID, alice.ID, func(context.Context) error { pubCalls++; return nil }); err != nil {
		t.Fatalf("recovered renew = %v", err)
	}
	trHealed, err := trans.LastTransition(ctx, created.Room.ID)
	if err != nil {
		t.Fatal(err)
	}
	if trHealed.Pending || !trHealed.LastActivityAt.Equal(now) {
		t.Fatalf("expected healed transition at %s, got pending=%v last=%s", now, trHealed.Pending, trHealed.LastActivityAt)
	}

	// 4. SQL commit failure after committed publish retries once and returns bounded nil.
	now = t0.Add(20 * time.Minute)
	trans.commitCalls = 0
	trans.failCommitRemaining = 5
	trans.commitErr = errors.New("sql unavailable")
	if err := svc.RenewRoom(ctx, created.Room.ID, alice.ID, func(context.Context) error { pubCalls++; return nil }); err != nil {
		t.Fatalf("commit failure after publish = %v, want bounded nil", err)
	}
	if trans.commitCalls != 2 {
		t.Fatalf("commit retry count = %d, want 2", trans.commitCalls)
	}
}

type lockGuardPvPRoomRepo struct {
	pvp.RoomRepository
	lockCalls int
}

func (r *lockGuardPvPRoomRepo) WithRoomLock(ctx context.Context, roomID string, fn func(context.Context) error) error {
	r.lockCalls++
	return r.RoomRepository.WithRoomLock(ctx, roomID, fn)
}

func TestPvPRenewRoomRejectsNilPublishBeforeLock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rooms := &lockGuardPvPRoomRepo{RoomRepository: newMemoryRoomRepository()}
	svc, err := pvp.NewService(
		rooms, newMockCharRepo(),
		pvptest.WithStubs(),
		pvp.WithTransitionRepository(pvptest.NewRecorder(pvptest.NewMemoryTransitionRepository())),
		pvp.WithTimerService(timertest.NewMemoryService()),
		pvp.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.RenewRoom(ctx, "room-1", "alice", nil); err == nil {
		t.Fatal("RenewRoom(nil publish) = nil, want error")
	}
	if rooms.lockCalls != 0 {
		t.Fatalf("nil publish entered lock/recovery path: locks=%d", rooms.lockCalls)
	}
}
