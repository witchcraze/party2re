package pvp_test

import (
	"context"
	"testing"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
)

func TestPvPIntegration_DisbandRefundTransactional(t *testing.T) {
	t.Parallel()
	db := database.OpenTestDB(t)

	ctx := context.Background()

	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	txProvider := database.NewTransactionProvider(db)

	c1, err := database.CreateTestCharacter(ctx, db, "PvP Leader")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := database.CreateTestCharacter(ctx, db, "PvP Member")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, c1, c2)

	// Give initial money: 1000G each
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = 1000 WHERE id IN (?, ?)", c1.ID, c2.ID); err != nil {
		t.Fatal(err)
	}

	roomRepo := newMemoryRoomRepository()
	svc, err := pvp.NewService(
		roomRepo,
		charRepo,
		pvptest.WithStubs(),
		pvp.WithTransactionProvider(txProvider),
		pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Leader creates room (bet 200G)
	detail, err := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{
		Name:       "IntegrationPvPRoom",
		Bet:        200,
		MaxMembers: 2,
		TargetWins: 1,
	})
	if err != nil {
		t.Fatalf("CreateRoom failed: %v", err)
	}

	// Member joins room
	_, err = svc.JoinRoom(ctx, c2.ID, detail.Room.ID, "")
	if err != nil {
		t.Fatalf("JoinRoom failed: %v", err)
	}

	// Verify both characters have 800G in DB
	c1DB, _ := charRepo.FindByID(ctx, c1.ID)
	c2DB, _ := charRepo.FindByID(ctx, c2.ID)
	if c1DB.Money != 800 || c2DB.Money != 800 {
		t.Fatalf("expected 800G in DB after bets, got c1=%d, c2=%d", c1DB.Money, c2DB.Money)
	}

	// Leader leaves room while member remains -> refunds only leader, promotes member to leader
	_, err = svc.LeaveRoom(ctx, c1.ID, detail.Room.ID)
	if err != nil {
		t.Fatalf("LeaveRoom failed: %v", err)
	}

	c1DBAfter, _ := charRepo.FindByID(ctx, c1.ID)
	c2DBAfter, _ := charRepo.FindByID(ctx, c2.ID)
	if c1DBAfter.Money != 1000 || c2DBAfter.Money != 800 {
		t.Fatalf("expected only leader refunded in DB (c1=1000, c2=800), got c1=%d, c2=%d", c1DBAfter.Money, c2DBAfter.Money)
	}

	// Remaining member (now leader) leaves -> disbands and refunds remaining bet
	if _, err := svc.LeaveRoom(ctx, c2.ID, detail.Room.ID); err != nil {
		t.Fatalf("final LeaveRoom failed: %v", err)
	}
	c2DBFinal, _ := charRepo.FindByID(ctx, c2.ID)
	if c2DBFinal.Money != 1000 {
		t.Fatalf("expected c2 refunded to 1000G in DB after disband, got %d", c2DBFinal.Money)
	}
}
