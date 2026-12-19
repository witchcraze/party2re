package database_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/database/testutil"
	"github.com/witchcraze/party2re/internal/lottery"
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

	repo, err := database.NewLotteryRepository(db)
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
		IsDrawn:      false,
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

	// 11. Settle round
	winningItem := "item-129"
	tkt.WonRank = 1
	tkt.WonItemID = &winningItem
	if err := repo.SettleTakarakujiRound(ctx, round.RoundID, time.Now().UTC(), []lottery.TakarakujiTicket{tkt}); err != nil {
		t.Fatalf("SettleTakarakujiRound failed: %v", err)
	}

	// 12. Check settled ticket
	settled, err := repo.ListRoundTakarakujiTickets(ctx, round.RoundID)
	if err != nil || len(settled) != 1 {
		t.Fatalf("settled tickets = %+v, %v", settled, err)
	}
	charTkt := settled[0]
	if charTkt.WonRank != 1 || charTkt.WonItemID == nil || *charTkt.WonItemID != "item-129" {
		t.Errorf("charTkt = %+v", charTkt)
	}
}

func TestLotteryRepository_SettleTakarakujiRound_Conflict_Database(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" {
		t.Skip("PARTY2_DB_DSN is not set")
	}
	adminDSN := os.Getenv("PARTY2_TEST_DB_ADMIN_DSN")
	if adminDSN == "" {
		t.Fatal("PARTY2_TEST_DB_ADMIN_DSN is required for dedicated database tests")
	}
	adminCfg, err := mysql.ParseDSN(adminDSN)
	if err != nil {
		t.Fatal(err)
	}

	for _, foundRows := range []bool{false, true} {
		t.Run(fmt.Sprintf("clientFoundRows=%t", foundRows), func(t *testing.T) {
			ctx := context.Background()
			baseDB := lotteryIsolatedDB(t)
			var dbName string
			if err := baseDB.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&dbName); err != nil {
				t.Fatal(err)
			}

			cfgCopy := *adminCfg
			cfgCopy.DBName = dbName
			cfgCopy.ParseTime = true
			cfgCopy.ClientFoundRows = foundRows
			db, err := database.OpenWithConfig(database.DefaultConfig(cfgCopy.FormatDSN()))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(); err != nil {
					t.Error(err)
				}
			})

			repo, err := database.NewLotteryRepository(db)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC().Truncate(time.Second)

			char1, err := database.CreateTestCharacterWithFunds(ctx, db, "TakarakujiWinner1", 100000)
			if err != nil {
				t.Fatal(err)
			}
			char2, err := database.CreateTestCharacterWithFunds(ctx, db, "TakarakujiOther2", 100000)
			if err != nil {
				t.Fatal(err)
			}

			round, err := repo.CreateTakarakujiRound(ctx, lottery.TakarakujiRound{
				DrawDate:     now.Add(-time.Hour),
				IsDrawn:      false,
				Prize1ItemID: "item-129",
				Prize1Amount: 1,
				Prize2ItemID: "weapon-40",
				Prize2Amount: 2,
				Prize3ItemID: "item-126",
				Prize3Amount: 3,
				CreatedAt:    now.Add(-2 * time.Hour),
			})
			if err != nil {
				t.Fatalf("CreateTakarakujiRound failed: %v", err)
			}

			tkt1, _, err := repo.PurchaseTakarakujiTicket(ctx, round.RoundID, char1.ID, lottery.TakarakujiCostGold)
			if err != nil {
				t.Fatalf("PurchaseTakarakujiTicket char1 failed: %v", err)
			}
			tkt2, _, err := repo.PurchaseTakarakujiTicket(ctx, round.RoundID, char2.ID, lottery.TakarakujiCostGold)
			if err != nil {
				t.Fatalf("PurchaseTakarakujiTicket char2 failed: %v", err)
			}

			// First settlement succeeds.
			firstDrawnAt := now
			firstItem := "item-129"
			tkt1Win := tkt1
			tkt1Win.WonRank = 1
			tkt1Win.WonItemID = &firstItem
			if err := repo.SettleTakarakujiRound(ctx, round.RoundID, firstDrawnAt, []lottery.TakarakujiTicket{tkt1Win}); err != nil {
				t.Fatalf("first SettleTakarakujiRound failed: %v", err)
			}

			// Second settlement on the same round must return ErrAlreadyDrawn and leave drawn_at & tickets untouched.
			secondDrawnAt := now.Add(10 * time.Minute)
			overrideItem1 := "weapon-40"
			overrideItem2 := "item-126"
			tkt1Override := tkt1
			tkt1Override.WonRank = 2
			tkt1Override.WonItemID = &overrideItem1
			tkt2Override := tkt2
			tkt2Override.WonRank = 3
			tkt2Override.WonItemID = &overrideItem2
			err = repo.SettleTakarakujiRound(ctx, round.RoundID, secondDrawnAt, []lottery.TakarakujiTicket{tkt1Override, tkt2Override})
			if !errors.Is(err, lottery.ErrAlreadyDrawn) {
				t.Fatalf("second SettleTakarakujiRound err = %v, want ErrAlreadyDrawn", err)
			}

			var isDrawn bool
			var gotDrawnAt time.Time
			if err := db.QueryRowContext(ctx, "SELECT is_drawn, drawn_at FROM takarakuji_rounds WHERE round_id = ?", round.RoundID).Scan(&isDrawn, &gotDrawnAt); err != nil {
				t.Fatalf("querying round failed: %v", err)
			}
			if !isDrawn || !gotDrawnAt.Equal(firstDrawnAt) {
				t.Fatalf("round state = (is_drawn=%v, drawn_at=%v), want (true, %v)", isDrawn, gotDrawnAt, firstDrawnAt)
			}

			tickets, err := repo.ListRoundTakarakujiTickets(ctx, round.RoundID)
			if err != nil || len(tickets) != 2 {
				t.Fatalf("ListRoundTakarakujiTickets = %+v, %v", tickets, err)
			}
			byID := map[string]lottery.TakarakujiTicket{
				tickets[0].ID: tickets[0],
				tickets[1].ID: tickets[1],
			}
			got1 := byID[tkt1.ID]
			if got1.WonRank != 1 || got1.WonItemID == nil || *got1.WonItemID != firstItem {
				t.Fatalf("ticket 1 mutated after conflict: %+v", got1)
			}
			got2 := byID[tkt2.ID]
			if got2.WonRank != 0 || got2.WonItemID != nil {
				t.Fatalf("ticket 2 mutated after conflict: %+v", got2)
			}

			// Missing round must also return ErrAlreadyDrawn without mutating tickets.
			err = repo.SettleTakarakujiRound(ctx, round.RoundID+99999, secondDrawnAt, []lottery.TakarakujiTicket{tkt2Override})
			if !errors.Is(err, lottery.ErrAlreadyDrawn) {
				t.Fatalf("missing round SettleTakarakujiRound err = %v, want ErrAlreadyDrawn", err)
			}
			tickets, err = repo.ListRoundTakarakujiTickets(ctx, round.RoundID)
			if err != nil {
				t.Fatalf("ListRoundTakarakujiTickets after missing round failed: %v", err)
			}
			for _, tk := range tickets {
				if tk.ID == tkt2.ID && (tk.WonRank != 0 || tk.WonItemID != nil) {
					t.Fatalf("ticket 2 mutated on missing round settlement: %+v", tk)
				}
			}
		})
	}
}

func TestLotteryRepository_SettleTakarakujiRound_ConcurrencyStress_Database(t *testing.T) {
	db := lotteryIsolatedDB(t)
	repo, err := database.NewLotteryRepository(db)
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
		IsDrawn:      false,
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
	tkt, _, err := repo.PurchaseTakarakujiTicket(ctx, round.RoundID, char.ID, lottery.TakarakujiCostGold)
	if err != nil {
		t.Fatal(err)
	}

	var settledCount atomic.Int32
	var winningWorker atomic.Int32
	var winningOp atomic.Int32
	winningWorker.Store(-1)
	winningOp.Store(-1)

	cfg := testutil.GetStressConfig()
	res := testutil.RunConcurrentStressTest(t, cfg, func(workerID, op int) error {
		itemID := fmt.Sprintf("item-w%d-op%d", workerID, op)
		candidate := tkt
		candidate.WonRank = (workerID % 3) + 1
		candidate.WonItemID = &itemID
		err := repo.SettleTakarakujiRound(ctx, round.RoundID, now.Add(time.Duration(workerID+1)*time.Second), []lottery.TakarakujiTicket{candidate})
		if err == nil {
			settledCount.Add(1)
			winningWorker.Store(int32(workerID))
			winningOp.Store(int32(op))
			return nil
		}
		if errors.Is(err, lottery.ErrAlreadyDrawn) {
			return nil
		}
		return err
	})
	if res.Deadlocks > 0 || res.Failures > 0 {
		t.Fatalf("unexpected concurrency failures: %+v", res)
	}
	if got := settledCount.Load(); got != 1 {
		t.Fatalf("settledCount = %d, want 1", got)
	}

	winner := int(winningWorker.Load())
	winnerOp := int(winningOp.Load())
	var isDrawn bool
	var gotDrawnAt time.Time
	if err := db.QueryRowContext(ctx, "SELECT is_drawn, drawn_at FROM takarakuji_rounds WHERE round_id = ?", round.RoundID).Scan(&isDrawn, &gotDrawnAt); err != nil {
		t.Fatal(err)
	}
	wantDrawnAt := now.Add(time.Duration(winner+1) * time.Second)
	if !isDrawn || !gotDrawnAt.Equal(wantDrawnAt) {
		t.Fatalf("round state = (is_drawn=%v, drawn_at=%v), want (true, %v)", isDrawn, gotDrawnAt, wantDrawnAt)
	}
	tickets, err := repo.ListRoundTakarakujiTickets(ctx, round.RoundID)
	wantRank := (winner % 3) + 1
	wantItemID := fmt.Sprintf("item-w%d-op%d", winner, winnerOp)
	if err != nil || len(tickets) != 1 || tickets[0].WonRank != wantRank || tickets[0].WonItemID == nil || *tickets[0].WonItemID != wantItemID {
		t.Fatalf("unexpected settled ticket: %+v (want rank=%d item=%s), err=%v", tickets, wantRank, wantItemID, err)
	}
}
