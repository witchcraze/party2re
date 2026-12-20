package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/testutil"
)

type testStoreGuildPoints struct {
	mu     sync.Mutex
	err    error
	points map[string]int
}

func (g *testStoreGuildPoints) AddGuildPoints(_ context.Context, characterID string, points int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.err != nil {
		return g.err
	}
	if g.points == nil {
		g.points = make(map[string]int)
	}
	g.points[characterID] += points
	return nil
}

type testStoreDelivery struct {
	depots  *database.DepotRepository
	mu      sync.Mutex
	notices []string
}

func (d *testStoreDelivery) HoldPayment(ctx context.Context, recipientID, buyerName string, amount int) error {
	return d.depots.AddRemittance(ctx, depot.Remittance{
		ID:          id.New(),
		CharacterID: recipientID,
		Amount:      amount,
		Source:      depot.RemittanceStorePayment,
		SenderName:  buyerName,
	})
}

func (d *testStoreDelivery) NotifyItem(_ context.Context, recipientID, senderName, itemID string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.notices = append(d.notices, fmt.Sprintf("%s:%s:%s", recipientID, senderName, itemID))
	return nil
}

type storeDBFixture struct {
	db          *sql.DB
	repo        *database.StoreRepository
	chars       *database.CharacterRepository
	depots      *database.DepotRepository
	invs        *database.InventoryRepository
	catalog     *item.Catalog
	guildPoints *testStoreGuildPoints
	delivery    *testStoreDelivery
	collection  *mockCollectionRecorder
}

func isolatedStoreDB(t *testing.T) *sql.DB {
	t.Helper()
	return database.CreateTestDatabase(t, []string{
		"players",
		"characters",
		"inventory_items",
		"character_depots",
		"depot_items",
		"character_stores",
		"store_town_capacity_lock",
		"store_name_lock",
		"store_sales",
		"schema_migrations",
		"store_interiors",
		"character_pending_remittances",
	}...)
}

func newStoreDBFixture(t *testing.T) *storeDBFixture {
	t.Helper()
	db := isolatedStoreDB(t)
	repo, err := database.NewStoreRepository(db)
	if err != nil {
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
	invs, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return &storeDBFixture{
		db:          db,
		repo:        repo,
		chars:       chars,
		depots:      depots,
		invs:        invs,
		catalog:     catalog,
		guildPoints: &testStoreGuildPoints{},
		delivery:    &testStoreDelivery{depots: depots},
		collection:  &mockCollectionRecorder{},
	}
}

func (f *storeDBFixture) service() *store.Service {
	return store.NewService(
		f.repo,
		f.chars,
		f.depots,
		f.catalog,
		database.NewTransactionProvider(f.db),
		store.WithInventoryRepository(f.invs),
		store.WithCollectionRecorder(f.collection),
		store.WithGuildPoints(f.guildPoints),
		store.WithDeliveryService(f.delivery),
	)
}

func TestStoreBuildBuyAndTrade_Integration(t *testing.T) {
	f := newStoreDBFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	ownerInitialGold := store.StorePrice + 10000
	owner, err := database.CreateTestCharacterWithFunds(ctx, f.db, "StoreOwn", ownerInitialGold)
	if err != nil {
		t.Fatal(err)
	}
	buyer, err := database.CreateTestCharacterWithFunds(ctx, f.db, "StoreBuy", 10000)
	if err != nil {
		t.Fatal(err)
	}

	goldWeapon, err := item.NewInstance("weapon-01", 1)
	if err != nil {
		t.Fatal(err)
	}
	goldWeapon.EnhancementLevel = 3
	barterWeapon, err := item.NewInstance("weapon-01", 1)
	if err != nil {
		t.Fatal(err)
	}
	barterWeapon.EnhancementLevel = 5
	if _, err := database.CreateTestDepot(ctx, f.db, owner.ID, 0, []item.Instance{goldWeapon, barterWeapon}); err != nil {
		t.Fatal(err)
	}
	heldArmor, err := item.NewInstance("armor-01", 1)
	if err != nil {
		t.Fatal(err)
	}
	heldShield, err := item.NewInstance("item-071", 1)
	if err != nil {
		t.Fatal(err)
	}
	ownerInv, err := inventory.New(owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := ownerInv.Add(heldArmor); err != nil {
		t.Fatal(err)
	}
	if err := ownerInv.Add(heldShield); err != nil {
		t.Fatal(err)
	}
	if err := f.invs.Save(ctx, ownerInv); err != nil {
		t.Fatal(err)
	}

	herb, err := item.NewInstance("item-001", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTestDepot(ctx, f.db, buyer.ID, 0, []item.Instance{herb}); err != nil {
		t.Fatal(err)
	}

	svc := f.service()
	res, err := svc.BuildStore(ctx, owner.ID, "town1", "001")
	if err != nil {
		t.Fatalf("BuildStore failed: %v", err)
	}
	if res.CharacterID != owner.ID || res.TownID != "town1" || res.HouseStyle != "001" {
		t.Fatalf("unexpected store result: %+v", res)
	}

	persistedOwner, err := f.chars.FindByID(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persistedOwner.Money != ownerInitialGold-store.StorePrice {
		t.Fatalf("owner money after build = %d, want %d", persistedOwner.Money, ownerInitialGold-store.StorePrice)
	}

	goldSale, err := svc.ListGoldItem(ctx, owner.ID, goldWeapon.ID, 400)
	if err != nil {
		t.Fatalf("ListGoldItem failed: %v", err)
	}
	barterSale, err := svc.ListBarterItem(ctx, owner.ID, barterWeapon.ID, "薬草")
	if err != nil {
		t.Fatalf("ListBarterItem failed: %v", err)
	}
	if len(f.collection.calls) != 4 {
		t.Fatalf("expected 4 listing collection calls (2 listings × 2 held items), got %+v", f.collection.calls)
	}
	var seenArmor, seenShield bool
	for _, call := range f.collection.calls {
		switch {
		case call.CharacterID == owner.ID && call.ItemID == "armor-01" && call.Category == "armor":
			seenArmor = true
		case call.CharacterID == owner.ID && call.ItemID == "item-071" && call.Category == "item":
			seenShield = true
		default:
			t.Fatalf("unexpected listing collection call: %+v (listed weapon-01 must not be registered; shield must be item)", call)
		}
	}
	if !seenArmor || !seenShield {
		t.Fatalf("expected both armor and shield recorded, got %+v", f.collection.calls)
	}
	f.collection.calls = nil

	if _, err := svc.BuyItem(ctx, buyer.ID, goldSale.StoreID, goldSale.ID); err != nil {
		t.Fatalf("BuyItem failed: %v", err)
	}
	if _, err := svc.BuyItem(ctx, buyer.ID, goldSale.StoreID, goldSale.ID); !errors.Is(err, store.ErrListingNotFound) {
		t.Fatalf("repeat BuyItem expected ErrListingNotFound, got %v", err)
	}

	persistedBuyer, err := f.chars.FindByID(ctx, buyer.ID)
	if err != nil {
		t.Fatal(err)
	}
	persistedOwner, err = f.chars.FindByID(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persistedBuyer.Money != 9600 || persistedOwner.Money != ownerInitialGold-store.StorePrice {
		t.Fatalf("balances after buy: buyer=%d owner=%d", persistedBuyer.Money, persistedOwner.Money)
	}

	remittances, err := f.depots.ListRemittances(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(remittances) != 1 || remittances[0].Amount != 400 || remittances[0].Source != depot.RemittanceStorePayment {
		t.Fatalf("remittances = %+v", remittances)
	}

	before, err := svc.GetStore(ctx, barterSale.StoreID)
	if err != nil || len(before.BarterSales) != 1 || before.BarterSales[0].WishItemDefinitionID != herb.DefinitionID {
		t.Fatalf("saved barter: %+v, %v", before, err)
	}
	migrateBarterSale(t, f.db)
	defs := f.catalog.Definitions()
	for i := range defs {
		switch defs[i].ID {
		case herb.DefinitionID:
			defs[i].Name = "renamed herb"
		case barterWeapon.DefinitionID:
			defs[i].Name = "renamed weapon"
		}
	}
	f.catalog, err = item.NewCatalog(defs)
	if err != nil {
		t.Fatal(err)
	}
	svc = f.service()
	after, err := svc.GetStore(ctx, barterSale.StoreID)
	if err != nil || len(after.BarterSales) != 1 || after.BarterSales[0].WishItemName != "renamed herb" || after.BarterSales[0].ItemName != "renamed weapon" {
		t.Fatalf("migrated barter: %+v, %v", after, err)
	}
	trades := make([]func() error, testutil.GetStressConfig().Workers)
	for i := range trades {
		trades[i] = func() error { return errOnly(svc.TradeItem(ctx, buyer.ID, barterSale.StoreID, barterSale.ID)) }
	}
	wins := 0
	for _, err := range testutil.RunRace(trades...) {
		if err == nil {
			wins++
		} else if !errors.Is(err, store.ErrListingNotFound) {
			t.Fatalf("concurrent trade: %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("successful trades = %d", wins)
	}

	buyerDepot, err := f.depots.FindByCharacterID(ctx, buyer.ID)
	if err != nil {
		t.Fatal(err)
	}
	ownerDepot, err := f.depots.FindByCharacterID(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}

	if len(buyerDepot.Items) != 2 {
		t.Fatalf("expected 2 traded/bought weapons in buyer depot, got %+v", buyerDepot.Items)
	}
	seenEnhancements := map[int]bool{}
	for _, it := range buyerDepot.Items {
		if it.DefinitionID != "weapon-01" {
			t.Fatalf("unexpected item in buyer depot: %+v", it)
		}
		seenEnhancements[it.EnhancementLevel] = true
	}
	if !seenEnhancements[3] || !seenEnhancements[5] {
		t.Fatalf("expected enhancement levels 3 and 5 preserved, got %+v", buyerDepot.Items)
	}
	if len(ownerDepot.Items) != 1 || ownerDepot.Items[0].DefinitionID != "item-001" {
		t.Fatalf("expected herb in owner depot, got %+v", ownerDepot.Items)
	}
	if len(f.delivery.notices) == 0 {
		t.Fatal("expected trade item notification recorded")
	}
	if len(f.collection.calls) != 0 {
		t.Fatalf("expected no collection calls on buyer purchase/barter, got %+v", f.collection.calls)
	}
}

func migrateBarterSale(t *testing.T, db *sql.DB) {
	t.Helper()
	// Recreate the pre-183 columns in this fixture's dedicated database.
	if _, err := db.Exec(`ALTER TABLE store_sales DROP COLUMN wish_item_definition_id,
		ADD item_name VARCHAR(64) NOT NULL DEFAULT 'old weapon',
		ADD wish_item_name VARCHAR(64) NOT NULL DEFAULT 'unknown'`); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../migrations/183_store_sale_definitions.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.NewReplacer("DELIMITER //", "", "DELIMITER ;", "").Replace(string(data))
	apply := func() error {
		for stmt := range strings.SplitSeq(sql, "//") {
			if _, err := db.Exec(stmt); err != nil {
				return err
			}
		}
		return nil
	}
	if _, err := db.Exec(`INSERT INTO store_sales (id, store_id, character_id, slot_number, item_definition_id,
		quantity, sale_type, created_at)
		VALUES ('by-name', 'other', 'seller', 1, 'weapon-01', 1, 'barter', NOW())`); err != nil {
		t.Fatal(err)
	}
	if err := apply(); err == nil || !strings.Contains(err.Error(), "Unknown store barter wish") {
		t.Fatalf("unknown wish: %v", err)
	}
	if _, err := db.Exec("UPDATE store_sales SET wish_item_name = '薬草' WHERE id = 'by-name'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE store_sales SET wish_item_definition_id = 'invalid' WHERE wish_item_name = 'unknown'`); err != nil {
		t.Fatal(err)
	}
	if err := apply(); err == nil || !strings.Contains(err.Error(), "Unknown store barter wish") {
		t.Fatalf("invalid manual ID: %v", err)
	}
	if _, err := db.Exec(`UPDATE store_sales SET wish_item_definition_id = 'item-001' WHERE wish_item_name = 'unknown'`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := apply(); err != nil {
			t.Fatal(err)
		}
	}
	var wish string
	if err := db.QueryRow("SELECT wish_item_definition_id FROM store_sales WHERE id = 'by-name'").Scan(&wish); err != nil || wish != "item-001" {
		t.Fatalf("name-based recovery: %q, %v", wish, err)
	}
}

func TestStoreFailedListingRollsBackDepot_Integration(t *testing.T) {
	f := newStoreDBFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	owner, err := database.CreateTestCharacterWithFunds(ctx, f.db, "StoreListRbk", store.StorePrice+5000)
	if err != nil {
		t.Fatal(err)
	}
	wpn, err := item.NewInstance("weapon-01", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTestDepot(ctx, f.db, owner.ID, 0, []item.Instance{wpn}); err != nil {
		t.Fatal(err)
	}
	heldArmor, err := item.NewInstance("armor-01", 1)
	if err != nil {
		t.Fatal(err)
	}
	heldShield, err := item.NewInstance("item-071", 1)
	if err != nil {
		t.Fatal(err)
	}
	ownerInv, err := inventory.New(owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := ownerInv.Add(heldArmor); err != nil {
		t.Fatal(err)
	}
	if err := ownerInv.Add(heldShield); err != nil {
		t.Fatal(err)
	}
	if err := f.invs.Save(ctx, ownerInv); err != nil {
		t.Fatal(err)
	}

	svc := f.service()
	st, err := svc.BuildStore(ctx, owner.ID, "town1", "001")
	if err != nil {
		t.Fatalf("BuildStore failed: %v", err)
	}
	storeRow, err := f.repo.GetStoreByCharacterID(ctx, st.CharacterID)
	if err != nil {
		t.Fatal(err)
	}

	f.collection.err = errors.New("simulated collection failure")
	if _, err := svc.ListGoldItem(ctx, owner.ID, wpn.ID, 400); err == nil {
		t.Fatal("expected ListGoldItem to fail when collection fails")
	}
	if _, err := svc.ListBarterItem(ctx, owner.ID, wpn.ID, "薬草"); err == nil {
		t.Fatal("expected ListBarterItem to fail when collection fails")
	}

	ownerDepot, err := f.depots.FindByCharacterID(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ownerDepot.Items) != 1 || ownerDepot.Items[0].ID != wpn.ID {
		t.Fatalf("depot item lost on rollback: %+v", ownerDepot.Items)
	}
	sales, err := f.repo.GetSalesByStoreID(ctx, storeRow.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(sales) != 0 {
		t.Fatalf("sales persisted after rollback: %+v", sales)
	}
}

func TestStoreFailedBuildRollsBack_Integration(t *testing.T) {
	f := newStoreDBFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	owner, err := database.CreateTestCharacterWithFunds(ctx, f.db, "StoreRbk", store.StorePrice+5000)
	if err != nil {
		t.Fatal(err)
	}
	f.guildPoints.err = errors.New("simulated guild point write failure")

	svc := f.service()
	if _, err := svc.BuildStore(ctx, owner.ID, "town1", "001"); err == nil {
		t.Fatal("expected BuildStore to fail when AddGuildPoints fails")
	}

	persistedOwner, err := f.chars.FindByID(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persistedOwner.Money != store.StorePrice+5000 {
		t.Fatalf("expected gold rolled back, got %d", persistedOwner.Money)
	}
	if _, err := f.repo.GetStoreByCharacterID(ctx, owner.ID); !errors.Is(err, store.ErrStoreNotFound) {
		t.Fatalf("expected ErrStoreNotFound after rollback, got %v", err)
	}

	// Retry succeeds without stale name or town lock residue.
	f.guildPoints.err = nil
	if _, err := svc.BuildStore(ctx, owner.ID, "town1", "001"); err != nil {
		t.Fatalf("retry BuildStore failed: %v", err)
	}
}

func TestStoreConcurrentPurchasesConserveAssets_Integration(t *testing.T) {
	f := newStoreDBFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	owner, err := database.CreateTestCharacterWithFunds(ctx, f.db, "StoreSO", store.StorePrice+1000)
	if err != nil {
		t.Fatal(err)
	}
	wpn, err := item.NewInstance("weapon-01", 1)
	if err != nil {
		t.Fatal(err)
	}
	wpn.EnhancementLevel = 4
	if _, err := database.CreateTestDepot(ctx, f.db, owner.ID, 0, []item.Instance{wpn}); err != nil {
		t.Fatal(err)
	}

	svc := f.service()
	if _, err := svc.BuildStore(ctx, owner.ID, "town1", "001"); err != nil {
		t.Fatal(err)
	}
	const price = 400
	sale, err := svc.ListGoldItem(ctx, owner.ID, wpn.ID, price)
	if err != nil {
		t.Fatal(err)
	}

	const numBuyers = 4
	buyers := make([]string, numBuyers)
	fns := make([]func() error, numBuyers)
	for i := range numBuyers {
		b, err := database.CreateTestCharacterWithFunds(ctx, f.db, fmt.Sprintf("SBuy%d", i), 1000)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.CreateTestDepot(ctx, f.db, b.ID, 0, nil); err != nil {
			t.Fatal(err)
		}
		buyers[i] = b.ID
		buyerID := b.ID
		fns[i] = func() error {
			opCtx, opCancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer opCancel()
			return errOnly(svc.BuyItem(opCtx, buyerID, sale.StoreID, sale.ID))
		}
	}

	errs := testutil.RunRace(fns...)
	successes := 0
	for _, err := range errs {
		if testutil.IsDeadlockError(err) {
			t.Fatalf("unexpected deadlock during concurrent BuyItem: %v", err)
		}
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("expected exactly 1 purchase success, got %d (errs=%v)", successes, errs)
	}

	totalBuyerGold := 0
	totalBuyerItems := 0
	for _, bID := range buyers {
		b, err := f.chars.FindByID(ctx, bID)
		if err != nil {
			t.Fatal(err)
		}
		totalBuyerGold += b.Money
		dep, err := f.depots.FindByCharacterID(ctx, bID)
		if err != nil {
			t.Fatal(err)
		}
		totalBuyerItems += len(dep.Items)
	}
	remittances, err := f.depots.ListRemittances(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	heldGold := 0
	for _, r := range remittances {
		heldGold += r.Amount
	}
	if totalBuyerGold+heldGold != numBuyers*1000 {
		t.Fatalf("gold not conserved: buyerGold=%d heldGold=%d", totalBuyerGold, heldGold)
	}
	if totalBuyerItems != 1 {
		t.Fatalf("expected exactly 1 delivered item, got %d", totalBuyerItems)
	}
}
