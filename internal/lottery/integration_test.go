package lottery_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/lottery"
)

func takarakujiIsolatedDB(t *testing.T) *sql.DB {
	t.Helper()
	return database.CreateTestDatabase(t, []string{
		"players",
		"characters",
		"character_depots",
		"depot_items",
		"character_delivery_notices",
		"character_monster_book",
		"character_item_collection",
		"character_collection_completions",
		"takarakuji_rounds",
		"takarakuji_tickets",
	}...)
}

func TestTakarakujiDatabaseIntegration(t *testing.T) {
	db := takarakujiIsolatedDB(t)

	lotteryRepo, err := database.NewLotteryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depotRepo, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	txProvider := database.NewTransactionProvider(db)
	itemCatalog, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	colRepo, err := database.NewCollectionRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	svc, err := lottery.NewService(lotteryRepo,
		lottery.WithCharacterRepository(charRepo),
		lottery.WithDepotRepository(depotRepo),
		lottery.WithItemDefinitionProvider(itemCatalog),
		lottery.WithTransactionProvider(txProvider),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Create main test character with 100,000 gold
	char1, err := database.CreateTestCharacter(ctx, db, "TakarakujiPlayer1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = ? WHERE id = ?", 100000, char1.ID); err != nil {
		t.Fatal(err)
	}

	// 2. Get initial status (auto-initializes round if none)
	status, err := svc.GetTakarakujiStatus(ctx)
	if err != nil {
		t.Fatalf("GetTakarakujiStatus failed: %v", err)
	}
	if status.TicketPrice != 30000 || status.MaxTickets != 20 {
		t.Fatalf("unexpected status: %+v", status)
	}

	// 3. Buy ticket for char1
	res1, err := svc.BuyTakarakujiTicket(ctx, char1.ID)
	if err != nil {
		t.Fatalf("BuyTakarakujiTicket failed: %v", err)
	}
	if res1.RemainingGold != 70000 {
		t.Errorf("char1 remaining gold = %d; want 70000", res1.RemainingGold)
	}
	if res1.Ticket.RoundID != status.RoundID {
		t.Errorf("ticket round = %d; want %d", res1.Ticket.RoundID, status.RoundID)
	}

	// 4. Duplicate purchase attempt by char1 -> must fail with ErrAlreadyPurchased
	_, err = svc.BuyTakarakujiTicket(ctx, char1.ID)
	if !errors.Is(err, lottery.ErrAlreadyPurchased) {
		t.Fatalf("expected ErrAlreadyPurchased, got: %v", err)
	}

	// 5. Buy tickets 2..19 with unique characters (19 tickets total)
	for i := 2; i <= 19; i++ {
		charName := fmt.Sprintf("TakarakujiBuyer%d_%d", i, time.Now().UnixNano())
		c, err := database.CreateTestCharacter(ctx, db, charName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, "UPDATE characters SET money = ? WHERE id = ?", 50000, c.ID); err != nil {
			t.Fatal(err)
		}
		_, err = svc.BuyTakarakujiTicket(ctx, c.ID)
		if err != nil {
			t.Fatalf("failed buying ticket for buyer %d: %v", i, err)
		}
	}

	// 5b. Concurrently compete for the final (20th) ticket with 10 buyers
	const concurrentBuyers = 10
	raceBuyers := make([]string, concurrentBuyers)
	for i := 0; i < concurrentBuyers; i++ {
		charName := fmt.Sprintf("TakarakujiRaceBuyer%d_%d", i, time.Now().UnixNano())
		c, err := database.CreateTestCharacter(ctx, db, charName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, "UPDATE characters SET money = ? WHERE id = ?", 50000, c.ID); err != nil {
			t.Fatal(err)
		}
		raceBuyers[i] = c.ID
	}

	var wg sync.WaitGroup
	errCh := make(chan error, concurrentBuyers)
	startBarrier := make(chan struct{})

	for i := 0; i < concurrentBuyers; i++ {
		wg.Add(1)
		buyerID := raceBuyers[i]
		go func() {
			defer wg.Done()
			<-startBarrier
			_, pErr := svc.BuyTakarakujiTicket(ctx, buyerID)
			errCh <- pErr
		}()
	}

	close(startBarrier)
	wg.Wait()
	close(errCh)

	var successCount, soldOutCount int
	for pErr := range errCh {
		if pErr == nil {
			successCount++
		} else if errors.Is(pErr, lottery.ErrSoldOut) {
			soldOutCount++
		} else {
			t.Errorf("unexpected error in concurrent buy: %v", pErr)
		}
	}

	if successCount != 1 {
		t.Errorf("concurrent successCount = %d, want 1", successCount)
	}
	if soldOutCount != concurrentBuyers-1 {
		t.Errorf("concurrent soldOutCount = %d, want %d", soldOutCount, concurrentBuyers-1)
	}

	// 6. 21st ticket attempt with a new character -> must fail with ErrSoldOut
	char21, err := database.CreateTestCharacter(ctx, db, "TakarakujiLateBuyer")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = ? WHERE id = ?", 50000, char21.ID); err != nil {
		t.Fatal(err)
	}
	_, err = svc.BuyTakarakujiTicket(ctx, char21.ID)
	if !errors.Is(err, lottery.ErrSoldOut) {
		t.Fatalf("expected ErrSoldOut, got: %v", err)
	}

	// 7. Verify status reports sold out
	statusSold, err := svc.GetTakarakujiStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if statusSold.SoldCount != 20 || statusSold.RemainingTickets != 0 || !statusSold.IsSoldOut {
		t.Errorf("expected sold out status, got: %+v", statusSold)
	}

	// 8. Execute draw: premature attempt must return ErrNotReadyToDraw
	_, err = svc.DrawTakarakuji(ctx, time.Now().UTC())
	if !errors.Is(err, lottery.ErrNotReadyToDraw) {
		t.Fatalf("expected ErrNotReadyToDraw when drawing before draw_date, got: %v", err)
	}

	// 8b. Execute draw at scheduled draw date
	drawResult, err := svc.DrawTakarakuji(ctx, status.DrawDate.Add(time.Second))
	if err != nil {
		t.Fatalf("DrawTakarakuji failed: %v", err)
	}
	if drawResult.RoundID != status.RoundID {
		t.Errorf("drawResult.RoundID = %d; want %d", drawResult.RoundID, status.RoundID)
	}
	if drawResult.NextRound.RoundID == 0 {
		t.Errorf("expected new round created, got: %+v", drawResult.NextRound)
	}

	// 9. Check winners and verify prize delivery to Depot and proper collection category recording
	for _, w := range drawResult.Winners {
		if !w.IsDummy {
			dp, err := depotRepo.FindByCharacterID(ctx, w.CharacterID)
			if err != nil {
				t.Errorf("failed getting depot for winner %s: %v", w.CharacterID, err)
			}
			found := false
			for _, it := range dp.Items {
				if it.DefinitionID == w.ItemID {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("winner %s depot does not contain won prize %s", w.CharacterID, w.ItemID)
			}

			// Verify prize delivery does not record item collection (takarakuzi.cgi:237).
			colEntries, err := colRepo.GetItemCollection(ctx, w.CharacterID, "")
			if err != nil {
				t.Errorf("failed getting collection for winner %s: %v", w.CharacterID, err)
			}
			if len(colEntries) != 0 {
				t.Errorf("winner %s depot prize %s must not record collection before withdrawal, got %+v", w.CharacterID, w.ItemID, colEntries)
			}
		}
	}
}

// TestTakarakujiDatabaseIsolation_SharedDataPreserved verifies that running Takarakuji
// integration tests does not delete or overwrite pre-existing rounds and tickets in the
// shared database configured by PARTY2_DB_DSN (#1396).
func TestTakarakujiDatabaseIsolation_SharedDataPreserved(t *testing.T) {
	ctx := context.Background()
	sharedDB := takarakujiIsolatedDB(t)
	var simulatedSharedName string
	if err := sharedDB.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&simulatedSharedName); err != nil {
		t.Fatal(err)
	}
	cfg, err := mysql.ParseDSN(os.Getenv("PARTY2_TEST_DB_ADMIN_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.DBName = simulatedSharedName
	simulatedSharedDSN := cfg.FormatDSN()

	// Insert canary pre-existing round and ticket into the simulated shared DB.
	canaryChar, err := database.CreateTestCharacter(ctx, sharedDB, "CanaryChar")
	if err != nil {
		t.Fatal(err)
	}
	canaryCharID := canaryChar.ID

	canaryRoundID := 88888
	if _, err := sharedDB.ExecContext(ctx, `
		INSERT INTO takarakuji_rounds (round_id, draw_date, is_drawn, prize_1_item_id, prize_2_item_id, prize_3_item_id)
		VALUES (?, '2099-01-01 00:00:00', FALSE, 'item-canary-1', 'item-canary-2', 'item-canary-3')
	`, canaryRoundID); err != nil {
		t.Fatal(err)
	}

	canaryTicketID := id.New()
	if _, err := sharedDB.ExecContext(ctx, `
		INSERT INTO takarakuji_tickets (id, round_id, character_id)
		VALUES (?, ?, ?)
	`, canaryTicketID, canaryRoundID, canaryCharID); err != nil {
		t.Fatal(err)
	}

	// Point PARTY2_DB_DSN to the simulated shared DB.
	t.Setenv("PARTY2_DB_DSN", simulatedSharedDSN)

	// Now instantiate isolated DB as Takarakuji integration tests do.
	isolatedDB := takarakujiIsolatedDB(t)

	// Verify isolatedDB is a different database and operations on it do not affect sharedDB.
	var isolatedDBName string
	if err := isolatedDB.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&isolatedDBName); err != nil {
		t.Fatal(err)
	}
	if isolatedDBName == simulatedSharedName {
		t.Fatalf("isolatedDB must not be the shared DB (%s)", simulatedSharedName)
	}

	// Run Takarakuji service operations in the isolated DB.
	isoLotteryRepo, err := database.NewLotteryRepository(isolatedDB)
	if err != nil {
		t.Fatal(err)
	}
	isoCharRepo, err := database.NewCharacterRepository(isolatedDB)
	if err != nil {
		t.Fatal(err)
	}
	isoDepotRepo, err := database.NewDepotRepository(isolatedDB)
	if err != nil {
		t.Fatal(err)
	}
	isoItemCatalog, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	isoTxProvider := database.NewTransactionProvider(isolatedDB)

	isoSvc, err := lottery.NewService(isoLotteryRepo,
		lottery.WithCharacterRepository(isoCharRepo),
		lottery.WithDepotRepository(isoDepotRepo),
		lottery.WithItemDefinitionProvider(isoItemCatalog),
		lottery.WithTransactionProvider(isoTxProvider),
	)
	if err != nil {
		t.Fatal(err)
	}

	// In the isolated DB, get status (creates round 1 in isolated DB).
	status, err := isoSvc.GetTakarakujiStatus(ctx)
	if err != nil {
		t.Fatalf("GetTakarakujiStatus failed: %v", err)
	}
	if status.RoundID == canaryRoundID {
		t.Fatalf("isolated status round ID (%d) matches canary round ID (%d)", status.RoundID, canaryRoundID)
	}

	// CRITICAL ASSERTION: The canary round and ticket in the simulated shared DB MUST still exist!
	var roundCount int
	if err := sharedDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM takarakuji_rounds WHERE round_id = ?", canaryRoundID).Scan(&roundCount); err != nil {
		t.Fatal(err)
	}
	if roundCount != 1 {
		t.Errorf("canary round was lost from shared DB: count = %d, want 1", roundCount)
	}

	var ticketCount int
	if err := sharedDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM takarakuji_tickets WHERE id = ?", canaryTicketID).Scan(&ticketCount); err != nil {
		t.Fatal(err)
	}
	if ticketCount != 1 {
		t.Errorf("canary ticket was lost from shared DB: count = %d, want 1", ticketCount)
	}
}

func TestRaffleDatabaseIntegration(t *testing.T) {
	db := database.OpenTestDB(t)

	lotteryRepo, err := database.NewLotteryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	invRepo, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depotRepo, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	itemCatalog, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}

	txProvider := database.NewTransactionProvider(db)

	svc, err := lottery.NewService(lotteryRepo,
		lottery.WithCharacterRepository(charRepo),
		lottery.WithInventoryRepository(invRepo),
		lottery.WithDepotRepository(depotRepo),
		lottery.WithItemDefinitionProvider(itemCatalog),
		lottery.WithTransactionProvider(txProvider),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	t.Run("Boundary 299/300/301 Tickets on Real DB", func(t *testing.T) {
		// 299 tickets -> Standard Raffle (3 tickets consumed, 296 left)
		char299, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("Raffle299_%d", time.Now().UnixNano()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lotteryRepo.AddRaffleTickets(ctx, char299.ID, 299); err != nil {
			t.Fatal(err)
		}

		res299, remaining299, _, err := svc.PlayRaffle(ctx, char299.ID)
		if err != nil {
			t.Fatalf("PlayRaffle 299 failed: %v", err)
		}
		if res299.RaffleType != lottery.RaffleStandard {
			t.Errorf("expected RaffleStandard for 299 tickets, got %s", res299.RaffleType)
		}
		if res299.TicketsUsed != 3 {
			t.Errorf("expected 3 tickets used, got %d", res299.TicketsUsed)
		}
		if remaining299 != 296 {
			t.Errorf("expected 296 remaining tickets, got %d", remaining299)
		}
		dbTickets299, err := lotteryRepo.GetRaffleTickets(ctx, char299.ID)
		if err != nil || dbTickets299 != 296 {
			t.Errorf("DB tickets = %d; want 296 (err=%v)", dbTickets299, err)
		}

		// 300 tickets -> Special Raffle (300 tickets consumed, 0 left)
		char300, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("Raffle300_%d", time.Now().UnixNano()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lotteryRepo.AddRaffleTickets(ctx, char300.ID, 300); err != nil {
			t.Fatal(err)
		}

		res300, remaining300, _, err := svc.PlayRaffle(ctx, char300.ID)
		if err != nil {
			t.Fatalf("PlayRaffle 300 failed: %v", err)
		}
		if res300.RaffleType != lottery.RaffleSpecial {
			t.Errorf("expected RaffleSpecial for 300 tickets, got %s", res300.RaffleType)
		}
		if res300.TicketsUsed != 300 {
			t.Errorf("expected 300 tickets used, got %d", res300.TicketsUsed)
		}
		if remaining300 != 0 {
			t.Errorf("expected 0 remaining tickets, got %d", remaining300)
		}
		dbTickets300, err := lotteryRepo.GetRaffleTickets(ctx, char300.ID)
		if err != nil || dbTickets300 != 0 {
			t.Errorf("DB tickets = %d; want 0 (err=%v)", dbTickets300, err)
		}

		// 301 tickets -> Special Raffle (300 tickets consumed, 1 left)
		char301, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("Raffle301_%d", time.Now().UnixNano()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lotteryRepo.AddRaffleTickets(ctx, char301.ID, 301); err != nil {
			t.Fatal(err)
		}

		res301, remaining301, _, err := svc.PlayRaffle(ctx, char301.ID)
		if err != nil {
			t.Fatalf("PlayRaffle 301 failed: %v", err)
		}
		if res301.RaffleType != lottery.RaffleSpecial {
			t.Errorf("expected RaffleSpecial for 301 tickets, got %s", res301.RaffleType)
		}
		if res301.TicketsUsed != 300 {
			t.Errorf("expected 300 tickets used, got %d", res301.TicketsUsed)
		}
		if remaining301 != 1 {
			t.Errorf("expected 1 remaining tickets, got %d", remaining301)
		}
		dbTickets301, err := lotteryRepo.GetRaffleTickets(ctx, char301.ID)
		if err != nil || dbTickets301 != 1 {
			t.Errorf("DB tickets = %d; want 1 (err=%v)", dbTickets301, err)
		}
	})

	t.Run("Concurrent Draws with 300 Tickets - Strictly 1 Special Draw and Zero Stale Mode", func(t *testing.T) {
		char, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("RaffleRace300_%d", time.Now().UnixNano()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lotteryRepo.AddRaffleTickets(ctx, char.ID, 300); err != nil {
			t.Fatal(err)
		}

		const workers = 10
		var wg sync.WaitGroup
		startBarrier := make(chan struct{})
		results := make(chan error, workers)
		types := make(chan lottery.RaffleType, workers)

		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-startBarrier
				res, _, _, pErr := svc.PlayRaffle(ctx, char.ID)
				if pErr == nil {
					types <- res.RaffleType
				}
				results <- pErr
			}()
		}

		close(startBarrier)
		wg.Wait()
		close(results)
		close(types)

		successCount := 0
		insufficientCount := 0
		for pErr := range results {
			if pErr == nil {
				successCount++
			} else if errors.Is(pErr, lottery.ErrInsufficientTickets) {
				insufficientCount++
			} else {
				t.Errorf("unexpected error in concurrent draw: %v", pErr)
			}
		}

		if successCount != 1 {
			t.Fatalf("expected exactly 1 successful draw, got %d", successCount)
		}
		if insufficientCount != workers-1 {
			t.Fatalf("expected %d insufficient ticket errors, got %d", workers-1, insufficientCount)
		}

		for rType := range types {
			if rType != lottery.RaffleSpecial {
				t.Errorf("expected winning draw to be RaffleSpecial, got %s", rType)
			}
		}

		remaining, err := lotteryRepo.GetRaffleTickets(ctx, char.ID)
		if err != nil || remaining != 0 {
			t.Errorf("DB remaining tickets = %d; want 0 (err=%v)", remaining, err)
		}
	})

	t.Run("Concurrent Draws with 303 Tickets - Exactly 1 Special and 1 Standard Draw", func(t *testing.T) {
		char, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("RaffleRace303_%d", time.Now().UnixNano()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lotteryRepo.AddRaffleTickets(ctx, char.ID, 303); err != nil {
			t.Fatal(err)
		}

		const workers = 10
		var wg sync.WaitGroup
		startBarrier := make(chan struct{})
		results := make(chan error, workers)
		types := make(chan lottery.RaffleType, workers)

		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-startBarrier
				res, _, _, pErr := svc.PlayRaffle(ctx, char.ID)
				if pErr == nil {
					types <- res.RaffleType
				}
				results <- pErr
			}()
		}

		close(startBarrier)
		wg.Wait()
		close(results)
		close(types)

		successCount := 0
		insufficientCount := 0
		for pErr := range results {
			if pErr == nil {
				successCount++
			} else if errors.Is(pErr, lottery.ErrInsufficientTickets) {
				insufficientCount++
			} else {
				t.Errorf("unexpected error in concurrent draw: %v", pErr)
			}
		}

		if successCount != 2 {
			t.Fatalf("expected exactly 2 successful draws, got %d", successCount)
		}
		if insufficientCount != workers-2 {
			t.Fatalf("expected %d insufficient ticket errors, got %d", workers-2, insufficientCount)
		}

		var specialCount, standardCount int
		for rType := range types {
			if rType == lottery.RaffleSpecial {
				specialCount++
			} else if rType == lottery.RaffleStandard {
				standardCount++
			}
		}

		if specialCount != 1 || standardCount != 1 {
			t.Errorf("expected 1 Special and 1 Standard, got %d Special and %d Standard", specialCount, standardCount)
		}

		remaining, err := lotteryRepo.GetRaffleTickets(ctx, char.ID)
		if err != nil || remaining != 0 {
			t.Errorf("DB remaining tickets = %d; want 0 (err=%v)", remaining, err)
		}
	})

	t.Run("Does Not Record Collection on Hand or Depot Delivery", func(t *testing.T) {
		colRepo, err := database.NewCollectionRepository(db)
		if err != nil {
			t.Fatal(err)
		}

		testSvc, err := lottery.NewService(lotteryRepo,
			lottery.WithCharacterRepository(charRepo),
			lottery.WithInventoryRepository(invRepo),
			lottery.WithClock(fixedClock{now: time.Date(2026, time.October, 11, 12, 0, 0, 0, time.UTC)}),
			lottery.WithDepotRepository(depotRepo),
			lottery.WithItemDefinitionProvider(itemCatalog),
			lottery.WithTransactionProvider(txProvider),
		)
		if err != nil {
			t.Fatal(err)
		}

		origReader := rand.Reader
		rand.Reader = &zeroRollReader{orig: origReader}
		defer func() { rand.Reader = origReader }()

		// 1. Empty tool hand: prize lands in inventory without collection recording.
		charHand, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("RaffleNoColHand_%d", time.Now().UnixNano()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lotteryRepo.AddRaffleTickets(ctx, charHand.ID, 3); err != nil {
			t.Fatal(err)
		}

		resHand, remainingHand, _, err := testSvc.PlayRaffle(ctx, charHand.ID)
		if err != nil {
			t.Fatalf("PlayRaffle (hand) failed: %v", err)
		}
		if resHand.Prize.ItemDefinitionID != "item-027" || resHand.TransferredToDepot || remainingHand != 0 {
			t.Fatalf("unexpected hand raffle result: res=%+v remaining=%d", resHand, remainingHand)
		}
		invHand, err := invRepo.FindByCharacterID(ctx, charHand.ID)
		if err != nil || len(invHand.Items) != 1 || invHand.Items[0].DefinitionID != "item-027" {
			t.Fatalf("inventory = %+v (err=%v), want 1 item-027", invHand.Items, err)
		}
		if colEntries, err := colRepo.GetItemCollection(ctx, charHand.ID, "item"); err != nil || len(colEntries) != 0 {
			t.Fatalf("collection entries for hand = %d (err=%v); want 0", len(colEntries), err)
		}

		// 2. Occupied tool hand: prize overflows to depot without collection recording.
		charDepot, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("RaffleNoColDepot_%d", time.Now().UnixNano()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lotteryRepo.AddRaffleTickets(ctx, charDepot.ID, 3); err != nil {
			t.Fatal(err)
		}
		invDepot, err := invRepo.FindByCharacterID(ctx, charDepot.ID)
		if err != nil {
			t.Fatal(err)
		}
		existing, err := coreitem.NewInstance("item-001", 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := invDepot.Add(existing); err != nil {
			t.Fatal(err)
		}
		if err := invRepo.Save(ctx, invDepot); err != nil {
			t.Fatal(err)
		}

		resDepot, remainingDepot, _, err := testSvc.PlayRaffle(ctx, charDepot.ID)
		if err != nil {
			t.Fatalf("PlayRaffle (depot) failed: %v", err)
		}
		if resDepot.Prize.ItemDefinitionID != "item-027" || !resDepot.TransferredToDepot || remainingDepot != 0 {
			t.Fatalf("unexpected depot raffle result: res=%+v remaining=%d", resDepot, remainingDepot)
		}
		dep, err := depotRepo.FindByCharacterID(ctx, charDepot.ID)
		if err != nil || len(dep.Items) != 1 || dep.Items[0].DefinitionID != "item-027" {
			t.Fatalf("depot = %+v (err=%v), want 1 item-027", dep.Items, err)
		}
		if colEntries, err := colRepo.GetItemCollection(ctx, charDepot.ID, "item"); err != nil || len(colEntries) != 0 {
			t.Fatalf("collection entries for depot = %d (err=%v); want 0", len(colEntries), err)
		}
	})
}

type conflictOnSettleLotteryRepo struct {
	*database.LotteryRepository
	db *sql.DB
}

func (r *conflictOnSettleLotteryRepo) SettleTakarakujiRound(ctx context.Context, roundID int, drawnAt time.Time, winningTickets []lottery.TakarakujiTicket) error {
	// Flip is_drawn inside the ambient tx right before delegating so the real
	// SettleTakarakujiRound SQL guard observes an already-drawn row (RowsAffected() == 0).
	if _, err := database.ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		UPDATE takarakuji_rounds SET is_drawn = TRUE, drawn_at = ? WHERE round_id = ?
	`, drawnAt.Add(-time.Minute), roundID); err != nil {
		return err
	}
	return r.LotteryRepository.SettleTakarakujiRound(ctx, roundID, drawnAt, winningTickets)
}

func TestTakarakujiDraw_SettlementConflictRollsBack_DatabaseIntegration(t *testing.T) {
	db := takarakujiIsolatedDB(t)
	ctx := context.Background()

	baseRepo, err := database.NewLotteryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depotRepo, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	homeRepo, err := database.NewHomeRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	homeSvc, err := home.NewService(homeRepo, charRepo, home.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}
	itemCatalog, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	txProvider := database.NewTransactionProvider(db)

	now := time.Now().UTC().Truncate(time.Second)
	round, err := baseRepo.CreateTakarakujiRound(ctx, lottery.TakarakujiRound{
		DrawDate:     now.Add(-time.Hour),
		IsDrawn:      false,
		Prize1ItemID: "item-129",
		Prize1Amount: 1,
		Prize2ItemID: "weapon-40",
		Prize2Amount: 1,
		Prize3ItemID: "item-126",
		Prize3Amount: 1,
		CreatedAt:    now.Add(-2 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Fill all 20 slots with real characters so DrawTakarakuji delivers prizes and notices before settling.
	for i := range lottery.TakarakujiMaxTickets {
		c, err := database.CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("TakarakujiConflictBuyer_%d", i), lottery.TakarakujiCostGold)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := baseRepo.PurchaseTakarakujiTicket(ctx, round.RoundID, c.ID, lottery.TakarakujiCostGold); err != nil {
			t.Fatal(err)
		}
	}

	svc, err := lottery.NewService(
		&conflictOnSettleLotteryRepo{LotteryRepository: baseRepo, db: db},
		lottery.WithCharacterRepository(charRepo),
		lottery.WithDepotRepository(depotRepo),
		lottery.WithDeliveryNotifier(homeSvc),
		lottery.WithItemDefinitionProvider(itemCatalog),
		lottery.WithTransactionProvider(txProvider),
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.DrawTakarakuji(ctx, now); !errors.Is(err, lottery.ErrAlreadyDrawn) {
		t.Fatalf("DrawTakarakuji err = %v, want ErrAlreadyDrawn", err)
	}

	// Entire transaction must have rolled back: round still undrawn, no next round,
	// no winning tickets, no depot prizes, and no delivery notices persisted.
	var isDrawn bool
	var drawnAt sql.NullTime
	if err := db.QueryRowContext(ctx, "SELECT is_drawn, drawn_at FROM takarakuji_rounds WHERE round_id = ?", round.RoundID).Scan(&isDrawn, &drawnAt); err != nil {
		t.Fatal(err)
	}
	if isDrawn || drawnAt.Valid {
		t.Fatalf("round state after rollback = (is_drawn=%v, drawn_at=%+v), want (false, NULL)", isDrawn, drawnAt)
	}

	for _, check := range []struct {
		query string
		want  int
	}{
		{"SELECT COUNT(*) FROM takarakuji_rounds", 1},
		{"SELECT COUNT(*) FROM takarakuji_tickets WHERE won_rank > 0 OR won_item_id IS NOT NULL", 0},
		{"SELECT COALESCE(SUM(quantity), 0) FROM depot_items", 0},
		{"SELECT COUNT(*) FROM character_delivery_notices", 0},
	} {
		var got int
		if err := db.QueryRowContext(ctx, check.query).Scan(&got); err != nil {
			t.Fatalf("%s failed: %v", check.query, err)
		}
		if got != check.want {
			t.Fatalf("%s = %d, want %d", check.query, got, check.want)
		}
	}
}

type zeroRollReader struct {
	orig io.Reader
}

func (r *zeroRollReader) Read(p []byte) (n int, err error) {
	if len(p) < 16 {
		for i := range p {
			p[i] = 0
		}
		return len(p), nil
	}
	return r.orig.Read(p)
}
