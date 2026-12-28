package database_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/fleamarket"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
)

// countRendezvous holds each creator after its count so that, without the capacity
// lock, both act on the same 119. With the lock the second creator cannot reach the
// count until the first commits, so the wait ends by timeout.
type countRendezvous struct {
	*database.FleaMarketRepository
	mu      sync.Mutex
	arrived int
	both    chan struct{}
}

func (r *countRendezvous) CountActiveListings(ctx context.Context) (int, error) {
	n, err := r.FleaMarketRepository.CountActiveListings(ctx)
	r.mu.Lock()
	r.arrived++
	if r.arrived == 2 {
		close(r.both)
	}
	r.mu.Unlock()
	select {
	case <-r.both:
	case <-time.After(300 * time.Millisecond):
	case <-ctx.Done():
	}
	return n, err
}

func capacityCount(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM fleamarket_listings").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Requires a dedicated DB: the ceiling counts every active listing in the database.
func TestFleaMarketCapacitySerializesSellers(t *testing.T) {
	db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "depot_items", "fleamarket_listings", "fleamarket_capacity_lock")
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, "DELETE FROM fleamarket_capacity_lock"); err != nil {
		t.Fatal(err)
	}
	chars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depots, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := database.NewFleaMarketRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	rendezvous := &countRendezvous{FleaMarketRepository: repo, both: make(chan struct{})}
	svc, err := fleamarket.NewService(rendezvous, chars, depots, tradetest.FleaMarket(), fleamarket.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}
	filler, err := database.CreateTestCharacter(ctx, db, "CapFiller")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	for i := range fleamarket.ServerMaxListings - 1 {
		if err := repo.CreateListing(ctx, fleamarket.Listing{ID: id.New(), SellerCharacterID: filler.ID, SellerName: filler.Name, ItemID: "item-001", ItemName: fmt.Sprint(i), ItemCategory: "misc", Price: 1, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	sellers := make([]string, 2)
	for i := range sellers {
		seller, err := database.CreateTestCharacter(ctx, db, "CapSeller")
		if err != nil {
			t.Fatal(err)
		}
		inst, err := coreitem.NewInstance("item-001", 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.CreateTestDepot(ctx, db, seller.ID, 1, []coreitem.Instance{inst}); err != nil {
			t.Fatal(err)
		}
		sellers[i] = seller.ID
	}
	errs := testutil.RunRace(
		func() error { _, err := svc.CreateListing(ctx, sellers[0], "item-001", 10, now); return err },
		func() error { _, err := svc.CreateListing(ctx, sellers[1], "item-001", 10, now); return err },
	)
	won := 0
	for i, err := range errs {
		dep, findErr := depots.FindByCharacterID(ctx, sellers[i])
		if findErr != nil {
			t.Fatal(findErr)
		}
		switch {
		case err == nil:
			won++
			if len(dep.Items) != 0 {
				t.Fatalf("winner kept the listed item: %+v", dep.Items)
			}
		case errors.Is(err, fleamarket.ErrServerMaxListingsReached):
			if len(dep.Items) != 1 {
				t.Fatalf("rejected seller lost the item: %+v", dep.Items)
			}
		default:
			t.Fatalf("unexpected race outcome: %v", err)
		}
	}
	if won != 1 || capacityCount(t, db) != fleamarket.ServerMaxListings {
		t.Fatalf("ceiling broken: won=%d active=%d", won, capacityCount(t, db))
	}
	// A rejected seller lists once a slot frees; purchase and cancel release capacity.
	if _, err := db.ExecContext(ctx, "DELETE FROM fleamarket_listings WHERE seller_character_id = ? LIMIT 1", filler.ID); err != nil {
		t.Fatal(err)
	}
	for i, err := range errs {
		if err != nil {
			if _, err := svc.CreateListing(ctx, sellers[i], "item-001", 10, now); err != nil {
				t.Fatalf("freed slot not reusable: %v", err)
			}
		}
	}
}

func TestFleaMarketListingOrderAndEnhancementPersist(t *testing.T) {
	db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "depot_items", "fleamarket_listings")
	ctx := context.Background()
	repo, err := database.NewFleaMarketRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	seller, err := database.CreateTestCharacter(ctx, db, "OrderSeller")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	want := []struct {
		item      string
		price     int
		number    int
		createdAt time.Time
	}{
		{"weapon-02", 500, 10, now.Add(-1 * time.Minute)},
		{"weapon-10", 1, 9, now.Add(-2 * time.Minute)},
		{"armor-01", 9, 8, now.Add(-3 * time.Minute)},
		// Newer listing reusing a lower listing_no must sort before an older listing at the same item and price.
		{"item-002", 5, 1, now.Add(5 * time.Minute)},
		{"item-002", 5, 5, now.Add(-5 * time.Minute)},
		{"item-002", 7, 7, now.Add(-4 * time.Minute)},
		{"item-010", 1, 6, now.Add(-6 * time.Minute)},
	}
	// Insert in reverse wanted order so insertion order alone cannot produce it.
	for i := len(want) - 1; i >= 0; i-- {
		if err := repo.CreateListing(ctx, fleamarket.Listing{ID: id.New(), Number: want[i].number, SellerCharacterID: seller.ID, SellerName: seller.Name, ItemID: want[i].item, ItemName: want[i].item, ItemCategory: "misc", EnhancementLevel: i, Price: want[i].price, CreatedAt: want[i].createdAt}); err != nil {
			t.Fatal(err)
		}
	}
	got, total, err := repo.ListActiveListings(ctx, 100, 0)
	if err != nil || total != len(want) {
		t.Fatalf("list: %d %v", total, err)
	}
	for i, row := range got {
		if row.ItemID != want[i].item || row.Price != want[i].price || row.Number != want[i].number || row.EnhancementLevel != i {
			t.Fatalf("row %d: got %+v, want item=%s price=%d number=%d enh=%d", i, row, want[i].item, want[i].price, want[i].number, i)
		}
	}
	// Rows written before the column existed read back as unenhanced through its default.
	if _, err := db.ExecContext(ctx, "INSERT INTO fleamarket_listings (id, seller_character_id, seller_name, item_id, item_name, price) VALUES (?, ?, ?, 'item-999', 'x', 1)", id.New(), seller.ID, seller.Name); err != nil {
		t.Fatal(err)
	}
	owned, err := repo.GetActiveListingsBySeller(ctx, seller.ID)
	if err != nil || len(owned) != len(want)+1 {
		t.Fatalf("owned: %d %v", len(owned), err)
	}
	for _, row := range owned {
		if row.ItemID == "item-999" && row.EnhancementLevel != 0 {
			t.Fatalf("default enhancement: %+v", row)
		}
	}
}

// Requires a dedicated DB: numbers are allocated across every active listing.
// Concurrent listing and cancelling must never give two active listings the
// same number (free.cgi number_select under the capacity lock), and every item
// stays either listed or in its seller's Depot.
func TestFleaMarketListingNumbersStayDistinctUnderConcurrency(t *testing.T) {
	db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "depot_items", "fleamarket_listings", "fleamarket_capacity_lock")
	ctx := context.Background()
	chars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depots, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := database.NewFleaMarketRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := fleamarket.NewService(repo, chars, depots, tradetest.FleaMarket(), fleamarket.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}
	cfg := testutil.GetStressConfig()
	// list, cancel, list: every seller ends with one active listing, so the
	// final numbers include the ones allocated concurrently in the last round.
	cfg.OpsPerWorker = 3
	const stock = 2
	sellers := make([]string, cfg.Workers)
	for i := range sellers {
		seller, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("NumSeller%d", i))
		if err != nil {
			t.Fatal(err)
		}
		inst, err := coreitem.NewInstance("item-001", stock)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.CreateTestDepot(ctx, db, seller.ID, 1, []coreitem.Instance{inst}); err != nil {
			t.Fatal(err)
		}
		sellers[i] = seller.ID
	}
	now := time.Now().UTC().Truncate(time.Second)
	listed := make([]string, cfg.Workers)
	res := testutil.RunConcurrentStressTest(t, cfg, func(worker, op int) error {
		if op%2 == 0 {
			l, err := svc.CreateListing(ctx, sellers[worker], "item-001", 10, now)
			listed[worker] = l.ID
			return err
		}
		_, err := svc.CancelListing(ctx, sellers[worker], listed[worker])
		return err
	})
	if res.Failures != 0 || res.Deadlocks != 0 {
		t.Fatalf("stress outcome: %+v", res)
	}
	numbers, err := repo.ActiveListingNumbers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(numbers) != cfg.Workers {
		t.Fatalf("active listings = %d, want %d", len(numbers), cfg.Workers)
	}
	for i, n := range numbers {
		if n < 1 || (i > 0 && numbers[i-1] == n) {
			t.Fatalf("duplicate or invalid active numbers: %v", numbers)
		}
	}
	for _, seller := range sellers {
		dep, err := depots.FindByCharacterID(ctx, seller)
		if err != nil {
			t.Fatal(err)
		}
		active, err := repo.CountActiveListingsBySeller(ctx, seller)
		if err != nil {
			t.Fatal(err)
		}
		if dep.Quantity("item-001")+active != stock {
			t.Fatalf("seller %s lost items: depot=%d listed=%d", seller, dep.Quantity("item-001"), active)
		}
	}
}

// Requires a dedicated DB: tests the market-wide ServerMaxListings ceiling with soft-banned rows present.
func TestFleaMarketSoftBannedListingsDoNotConsumeServerCap(t *testing.T) {
	db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "depot_items", "fleamarket_listings", "fleamarket_capacity_lock")
	ctx := context.Background()

	chars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depots, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := database.NewFleaMarketRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := fleamarket.NewService(repo, chars, depots, tradetest.FleaMarket(), fleamarket.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}

	activeFiller, err := database.CreateTestCharacter(ctx, db, "ActFill")
	if err != nil {
		t.Fatal(err)
	}
	bannedFiller, err := database.CreateTestCharacter(ctx, db, "BanFill")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	for i := 1; i <= fleamarket.ServerMaxListings-1; i++ {
		if err := repo.CreateListing(ctx, fleamarket.Listing{
			ID:                id.New(),
			Number:            i,
			SellerCharacterID: activeFiller.ID,
			SellerName:        activeFiller.Name,
			ItemID:            "item-001",
			ItemName:          fmt.Sprint(i),
			ItemCategory:      "misc",
			Price:             1,
			CreatedAt:         now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for i := fleamarket.ServerMaxListings; i <= fleamarket.ServerMaxListings+1; i++ {
		if err := repo.CreateListing(ctx, fleamarket.Listing{
			ID:                id.New(),
			Number:            i,
			SellerCharacterID: bannedFiller.ID,
			SellerName:        bannedFiller.Name,
			ItemID:            "item-001",
			ItemName:          fmt.Sprintf("ban-%d", i),
			ItemCategory:      "misc",
			Price:             1,
			CreatedAt:         now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, "UPDATE players SET banned_at = ? WHERE id = ?", now, bannedFiller.PlayerID); err != nil {
		t.Fatalf("soft-ban filler: %v", err)
	}

	// Seller 1 should succeed because active listings == 119 (< 120), and receive listing_no 122 (avoiding soft-banned 120, 121).
	seller1, err := database.CreateTestCharacter(ctx, db, "Seller1")
	if err != nil {
		t.Fatal(err)
	}
	inst1, err := coreitem.NewInstance("item-001", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTestDepot(ctx, db, seller1.ID, 1, []coreitem.Instance{inst1}); err != nil {
		t.Fatal(err)
	}

	created, err := svc.CreateListing(ctx, seller1.ID, "item-001", 10, now)
	if err != nil {
		t.Fatalf("CreateListing with 119 active + 2 soft-banned failed: %v", err)
	}
	if created.Number != fleamarket.ServerMaxListings+2 {
		t.Fatalf("created.Number = %d, want %d (must not collide with soft-banned listing_no)", created.Number, fleamarket.ServerMaxListings+2)
	}

	// Now active == 120; Seller 2 must be rejected with ErrServerMaxListingsReached, matching ListActiveListings total.
	_, total, err := repo.ListActiveListings(ctx, 1, 0)
	if err != nil || total != fleamarket.ServerMaxListings {
		t.Fatalf("ListActiveListings total = (%d, %v), want (%d, nil)", total, err, fleamarket.ServerMaxListings)
	}
	seller2, err := database.CreateTestCharacter(ctx, db, "Seller2")
	if err != nil {
		t.Fatal(err)
	}
	inst2, err := coreitem.NewInstance("item-001", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTestDepot(ctx, db, seller2.ID, 1, []coreitem.Instance{inst2}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateListing(ctx, seller2.ID, "item-001", 10, now); !errors.Is(err, fleamarket.ErrServerMaxListingsReached) {
		t.Fatalf("CreateListing at 120 active = %v, want %v", err, fleamarket.ErrServerMaxListingsReached)
	}
}
