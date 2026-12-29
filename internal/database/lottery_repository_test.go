package database_test

import (
	"context"
	"database/sql"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/database/testutil"
	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/testutil/lotterytest"
)

func lotteryIsolatedDB(t *testing.T) *sql.DB {
	t.Helper()
	return database.CreateTestDatabase(t, []string{
		"players",
		"characters",
		"character_depots",
		"character_lottery",
		"takarakuji_rounds",
		"takarakuji_tickets",
	}...)
}

func TestLotteryRepository_Integration(t *testing.T) {
	db := lotteryIsolatedDB(t)

	repo, err := database.NewLotteryRepository(db, lotterytest.AnyBuyer)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Create character with 100,000 gold
	char, err := database.CreateTestCharacter(ctx, db, "TakarakujiRepoTester")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = ? WHERE id = ?", 100000, char.ID); err != nil {
		t.Fatal(err)
	}

	// 2. Add 10 raffle tickets (e.g. from tavern meal or god wish)
	tickets, err := repo.AddRaffleTickets(ctx, char.ID, 10)
	if err != nil {
		t.Fatalf("AddRaffleTickets failed: %v", err)
	}
	if tickets != 10 {
		t.Errorf("tickets=%d, want 10", tickets)
	}

	// 3. Use 3 raffle tickets
	remaining, err := repo.UseRaffleTickets(ctx, char.ID, 3)
	if err != nil {
		t.Fatalf("UseRaffleTickets failed: %v", err)
	}
	if remaining != 7 {
		t.Errorf("remaining=%d, want 7", remaining)
	}

	// 4. Create Takarakuji round
	drawDate := time.Now().Add(10 * 24 * time.Hour).UTC()
	round, err := repo.CreateTakarakujiRound(ctx, lottery.TakarakujiRound{
		DrawDate:     drawDate,
		Prize1ItemID: "item-129",
		Prize1Amount: 1,
		Prize2ItemID: "weapon-40",
		Prize2Amount: 2,
		Prize3ItemID: "item-126",
		Prize3Amount: 3,
		CreatedAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateTakarakujiRound failed: %v", err)
	}
	if round.RoundID == 0 {
		t.Fatal("expected non-zero RoundID")
	}

	// 5. Get active round
	active, err := repo.GetActiveTakarakujiRound(ctx)
	if err != nil {
		t.Fatalf("GetActiveTakarakujiRound failed: %v", err)
	}
	if active.RoundID != round.RoundID {
		t.Errorf("active.RoundID = %d, want %d", active.RoundID, round.RoundID)
	}

	// 6. Check purchased before buying
	hasBought, err := repo.HasCharacterPurchasedTakarakuji(ctx, round.RoundID, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if hasBought {
		t.Error("expected hasBought to be false")
	}

	// 7. Purchase Takarakuji ticket (30,000 gold)
	tkt, updatedChar, err := repo.PurchaseTakarakujiTicket(ctx, round.RoundID, char.ID, lottery.TakarakujiCostGold)
	if err != nil {
		t.Fatalf("PurchaseTakarakujiTicket failed: %v", err)
	}
	if tkt.ID == "" || updatedChar.Money != 100000-lottery.TakarakujiCostGold {
		t.Errorf("ticket ID = %s, money = %d, want money = %d", tkt.ID, updatedChar.Money, 100000-lottery.TakarakujiCostGold)
	}

	// 8. Check purchased after buying
	hasBought, err = repo.HasCharacterPurchasedTakarakuji(ctx, round.RoundID, char.ID)
	if err != nil || !hasBought {
		t.Errorf("expected hasBought to be true, got %v, err: %v", hasBought, err)
	}

	// 9. Second purchase attempt -> ErrAlreadyPurchased
	_, _, err = repo.PurchaseTakarakujiTicket(ctx, round.RoundID, char.ID, lottery.TakarakujiCostGold)
	if !errors.Is(err, lottery.ErrAlreadyPurchased) {
		t.Errorf("expected ErrAlreadyPurchased, got: %v", err)
	}

	// 10. List round tickets
	roundTickets, err := repo.ListRoundTakarakujiTickets(ctx, round.RoundID)
	if err != nil {
		t.Fatal(err)
	}
	if len(roundTickets) != 1 {
		t.Errorf("len(roundTickets) = %d, want 1", len(roundTickets))
	}

	// 11. A drawn round goes with its tickets, once.
	if err := repo.DeleteTakarakujiRound(ctx, round.RoundID); err != nil {
		t.Fatalf("DeleteTakarakujiRound failed: %v", err)
	}
	if tickets, err := repo.ListRoundTakarakujiTickets(ctx, round.RoundID); err != nil || len(tickets) != 0 {
		t.Fatalf("tickets after the draw = %+v, %v", tickets, err)
	}
	if err := repo.DeleteTakarakujiRound(ctx, round.RoundID); !errors.Is(err, lottery.ErrAlreadyDrawn) {
		t.Fatalf("second DeleteTakarakujiRound = %v, want ErrAlreadyDrawn", err)
	}

	// 12. A purchase that read the round before the draw is refused.
	if _, _, err := repo.PurchaseTakarakujiTicket(ctx, round.RoundID, char.ID, lottery.TakarakujiCostGold); !errors.Is(err, lottery.ErrAlreadyDrawn) {
		t.Fatalf("purchase after the draw = %v, want ErrAlreadyDrawn", err)
	}

	// 13. A deleted number is not used again.
	next, err := repo.CreateTakarakujiRound(ctx, round)
	if err != nil || next.RoundID <= round.RoundID {
		t.Fatalf("next round = %+v, %v, want a number above %d", next, err, round.RoundID)
	}
}

func TestLotteryRepository_DeleteTakarakujiRound_ConcurrencyStress_Database(t *testing.T) {
	db := lotteryIsolatedDB(t)
	repo, err := database.NewLotteryRepository(db, lotterytest.AnyBuyer)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	char, err := database.CreateTestCharacterWithFunds(ctx, db, "TakarakujiStressChar", 100000)
	if err != nil {
		t.Fatal(err)
	}
	round, err := repo.CreateTakarakujiRound(ctx, lottery.TakarakujiRound{
		DrawDate:     now.Add(-time.Hour),
		Prize1ItemID: "item-129",
		Prize1Amount: 1,
		Prize2ItemID: "weapon-40",
		Prize2Amount: 2,
		Prize3ItemID: "item-126",
		Prize3Amount: 3,
		CreatedAt:    now.Add(-2 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.PurchaseTakarakujiTicket(ctx, round.RoundID, char.ID, lottery.TakarakujiCostGold); err != nil {
		t.Fatal(err)
	}

	var draws atomic.Int32
	res := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(int, int) error {
		err := repo.DeleteTakarakujiRound(ctx, round.RoundID)
		if err == nil {
			draws.Add(1)
		} else if !errors.Is(err, lottery.ErrAlreadyDrawn) {
			return err
		}
		return nil
	})
	if res.Deadlocks > 0 || res.Failures > 0 {
		t.Fatalf("unexpected concurrency failures: %+v", res)
	}
	if got := draws.Load(); got != 1 {
		t.Fatalf("round drawn %d times, want 1", got)
	}
}
