package pvp_test

import (
	"context"
	"errors"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type failingCharRepo struct {
	*mockCharRepo
	failID  string
	failErr error
}

func (f *failingCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	if f.failErr != nil && id == f.failID {
		return corecharacter.Character{}, f.failErr
	}
	return f.mockCharRepo.FindByIDForUpdate(ctx, id)
}

func TestPvPInactivity_SkipsDeletedCharacter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second)
	now := t0

	charRepo := newMockCharRepo()
	roomRepo := newMemoryRoomRepository()
	transRepo := pvptest.NewMemoryTransitionRepository()
	timers := timertest.NewMemoryService()

	alice := createTestCharacter("char-a", "Alice", 500)
	bob := createTestCharacter("char-b", "Bob", 500)
	charRepo.add(alice)
	charRepo.add(bob)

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

	room, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "DeletedMember", Bet: 100, MaxMembers: 4, TargetWins: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, bob.ID, room.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	// Simulate Alice being deleted while still in the PvP waiting room.
	charRepo.mu.Lock()
	delete(charRepo.characters, alice.ID)
	charRepo.mu.Unlock()

	now = t0.Add(timer.DefaultIdleTimeout + time.Second)
	if err := svc.SweepInactiveRooms(ctx); err != nil {
		t.Fatalf("SweepInactiveRooms with deleted member: %v", err)
	}

	// Surviving member Bob receives PendingWake and sleep penalty; room is cleared.
	gotBob, err := charRepo.FindByID(ctx, bob.ID)
	if err != nil || !gotBob.PendingWake {
		t.Fatalf("Bob PendingWake=%v err=%v, want true", gotBob.PendingWake, err)
	}
	if locked, err := timers.IsLocked(ctx, timer.CategorySleep, bob.ID); err != nil || !locked {
		t.Fatalf("Bob IsLocked=%v err=%v, want true", locked, err)
	}
	if _, err := roomRepo.GetRoom(ctx, room.Room.ID); !errors.Is(err, pvp.ErrRoomNotFound) {
		t.Fatalf("GetRoom after cleanup err=%v, want ErrRoomNotFound", err)
	}
}

func TestPvPInactivity_FailsOnUnexpectedCharRepoError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second)
	now := t0

	baseRepo := newMockCharRepo()
	charRepo := &failingCharRepo{mockCharRepo: baseRepo}
	roomRepo := newMemoryRoomRepository()
	transRepo := pvptest.NewMemoryTransitionRepository()
	timers := timertest.NewMemoryService()

	alice := createTestCharacter("char-a", "Alice", 500)
	bob := createTestCharacter("char-b", "Bob", 500)
	baseRepo.add(alice)
	baseRepo.add(bob)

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

	room, err := svc.CreateRoom(ctx, alice.ID, pvp.CreateRoomRequest{Name: "UnexpectedErr", Bet: 100, MaxMembers: 4, TargetWins: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, bob.ID, room.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	wantErr := errors.New("db connection lost")
	charRepo.failID = alice.ID
	charRepo.failErr = wantErr

	now = t0.Add(timer.DefaultIdleTimeout + time.Second)
	if err := svc.SweepInactiveRooms(ctx); !errors.Is(err, wantErr) {
		t.Fatalf("SweepInactiveRooms err=%v, want %v", err, wantErr)
	}

	// Non-ErrNotFound error aborts before updating Bob or clearing the room.
	gotBob, err := baseRepo.FindByID(ctx, bob.ID)
	if err != nil || gotBob.PendingWake {
		t.Fatalf("Bob PendingWake=%v err=%v, want false", gotBob.PendingWake, err)
	}
	if _, err := roomRepo.GetRoom(ctx, room.Room.ID); err != nil {
		t.Fatalf("room should still exist after failed cleanup: %v", err)
	}
}
