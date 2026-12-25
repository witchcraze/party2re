package pvp_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
)

type transactionalCharRepo struct {
	mu            sync.Mutex
	characters    map[string]corecharacter.Character
	failUpdateIDs map[string]error
	lockCalls     []string
}

func newTransactionalCharRepo() *transactionalCharRepo {
	return &transactionalCharRepo{
		characters:    make(map[string]corecharacter.Character),
		failUpdateIDs: make(map[string]error),
	}
}

func (r *transactionalCharRepo) add(c corecharacter.Character) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.characters[c.ID] = c
}

func (r *transactionalCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (r *transactionalCharRepo) FindByIDForUpdate(_ context.Context, id string) (corecharacter.Character, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lockCalls = append(r.lockCalls, id)
	c, ok := r.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (r *transactionalCharRepo) Update(_ context.Context, c corecharacter.Character) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err, ok := r.failUpdateIDs[c.ID]; ok {
		return err
	}
	r.characters[c.ID] = c
	return nil
}

func (r *transactionalCharRepo) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	r.mu.Lock()
	snapshot := make(map[string]corecharacter.Character, len(r.characters))
	for k, v := range r.characters {
		snapshot[k] = v
	}
	r.mu.Unlock()

	err := fn(ctx)
	if err != nil {
		r.mu.Lock()
		r.characters = snapshot
		r.mu.Unlock()
		return err
	}
	return nil
}

func (r *transactionalCharRepo) resetLockCalls() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lockCalls = nil
}

func (r *transactionalCharRepo) getLockCalls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	copied := make([]string, len(r.lockCalls))
	copy(copied, r.lockCalls)
	return copied
}

func TestSettlement_LeaveRoom_LeaderDisband_RollbackOnFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := newTransactionalCharRepo()
	roomRepo := newMemoryRoomRepository()

	c1 := createTestCharacter("char-3", "Leader", 500)
	c2 := createTestCharacter("char-1", "MemberA", 500)
	c3 := createTestCharacter("char-2", "MemberB", 500)
	charRepo.add(c1)
	charRepo.add(c2)
	charRepo.add(c3)

	svc, err := pvp.NewService(
		roomRepo,
		charRepo,
		pvptest.WithStubs(),
		pvp.WithTransactionProvider(charRepo),
		pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	detail, err := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{
		Name:       "ColosseumDisbandTest",
		Bet:        100,
		MaxMembers: 3,
		TargetWins: 1,
	})
	if err != nil {
		t.Fatalf("CreateRoom failed: %v", err)
	}

	_, err = svc.JoinRoom(ctx, c2.ID, detail.Room.ID, "")
	if err != nil {
		t.Fatalf("JoinRoom c2 failed: %v", err)
	}
	_, err = svc.JoinRoom(ctx, c3.ID, detail.Room.ID, "")
	if err != nil {
		t.Fatalf("JoinRoom c3 failed: %v", err)
	}

	// Each character should have 400G remaining
	for _, id := range []string{c1.ID, c2.ID, c3.ID} {
		c, _ := charRepo.FindByID(ctx, id)
		if c.Money != 400 {
			t.Fatalf("expected 400G for %s, got %d", id, c.Money)
		}
	}

	// Simulate persistence failure when updating char-3 (Leader)
	errDBFailure := errors.New("simulated database disk error")
	charRepo.failUpdateIDs["char-3"] = errDBFailure
	charRepo.resetLockCalls()

	// Leader leaves recruiting room -> refunds only leader (char-3), hands leadership to first remaining member on retry.
	_, err = svc.LeaveRoom(ctx, c1.ID, detail.Room.ID)
	if err == nil {
		t.Fatal("expected error on LeaveRoom, got nil")
	}
	if !errors.Is(err, errDBFailure) {
		t.Fatalf("expected error wrapping %v, got %v", errDBFailure, err)
	}

	// Verify atomic rollback: no character should have received a refund
	for _, id := range []string{c1.ID, c2.ID, c3.ID} {
		c, _ := charRepo.FindByID(ctx, id)
		if c.Money != 400 {
			t.Fatalf("expected 400G for %s after rollback, got %d", id, c.Money)
		}
	}

	// Verify room is NOT deleted or modified
	roomDetail, err := roomRepo.GetRoom(ctx, detail.Room.ID)
	if err != nil {
		t.Fatalf("expected room to still exist after failed refund, got %v", err)
	}
	if roomDetail.Room.Status != pvp.StatusRecruiting || roomDetail.Room.LeaderCharacterID != c1.ID {
		t.Fatalf("expected room still recruiting with original leader, got %+v", roomDetail.Room)
	}

	// Only the departing character is locked and refunded
	calls := charRepo.getLockCalls()
	if len(calls) != 1 || calls[0] != "char-3" {
		t.Fatalf("expected single lock call [char-3], got %v", calls)
	}
}

func TestSettlement_LeaveRoom_NonLeader_RollbackOnFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := newTransactionalCharRepo()
	roomRepo := newMemoryRoomRepository()

	c1 := createTestCharacter("char-1", "Leader", 500)
	c2 := createTestCharacter("char-2", "Member", 500)
	charRepo.add(c1)
	charRepo.add(c2)

	svc, err := pvp.NewService(
		roomRepo,
		charRepo,
		pvptest.WithStubs(),
		pvp.WithTransactionProvider(charRepo),
		pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	detail, err := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{
		Name:       "ColosseumNonLeaderTest",
		Bet:        100,
		MaxMembers: 2,
		TargetWins: 1,
	})
	if err != nil {
		t.Fatalf("CreateRoom failed: %v", err)
	}

	_, err = svc.JoinRoom(ctx, c2.ID, detail.Room.ID, "")
	if err != nil {
		t.Fatalf("JoinRoom c2 failed: %v", err)
	}

	// Fail update for c2 on leave
	errDB := errors.New("simulated lock timeout")
	charRepo.failUpdateIDs[c2.ID] = errDB

	_, err = svc.LeaveRoom(ctx, c2.ID, detail.Room.ID)
	if err == nil {
		t.Fatal("expected error on LeaveRoom, got nil")
	}

	// Money must still be 400G (not refunded)
	c2After, _ := charRepo.FindByID(ctx, c2.ID)
	if c2After.Money != 400 {
		t.Fatalf("expected 400G after rollback, got %d", c2After.Money)
	}

	// Room must still retain c2 as member and prize pool 200G
	r, err := roomRepo.GetRoom(ctx, detail.Room.ID)
	if err != nil {
		t.Fatalf("failed to get room: %v", err)
	}
	if len(r.Members) != 2 {
		t.Fatalf("expected 2 members still in room, got %d", len(r.Members))
	}
	if r.Room.PrizePool != 200 {
		t.Fatalf("expected prize pool 200, got %d", r.Room.PrizePool)
	}
}
