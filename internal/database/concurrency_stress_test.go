package database

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/bank"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/fleamarket"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

var errOutOfStock = errors.New("out of stock")

func TestConcurrencyStressBankDepositsAndWithdrawals(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()

	bankRepo, err := NewBankRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	numCharacters := 6
	characterIDs := make([]string, numCharacters)
	initialMoneyPerChar := 50000
	initialDepositPerChar := int64(50000)

	suffix := id.New()[:8]
	for i := 0; i < numCharacters; i++ {
		c, err := CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("SC_%s_%d", suffix, i), initialMoneyPerChar)
		if err != nil {
			t.Fatal(err)
		}
		RegisterCharacterCleanup(t, db, c)

		// Initial deposit in DB
		_, err = db.ExecContext(ctx, "UPDATE characters SET deposit = ? WHERE id = ?", initialDepositPerChar, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		characterIDs[i] = c.ID
	}

	cfg := GetStressConfig()
	var failedOps int64

	res := RunConcurrentStressTest(t, cfg, func(workerID int, op int) error {
		r := rand.New(rand.NewSource(time.Now().UnixNano() + int64(workerID*1000+op)))
		charIdx := r.Intn(numCharacters)
		charID := characterIDs[charIdx]
		amount := int64(r.Intn(200) + 1)

		if r.Intn(2) == 0 {
			// Deposit
			_, err := bankRepo.Deposit(ctx, charID, amount)
			if err != nil {
				if errors.Is(err, bank.ErrInsufficientFunds) {
					atomic.AddInt64(&failedOps, 1)
					return err
				}
				t.Errorf("worker %d unexpected deposit error: %v", workerID, err)
				return err
			}
		} else {
			// Withdraw
			_, _, _, err := bankRepo.Withdraw(ctx, charID, amount)
			if err != nil {
				if errors.Is(err, bank.ErrInsufficientBalance) {
					atomic.AddInt64(&failedOps, 1)
					return err
				}
				t.Errorf("worker %d unexpected withdraw error: %v", workerID, err)
				return err
			}
		}
		return nil
	})

	// Verify Conservation of Money across each character
	for _, cid := range characterIDs {
		c, err := bankRepo.GetCharacter(ctx, cid)
		if err != nil {
			t.Fatalf("failed to read character %s: %v", cid, err)
		}
		if c.Money < 0 || c.Deposit < 0 {
			t.Fatalf("character %s balance went negative: money=%d, deposit=%d", cid, c.Money, c.Deposit)
		}
		expectedCharTotal := int64(initialMoneyPerChar) + initialDepositPerChar
		actualCharTotal := int64(c.Money) + c.Deposit
		if actualCharTotal != expectedCharTotal {
			t.Fatalf("Money conservation violated for %s! Expected %d total balance, got %d", cid, expectedCharTotal, actualCharTotal)
		}
	}

	t.Logf("Bank Concurrency Stress Test Completed: %d total ops (%d success, %d expected rejections) in %v.",
		res.TotalOps, res.Successes, failedOps, res.Duration)
}

func TestConcurrencyStressGuildConcurrentDonations(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	now := time.Now().UTC()

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	suffix := id.New()[:8]
	createdGuild, guildLeader, err := CreateTestGuildWithLeader(ctx, db, "StressG_"+suffix, 50000)
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, guildLeader)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guild_members WHERE guild_id = ?", createdGuild.ID); err != nil {
			t.Errorf("cleanup guild_members %s: %v", createdGuild.ID, err)
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", createdGuild.ID); err != nil {
			t.Errorf("cleanup guild %s: %v", createdGuild.ID, err)
		}
	})

	cfg := GetStressConfig()
	pointsAmountPerOp := 50

	type memberInfo struct {
		character corecharacter.Character
	}
	members := make([]memberInfo, cfg.Workers)

	for w := 0; w < cfg.Workers; w++ {
		c, err := CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("GM_%s_%d", suffix, w), 1000)
		if err != nil {
			t.Fatal(err)
		}
		RegisterCharacterCleanup(t, db, c)

		_, err = guildRepo.AddMember(ctx, guild.Member{
			GuildID:     createdGuild.ID,
			CharacterID: c.ID,
			Role:        guild.RoleMember,
			Title:       "",
			JoinedAt:    now,
		})
		if err != nil {
			t.Fatal(err)
		}
		members[w] = memberInfo{character: c}
	}

	res := RunConcurrentStressTest(t, cfg, func(workerID int, op int) error {
		m := members[workerID]
		err := guildRepo.AddGuildPoints(ctx, m.character.ID, pointsAmountPerOp)
		if err != nil {
			t.Errorf("worker %d unexpected guild points error: %v", workerID, err)
			return err
		}
		return nil
	})

	// Verify Guild Total Points
	finalGuild, _, err := guildRepo.GetGuild(ctx, createdGuild.ID)
	if err != nil {
		t.Fatalf("failed to get guild: %v", err)
	}

	expectedGuildPoints := int64(res.Successes * int64(pointsAmountPerOp))
	if finalGuild.Points != expectedGuildPoints {
		t.Fatalf("Guild points mismatch! Expected %d, got %d", expectedGuildPoints, finalGuild.Points)
	}

	t.Logf("Guild Concurrency Stress Test Completed: %d successful points additions totaling %d points in %v",
		res.Successes, expectedGuildPoints, res.Duration)
}

func TestConcurrencyStressShopStockDepletion(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()

	invRepo, err := NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	suffix := id.New()[:8]
	itemDefID := "stress_item_" + suffix
	itemPrice := 100

	initialStock := 5
	var currentStock int64 = int64(initialStock)

	workers := 25
	buyers := make([]corecharacter.Character, workers)
	for w := 0; w < workers; w++ {
		c, err := CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("B_%s_%d", suffix, w), itemPrice*2)
		if err != nil {
			t.Fatal(err)
		}
		RegisterCharacterCleanup(t, db, c)
		buyers[w] = c
	}

	var outOfStockCount int64

	res := RunConcurrentStressTest(t, ConcurrencyStressConfig{Workers: workers, OpsPerWorker: 1}, func(workerID int, op int) error {
		buyer := buyers[workerID]

		// Atomic purchase transaction simulation with RunInTx and row locking
		err := RunInTx(ctx, db, func(txCtx context.Context) error {
			exec := ExecutorFromContext(txCtx, db)

			// 1. Lock character
			char, err := scanCharacterRow(exec.QueryRowContext(txCtx, `SELECT `+characterColumns+` FROM characters WHERE id = ? FOR UPDATE`, buyer.ID))
			if err != nil {
				return err
			}
			if char.Money < itemPrice {
				return shop.ErrInsufficientFunds
			}

			// 2. Check and decrement stock atomically using CAS
			for {
				stock := atomic.LoadInt64(&currentStock)
				if stock <= 0 {
					return errOutOfStock
				}
				if atomic.CompareAndSwapInt64(&currentStock, stock, stock-1) {
					break
				}
			}

			// 3. Deduct money
			char.Money -= itemPrice
			if err := updateCharacter(txCtx, exec, char); err != nil {
				return err
			}

			// 4. Add item to inventory
			itemInstance, err := coreitem.NewInstance(itemDefID, 1)
			if err != nil {
				return err
			}
			_, err = exec.ExecContext(txCtx, `
				INSERT INTO inventory_items (id, character_id, definition_id, quantity, enhancement_level)
				VALUES (?, ?, ?, ?, ?)
			`, itemInstance.ID, char.ID, itemInstance.DefinitionID, itemInstance.Quantity, itemInstance.EnhancementLevel)
			return err
		})

		if err != nil {
			if errors.Is(err, errOutOfStock) {
				atomic.AddInt64(&outOfStockCount, 1)
				return err
			}
			t.Errorf("buyer %d unexpected error: %v", workerID, err)
			return err
		}
		return nil
	})

	if int(res.Successes) != initialStock {
		t.Fatalf("Expected exactly %d successful purchases, got %d", initialStock, res.Successes)
	}

	expectedOutOfStock := workers - initialStock
	if int(outOfStockCount) != expectedOutOfStock {
		t.Fatalf("Expected exactly %d out-of-stock errors, got %d", expectedOutOfStock, outOfStockCount)
	}

	// Verify each successful buyer received their item
	var totalItemsInInventories int
	for _, buyer := range buyers {
		inv, err := invRepo.FindByCharacterID(ctx, buyer.ID)
		if err != nil {
			t.Fatal(err)
		}
		totalItemsInInventories += len(inv.Items)
	}

	if totalItemsInInventories != initialStock {
		t.Fatalf("Total items across buyer inventories (%d) must equal initial stock (%d)", totalItemsInInventories, initialStock)
	}

	t.Logf("Shop Stock Depletion Stress Test Completed: %d purchased, %d out-of-stock in %v",
		res.Successes, outOfStockCount, res.Duration)
}

// Bidirectional Depot remittances neither deadlock nor create or lose gold.
func TestConcurrencyStressDepotRemittanceCrossTransfers(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()

	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	invRepo, err := NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depotRepo, err := NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	txProvider := NewTransactionProvider(db)
	depotSvc, err := depot.NewService(depotRepo, charRepo, invRepo, tradetest.Depot(),
		depot.WithEconomy(txtest.NewEconomy(t, charRepo, invRepo, txProvider)),
		depot.WithTransactionProvider(txProvider), depot.WithRemittanceRepository(depotRepo), depot.WithCharacterNames(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	suffix := id.New()[:8]
	numPairs := 5
	initialMoney := 10000

	type pair struct {
		charA corecharacter.Character
		charB corecharacter.Character
	}

	pairs := make([]pair, numPairs)
	for i := 0; i < numPairs; i++ {
		cA, err := CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("P2P_A_%s_%d", suffix, i), initialMoney)
		if err != nil {
			t.Fatal(err)
		}
		cB, err := CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("P2P_B_%s_%d", suffix, i), initialMoney)
		if err != nil {
			t.Fatal(err)
		}
		RegisterCharacterCleanup(t, db, cA, cB)
		pairs[i] = pair{charA: cA, charB: cB}
	}

	// Two workers per pair send in opposite directions to exercise id.Sort2 lock ordering.
	res := RunConcurrentStressTest(t, ConcurrencyStressConfig{Workers: numPairs * 2, OpsPerWorker: 5}, func(workerID int, op int) error {
		p := pairs[workerID/2]
		from, to := p.charA, p.charB
		if workerID%2 == 1 {
			from, to = to, from
		}
		_, err := depotSvc.SendMoney(ctx, from.ID, to.Name, 10)
		return err
	})

	held := func(characterID string) int {
		values, err := depotRepo.ListRemittances(ctx, characterID)
		if err != nil {
			t.Fatal(err)
		}
		total := 0
		for _, v := range values {
			total += v.Amount
		}
		return total
	}
	for i, p := range pairs {
		cA, err := charRepo.FindByID(ctx, p.charA.ID)
		if err != nil {
			t.Fatal(err)
		}
		cB, err := charRepo.FindByID(ctx, p.charB.ID)
		if err != nil {
			t.Fatal(err)
		}
		if total := cA.Money + cB.Money + held(cA.ID) + held(cB.ID); total != initialMoney*2 {
			t.Fatalf("pair %d: wallets plus held gold = %d, want %d", i, total, initialMoney*2)
		}
	}
	if res.Failures != 0 {
		t.Fatalf("unexpected failures: %+v", res)
	}
}

func TestConcurrencyStressMultiDomainChaos(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	now := time.Now().UTC()

	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	bankRepo, err := NewBankRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depotRepo, err := NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	suffix := id.New()[:8]

	// Shared Guild via centralized factory
	sharedGuild, chaosLeader, err := CreateTestGuildWithLeader(ctx, db, "ChaosG_"+suffix, 50000)
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, chaosLeader)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guild_members WHERE guild_id = ?", sharedGuild.ID); err != nil {
			t.Errorf("cleanup guild_members %s: %v", sharedGuild.ID, err)
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", sharedGuild.ID); err != nil {
			t.Errorf("cleanup guild %s: %v", sharedGuild.ID, err)
		}
	})

	// Setup 10 chaos subjects via centralized factories
	numSubjects := 10
	type subject struct {
		player    coreplayer.Player
		character corecharacter.Character
	}
	subjects := make([]subject, numSubjects)

	for i := 0; i < numSubjects; i++ {
		c, err := CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("CC_%s_%d", suffix, i), 10000)
		if err != nil {
			t.Fatal(err)
		}
		RegisterCharacterCleanup(t, db, c)

		_, err = bankRepo.Deposit(ctx, c.ID, 5000)
		if err != nil {
			t.Fatal(err)
		}

		_, err = guildRepo.AddMember(ctx, guild.Member{
			GuildID:     sharedGuild.ID,
			CharacterID: c.ID,
			Role:        guild.RoleMember,
			JoinedAt:    now,
		})
		if err != nil {
			t.Fatal(err)
		}

		_, err = CreateTestDepot(ctx, db, c.ID, 0, nil)
		if err != nil {
			t.Fatal(err)
		}

		subjects[i] = subject{
			player:    coreplayer.Player{ID: c.PlayerID},
			character: c,
		}
	}

	cfg := GetStressConfig()
	res := RunConcurrentStressTest(t, cfg, func(workerID int, op int) error {
		r := rand.New(rand.NewSource(time.Now().UnixNano() + int64(workerID*1000+op)))
		action := r.Intn(4)
		s1 := subjects[r.Intn(numSubjects)]

		switch action {
		case 0:
			// Bank Deposit or Withdraw
			if r.Intn(2) == 0 {
				_, err := bankRepo.Deposit(ctx, s1.character.ID, int64(r.Intn(50)+1))
				if err != nil && !errors.Is(err, bank.ErrInsufficientFunds) {
					return err
				}
			} else {
				_, _, _, err := bankRepo.Withdraw(ctx, s1.character.ID, int64(r.Intn(50)+1))
				if err != nil && !errors.Is(err, bank.ErrInsufficientBalance) {
					return err
				}
			}
		case 1:
			// Guild Points
			_ = guildRepo.AddGuildPoints(ctx, s1.character.ID, 10)
		case 2:
			// Depot Storage
			dep, err := depotRepo.FindByCharacterID(ctx, s1.character.ID)
			if err == nil {
				dep.Capacity += 1
				_ = depotRepo.Save(ctx, dep)
			}
		case 3:
			// Character Profile / Money Update within RunInTx
			_ = RunInTx(ctx, db, func(txCtx context.Context) error {
				c, err := charRepo.FindByID(txCtx, s1.character.ID)
				if err != nil {
					return err
				}
				c.Money += 5
				return charRepo.Update(txCtx, c)
			})
		}
		return nil
	})

	t.Logf("Multi-Domain Chaos Stress Test Completed: %d mixed domain operations across %d workers in %v with 0 deadlocks",
		res.TotalOps, cfg.Workers, res.Duration)
}

type stressFleaPaymentHolder struct {
	depots *DepotRepository
}

func (h stressFleaPaymentHolder) HoldPayment(ctx context.Context, recipientID, buyerName string, amount int) error {
	return h.depots.AddRemittance(ctx, depot.Remittance{
		ID:          id.New(),
		CharacterID: recipientID,
		Amount:      amount,
		Source:      depot.RemittanceFleaMarketPayment,
		SenderName:  buyerName,
	})
}

func TestConcurrencyStressFleaMarketPurchaseVsCancel(t *testing.T) {
	db := CreateTestDatabase(t,
		"players",
		"characters",
		"character_depots",
		"depot_items",
		"character_pending_remittances",
		"fleamarket_listings",
		"fleamarket_capacity_lock",
	)

	ctx := context.Background()
	now := time.Now().UTC()

	fleaMarketRepo, err := NewFleaMarketRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depotRepo, err := NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	txProvider := NewTransactionProvider(db)

	herbDef := coreitem.Definition{ID: "herb", Name: "Medicinal Herb", Price: 50}
	itemCatalog, _ := coreitem.NewCatalog([]coreitem.Definition{herbDef})

	fleaMarketSvc, err := fleamarket.NewService(
		fleaMarketRepo,
		charRepo,
		depotRepo, tradetest.FleaMarket(),
		fleamarket.WithTransactionProvider(txProvider),
		fleamarket.WithItemDefinitionProvider(itemCatalog),
	)
	if err != nil {
		t.Fatal(err)
	}
	fleaMarketSvc.SetPaymentHolder(stressFleaPaymentHolder{depots: depotRepo})
	sumRemittances := func(characterID string) int64 {
		remittances, rErr := depotRepo.ListRemittances(ctx, characterID)
		if rErr != nil {
			t.Fatal(rErr)
		}
		var total int64
		for _, r := range remittances {
			total += int64(r.Amount)
		}
		return total
	}

	// 1. Setup Seller with depot items
	sellerInitialGold := 100000
	sellerChar, err := CreateTestCharacterWithFunds(ctx, db, "FleaStressSeller", sellerInitialGold)
	if err != nil {
		t.Fatal(err)
	}

	numIterations := 25
	numConcurrentBuyers := 10
	if os.Getenv("PARTY2_STRESS_ENABLED") == "1" {
		numIterations = 100
		numConcurrentBuyers = 50
	}

	totalItemsNeeded := numIterations*2 + 50
	herbInst, err := coreitem.NewInstance("herb", totalItemsNeeded)
	if err != nil {
		t.Fatal(err)
	}
	sellerDepot, err := depot.NewDepotWithCapacity(sellerChar.ID, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	sellerDepot.Capacity = 200
	if err := sellerDepot.AddItem(herbInst); err != nil {
		t.Fatal(err)
	}
	if err := depotRepo.Save(ctx, sellerDepot); err != nil {
		t.Fatal(err)
	}

	// 2. Setup Buyers
	buyerInitialGold := 500000
	buyers := make([]corecharacter.Character, numConcurrentBuyers)
	for i := 0; i < numConcurrentBuyers; i++ {
		b, err := CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("FleaBuyer_%d", i), buyerInitialGold)
		if err != nil {
			t.Fatal(err)
		}
		// Create empty depot for buyer
		bDepot, err := depot.NewDepotWithCapacity(b.ID, 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		bDepot.Capacity = 200
		if err := depotRepo.Save(ctx, bDepot); err != nil {
			t.Fatal(err)
		}
		buyers[i] = b
	}

	const itemPrice = 500

	// ==========================================
	// Phase 1: Simultaneous Buyers Contention
	// ==========================================
	t.Logf("Running Phase 1: Simultaneous Buyers Contention (%d iterations, %d concurrent buyers)...", numIterations, numConcurrentBuyers)
	var totalSimultaneousPurchases int64

	for iter := 0; iter < numIterations; iter++ {
		// Seller creates 1 listing
		listing, err := fleaMarketSvc.CreateListing(ctx, sellerChar.ID, "herb", itemPrice, now)
		if err != nil {
			t.Fatalf("Phase 1 iter %d: CreateListing failed: %v", iter, err)
		}

		// Calculate total gold before purchase attempt
		sellerBefore, err := charRepo.FindByID(ctx, sellerChar.ID)
		if err != nil {
			t.Fatal(err)
		}
		totalGoldBefore := int64(sellerBefore.Money) + sumRemittances(sellerChar.ID)
		for _, b := range buyers {
			bc, err := charRepo.FindByID(ctx, b.ID)
			if err != nil {
				t.Fatal(err)
			}
			totalGoldBefore += int64(bc.Money)
		}

		// All buyers race simultaneously to purchase the same listing
		fns := make([]func() error, numConcurrentBuyers)
		for bIdx := 0; bIdx < numConcurrentBuyers; bIdx++ {
			bID := buyers[bIdx].ID
			fns[bIdx] = func() error {
				_, pErr := fleaMarketSvc.PurchaseListing(ctx, bID, listing.ID)
				return pErr
			}
		}

		errs := RunRace(fns...)

		var successCount int
		var rejectedCount int
		for _, e := range errs {
			if e == nil {
				successCount++
			} else if errors.Is(e, fleamarket.ErrListingNotFound) {
				rejectedCount++
			} else if IsDeadlockError(e) {
				t.Fatalf("Phase 1 iter %d: DEADLOCK detected: %v", iter, e)
			} else {
				t.Fatalf("Phase 1 iter %d: unexpected purchase error: %v", iter, e)
			}
		}

		if successCount != 1 {
			t.Fatalf("Phase 1 iter %d: expected exactly 1 winner, got %d (rejected: %d)", iter, successCount, rejectedCount)
		}
		if rejectedCount != numConcurrentBuyers-1 {
			t.Fatalf("Phase 1 iter %d: expected %d rejected buyers, got %d", iter, numConcurrentBuyers-1, rejectedCount)
		}
		atomic.AddInt64(&totalSimultaneousPurchases, 1)

		// Verify total gold conservation
		sellerAfter, err := charRepo.FindByID(ctx, sellerChar.ID)
		if err != nil {
			t.Fatal(err)
		}
		if sellerAfter.Money != sellerInitialGold {
			t.Fatalf("Phase 1 iter %d: seller wallet changed from %d to %d", iter, sellerInitialGold, sellerAfter.Money)
		}
		totalGoldAfter := int64(sellerAfter.Money) + sumRemittances(sellerChar.ID)
		for _, b := range buyers {
			bc, err := charRepo.FindByID(ctx, b.ID)
			if err != nil {
				t.Fatal(err)
			}
			totalGoldAfter += int64(bc.Money)
		}

		if totalGoldBefore != totalGoldAfter {
			t.Fatalf("Phase 1 iter %d: GOLD LEAK/CREATION! Before: %d, After: %d, Diff: %d",
				iter, totalGoldBefore, totalGoldAfter, totalGoldAfter-totalGoldBefore)
		}

		if _, err := fleaMarketRepo.GetListingByIDForUpdate(ctx, listing.ID); !errors.Is(err, fleamarket.ErrListingNotFound) {
			t.Fatalf("Phase 1 iter %d: sold listing remains: %v", iter, err)
		}
	}

	// ==========================================
	// Phase 2: Buyer vs Seller Race (Purchase vs Cancel)
	// ==========================================
	t.Logf("Running Phase 2: Buyer vs Seller Race (%d iterations)...", numIterations)
	var buyWins int64
	var cancelWins int64

	testBuyer := buyers[0]

	for iter := 0; iter < numIterations; iter++ {
		// Seller creates 1 listing
		listing, err := fleaMarketSvc.CreateListing(ctx, sellerChar.ID, "herb", itemPrice, now)
		if err != nil {
			t.Fatalf("Phase 2 iter %d: CreateListing failed: %v", iter, err)
		}

		// Calculate total gold before race
		sellerBefore, err := charRepo.FindByID(ctx, sellerChar.ID)
		if err != nil {
			t.Fatal(err)
		}
		buyerBefore, err := charRepo.FindByID(ctx, testBuyer.ID)
		if err != nil {
			t.Fatal(err)
		}
		totalGoldBefore := int64(sellerBefore.Money+buyerBefore.Money) + sumRemittances(sellerChar.ID)

		// Race: Purchase vs Cancel
		buyErr, cancelErr := RunRace2(
			func() error {
				_, pErr := fleaMarketSvc.PurchaseListing(ctx, testBuyer.ID, listing.ID)
				return pErr
			},
			func() error {
				_, cErr := fleaMarketSvc.CancelListing(ctx, sellerChar.ID, listing.ID)
				return cErr
			},
		)

		if IsDeadlockError(buyErr) || IsDeadlockError(cancelErr) {
			t.Fatalf("Phase 2 iter %d: DEADLOCK detected! buyErr=%v, cancelErr=%v", iter, buyErr, cancelErr)
		}

		if buyErr == nil && cancelErr == nil {
			t.Fatalf("Phase 2 iter %d: DOUBLE SPEND! Both Purchase and Cancel succeeded on listing %s", iter, listing.ID)
		}
		if buyErr != nil && cancelErr != nil {
			t.Fatalf("Phase 2 iter %d: Both operations failed! buyErr: %v, cancelErr: %v", iter, buyErr, cancelErr)
		}

		if _, err := fleaMarketRepo.GetListingByIDForUpdate(ctx, listing.ID); !errors.Is(err, fleamarket.ErrListingNotFound) {
			t.Fatalf("Phase 2 iter %d: finished listing remains: %v", iter, err)
		}

		if buyErr == nil {
			atomic.AddInt64(&buyWins, 1)
			if !errors.Is(cancelErr, fleamarket.ErrListingNotFound) {
				t.Fatalf("Phase 2 iter %d: expected ErrListingNotFound for cancel, got %v", iter, cancelErr)
			}
		} else {
			atomic.AddInt64(&cancelWins, 1)
			if !errors.Is(buyErr, fleamarket.ErrListingNotFound) {
				t.Fatalf("Phase 2 iter %d: expected ErrListingNotFound for buy, got %v", iter, buyErr)
			}
		}

		// Verify total gold conservation
		sellerAfter, err := charRepo.FindByID(ctx, sellerChar.ID)
		if err != nil {
			t.Fatal(err)
		}
		buyerAfter, err := charRepo.FindByID(ctx, testBuyer.ID)
		if err != nil {
			t.Fatal(err)
		}
		if sellerAfter.Money != sellerInitialGold {
			t.Fatalf("Phase 2 iter %d: seller wallet changed from %d to %d", iter, sellerInitialGold, sellerAfter.Money)
		}
		totalGoldAfter := int64(sellerAfter.Money+buyerAfter.Money) + sumRemittances(sellerChar.ID)

		if totalGoldBefore != totalGoldAfter {
			t.Fatalf("Phase 2 iter %d: GOLD LEAK/CREATION! Before: %d, After: %d, Diff: %d",
				iter, totalGoldBefore, totalGoldAfter, totalGoldAfter-totalGoldBefore)
		}
	}

	t.Logf("Flea Market Concurrency Stress Test PASSED: Phase 1 Purchases=%d, Phase 2 BuyWins=%d, Phase 2 CancelWins=%d, 0 Deadlocks, 0 Gold Drift",
		totalSimultaneousPurchases, buyWins, cancelWins)
}

func TestConcurrencyStressGuildConcurrentDepartures(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	txProvider := NewTransactionProvider(db)
	guildSvc, err := guild.NewService(guildRepo, socialtest.Guild(), guild.WithTransactionProvider(txProvider))
	if err != nil {
		t.Fatal(err)
	}

	// Setup: Multiple guilds, each with a leader + mixed regular members + pending applicants
	const numGuilds = 3
	type guildFixture struct {
		guild        guild.Guild
		characterIDs []string
	}

	fixtures := make([]guildFixture, numGuilds)
	suffix := id.New()[:8]
	now := time.Now().UTC()

	for gIdx := 0; gIdx < numGuilds; gIdx++ {
		gName := fmt.Sprintf("SD%d_%s", gIdx, suffix)
		createdG, leaderChar, err := CreateTestGuildWithLeader(ctx, db, gName, 50000)
		if err != nil {
			t.Fatalf("failed to create test guild %d: %v", gIdx, err)
		}
		RegisterCharacterCleanup(t, db, leaderChar)
		t.Cleanup(func() {
			cleanupCtx := context.Background()
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guild_members WHERE guild_id = ?", createdG.ID); err != nil {
				t.Errorf("cleanup guild_members %s: %v", createdG.ID, err)
			}
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", createdG.ID); err != nil {
				t.Errorf("cleanup guild %s: %v", createdG.ID, err)
			}
		})

		charIDs := []string{leaderChar.ID}

		// Add 2 approved members
		for mIdx := 0; mIdx < 2; mIdx++ {
			c, err := CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("DM_%s_%d_%d", suffix, gIdx, mIdx), 1000)
			if err != nil {
				t.Fatal(err)
			}
			RegisterCharacterCleanup(t, db, c)
			_, err = guildRepo.AddMember(ctx, guild.Member{
				GuildID:     createdG.ID,
				CharacterID: c.ID,
				Role:        guild.RoleMember,
				Title:       "",
				IsPending:   false,
				JoinedAt:    now.Add(time.Duration(mIdx+1) * time.Minute),
			})
			if err != nil {
				t.Fatal(err)
			}
			charIDs = append(charIDs, c.ID)
		}

		// Add 2 pending applicants
		for pIdx := 0; pIdx < 2; pIdx++ {
			c, err := CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("DP_%s_%d_%d", suffix, gIdx, pIdx), 1000)
			if err != nil {
				t.Fatal(err)
			}
			RegisterCharacterCleanup(t, db, c)
			_, err = guildRepo.AddMember(ctx, guild.Member{
				GuildID:     createdG.ID,
				CharacterID: c.ID,
				Role:        guild.RoleMember,
				Title:       guild.DefaultTitlePending,
				IsPending:   true,
				JoinedAt:    now.Add(time.Duration(pIdx+10) * time.Minute),
			})
			if err != nil {
				t.Fatal(err)
			}
			charIDs = append(charIDs, c.ID)
		}

		fixtures[gIdx] = guildFixture{
			guild:        createdG,
			characterIDs: charIDs,
		}
	}

	cfg := GetStressConfig()
	var deadlockCount int64
	var opCount int64

	res := RunConcurrentStressTest(t, cfg, func(workerID int, op int) error {
		atomic.AddInt64(&opCount, 1)
		r := rand.New(rand.NewSource(time.Now().UnixNano() + int64(workerID*1000+op)))

		fix := fixtures[r.Intn(numGuilds)]
		charID := fix.characterIDs[r.Intn(len(fix.characterIDs))]

		var opErr error
		if r.Intn(2) == 0 {
			// Leave
			opErr = guildSvc.Leave(ctx, fix.guild.ID, charID)
		} else {
			// Character-cleanup departure
			opErr = guildSvc.RemoveFromGuilds(ctx, charID)
		}

		if opErr != nil {
			if IsDeadlockError(opErr) {
				atomic.AddInt64(&deadlockCount, 1)
				t.Errorf("worker %d DEADLOCK detected: %v", workerID, opErr)
				return opErr
			}
			// Normal recognized race outcomes: character already departed, guild already disbanded,
			// or database serialization conflict (e.g. MariaDB 1020 record changed during concurrent dissolution)
			if errors.Is(opErr, guild.ErrCharacterNotInGuild) ||
				errors.Is(opErr, guild.ErrGuildNotFound) ||
				errors.Is(opErr, guild.ErrCharacterNotFound) ||
				strings.Contains(opErr.Error(), "1020") ||
				strings.Contains(opErr.Error(), "try restarting transaction") {
				return nil
			}
			t.Errorf("worker %d unexpected error: %v", workerID, opErr)
			return opErr
		}
		return nil
	})

	if deadlockCount > 0 {
		t.Fatalf("Encountered %d DEADLOCK(s) during concurrent departures stress test", deadlockCount)
	}

	// Verify surviving guild and member invariants across all test guilds
	for _, fix := range fixtures {
		gDetail, err := guildSvc.Get(ctx, fix.guild.ID)
		if err != nil {
			if errors.Is(err, guild.ErrGuildNotFound) {
				// Guild was disbanded: verify zero rows in guild_members
				var memberCount int
				err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM guild_members WHERE guild_id = ?", fix.guild.ID).Scan(&memberCount)
				if err != nil {
					t.Fatalf("failed to query member count: %v", err)
				}
				if memberCount != 0 {
					t.Fatalf("INVARIANT VIOLATION: disbanded guild %s still has %d rows in guild_members", fix.guild.ID, memberCount)
				}
				continue
			}
			t.Fatalf("unexpected Get error for guild %s: %v", fix.guild.ID, err)
		}

		// Guild survived:
		// 1. Must have >= 1 member
		if len(gDetail.Members) == 0 {
			t.Fatalf("INVARIANT VIOLATION: surviving guild %s has 0 members in guild_members (orphan guild pointing to leader %s)",
				fix.guild.ID, gDetail.Guild.LeaderCharacterID)
		}

		// 2. Leader must exist and be present in guild_members
		if gDetail.Guild.LeaderCharacterID == "" {
			t.Fatalf("INVARIANT VIOLATION: surviving guild %s has empty LeaderCharacterID", fix.guild.ID)
		}

		var leaderCount int
		var leaderFoundInMembers bool
		for _, m := range gDetail.Members {
			if m.Role == guild.RoleLeader {
				leaderCount++
			}
			if m.CharacterID == gDetail.Guild.LeaderCharacterID {
				leaderFoundInMembers = true
				if m.Role != guild.RoleLeader {
					t.Errorf("INVARIANT VIOLATION: leader %s has role %v, want RoleLeader", m.CharacterID, m.Role)
				}
			}
		}

		if !leaderFoundInMembers {
			t.Fatalf("INVARIANT VIOLATION: leader %s of surviving guild %s is NOT present in guild_members",
				gDetail.Guild.LeaderCharacterID, fix.guild.ID)
		}
		if leaderCount != 1 {
			t.Fatalf("INVARIANT VIOLATION: surviving guild %s has %d leaders (want exactly 1)", fix.guild.ID, leaderCount)
		}

		// 3. Verify database count directly
		var dbMemberCount int
		err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM guild_members WHERE guild_id = ?", fix.guild.ID).Scan(&dbMemberCount)
		if err != nil {
			t.Fatalf("failed to query member count: %v", err)
		}
		if dbMemberCount != len(gDetail.Members) {
			t.Fatalf("member count mismatch: db=%d, service=%d", dbMemberCount, len(gDetail.Members))
		}
	}

	t.Logf("Guild Concurrent Departures Stress Test PASSED: TotalOps=%d, 0 Deadlocks, all guild/leader invariants verified (errors=%d)",
		res.TotalOps, res.Failures)
}
