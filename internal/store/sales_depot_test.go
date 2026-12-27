package store_test

import (
	"context"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type strictUninitDepotRepo struct {
	depots    map[string]depot.Depot
	saveCalls int
}

func newStrictUninitDepotRepo() *strictUninitDepotRepo {
	return &strictUninitDepotRepo{depots: make(map[string]depot.Depot)}
}

func (m *strictUninitDepotRepo) FindByCharacterID(_ context.Context, characterID string) (depot.Depot, error) {
	d, ok := m.depots[characterID]
	if !ok {
		return depot.Depot{}, depot.ErrNotFound
	}
	return d, nil
}

func (m *strictUninitDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *strictUninitDepotRepo) Save(_ context.Context, d depot.Depot) error {
	m.saveCalls++
	m.depots[d.CharacterID] = d
	return nil
}

type salesDepotTestFixture struct {
	svc       *store.Service
	storeRepo *mockStoreRepo
	charRepo  *mockCharRepo
	depotRepo *strictUninitDepotRepo
	catalog   *mockCatalog
}

func setupSalesDepotFixture(t *testing.T) *salesDepotTestFixture {
	t.Helper()
	storeRepo := newMockStoreRepo()
	charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
	depotRepo := newStrictUninitDepotRepo()
	catalog := &mockCatalog{items: map[string]coreitem.Definition{
		"wpn_001": {ID: "wpn_001", Name: "ひのきのぼう", Price: 100},
	}}

	c1, _ := corecharacter.NewWithOptions("Seller", "job-01", "m", nil)
	c1.ID = "c_seller"
	_ = c1.AddMoney(100000)
	charRepo.chars["c_seller"] = c1

	c2, _ := corecharacter.NewWithOptions("Buyer", "job-01", "m", nil)
	c2.ID = "c_buyer"
	_ = c2.AddMoney(100000)
	charRepo.chars["c_buyer"] = c2

	svc, err := store.NewService(
		storeRepo,
		charRepo,
		depotRepo,
		catalog,
		&mockTxProvider{},
		store.WithTransactionRunner(txtest.UnusedRunner{}),
		store.WithDeliveryService(stubStoreDelivery{}),
		store.WithNowFunc(func() time.Time { return time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC) }),
	)
	if err != nil {
		t.Fatal(err)
	}

	return &salesDepotTestFixture{
		svc:       svc,
		storeRepo: storeRepo,
		charRepo:  charRepo,
		depotRepo: depotRepo,
		catalog:   catalog,
	}
}

func TestBuyItem_WithUninitializedBuyerDepot(t *testing.T) {
	f := setupSalesDepotFixture(t)
	ctx := context.Background()

	// Seller opens a store and lists an item (seller has depot with item)
	_, err := f.svc.BuildStore(ctx, "c_seller", "town1", "001")
	if err != nil {
		t.Fatalf("BuildStore failed: %v", err)
	}

	sellerDepot := depot.Depot{
		CharacterID: "c_seller",
		Capacity:    10,
		Items: []coreitem.Instance{
			{ID: "item-inst-1", DefinitionID: "wpn_001", Quantity: 1},
		},
	}
	_ = f.depotRepo.Save(ctx, sellerDepot)

	sale, err := f.svc.ListGoldItem(ctx, "c_seller", "item-inst-1", 500)
	if err != nil {
		t.Fatalf("ListGoldItem failed: %v", err)
	}

	// Ensure buyer depot is completely uninitialized (not present in repo)
	if _, err := f.depotRepo.FindByCharacterID(ctx, "c_buyer"); err != depot.ErrNotFound {
		t.Fatalf("expected buyer depot to be uninitialized")
	}

	// Buyer purchases item
	if _, err := f.svc.BuyItem(ctx, "c_buyer", sale.StoreID, sale.ID); err != nil {
		t.Fatalf("BuyItem failed on uninitialized buyer depot: %v", err)
	}

	// Verify buyer depot was auto-created and contains the purchased item
	bDepot, err := f.depotRepo.FindByCharacterID(ctx, "c_buyer")
	if err != nil {
		t.Fatalf("buyer depot was not created: %v", err)
	}
	if len(bDepot.Items) != 1 || bDepot.Items[0].DefinitionID != "wpn_001" {
		t.Fatalf("expected purchased item in buyer depot, got %+v", bDepot.Items)
	}
}

func TestCancelSale_WithUninitializedDepot(t *testing.T) {
	f := setupSalesDepotFixture(t)
	ctx := context.Background()

	_, err := f.svc.BuildStore(ctx, "c_seller", "town1", "001")
	if err != nil {
		t.Fatalf("BuildStore failed: %v", err)
	}

	sellerDepot := depot.Depot{
		CharacterID: "c_seller",
		Capacity:    10,
		Items: []coreitem.Instance{
			{ID: "item-inst-1", DefinitionID: "wpn_001", Quantity: 1},
		},
	}
	_ = f.depotRepo.Save(ctx, sellerDepot)

	sale, err := f.svc.ListGoldItem(ctx, "c_seller", "item-inst-1", 500)
	if err != nil {
		t.Fatalf("ListGoldItem failed: %v", err)
	}

	// Simulate depot record being deleted or missing
	delete(f.depotRepo.depots, "c_seller")

	// Withdraw listing should succeed and re-create depot under lock
	if _, err := f.svc.WithdrawListing(ctx, "c_seller", sale.ID); err != nil {
		t.Fatalf("WithdrawListing failed on missing seller depot: %v", err)
	}

	sDepot, err := f.depotRepo.FindByCharacterID(ctx, "c_seller")
	if err != nil {
		t.Fatalf("seller depot was not recreated: %v", err)
	}
	if len(sDepot.Items) != 1 || sDepot.Items[0].DefinitionID != "wpn_001" {
		t.Fatalf("expected returned item in seller depot, got %+v", sDepot.Items)
	}
}

func TestListGoldItem_WithUninitializedDepot(t *testing.T) {
	f := setupSalesDepotFixture(t)
	ctx := context.Background()

	_, err := f.svc.BuildStore(ctx, "c_seller", "town1", "001")
	if err != nil {
		t.Fatalf("BuildStore failed: %v", err)
	}

	// Attempting to list item from uninitialized depot should fail with ErrItemNotFound, not unhandled depot.ErrNotFound
	_, err = f.svc.ListGoldItem(ctx, "c_seller", "nonexistent-item", 500)
	if err != store.ErrItemNotFound {
		t.Errorf("expected store.ErrItemNotFound, got %v", err)
	}
}

func TestTradeItem_WithUninitializedDepot(t *testing.T) {
	f := setupSalesDepotFixture(t)
	ctx := context.Background()

	_, err := f.svc.BuildStore(ctx, "c_seller", "town1", "001")
	if err != nil {
		t.Fatalf("BuildStore failed: %v", err)
	}

	sellerDepot := depot.Depot{
		CharacterID: "c_seller",
		Capacity:    10,
		Items: []coreitem.Instance{
			{ID: "item-inst-1", DefinitionID: "wpn_001", Quantity: 1},
		},
	}
	_ = f.depotRepo.Save(ctx, sellerDepot)

	sale, err := f.svc.ListBarterItem(ctx, "c_seller", "item-inst-1", "ひのきのぼう")
	if err != nil {
		t.Fatalf("ListBarterItem failed: %v", err)
	}

	// Customer with uninitialized depot tries to trade
	_, err = f.svc.TradeItem(ctx, "c_buyer", sale.StoreID, sale.ID)
	if err != store.ErrTradeItemMissing {
		t.Errorf("expected ErrTradeItemMissing, got %v", err)
	}
}

func TestTradeItem_NilDeliveryRejectsBeforeSavingDepots(t *testing.T) {
	f := setupSalesDepotFixture(t)
	ctx := context.Background()

	svcNoDelivery, err := store.NewService(
		f.storeRepo,
		f.charRepo,
		f.depotRepo,
		f.catalog,
		&mockTxProvider{},
		store.WithTransactionRunner(txtest.UnusedRunner{}),
		store.WithNowFunc(func() time.Time { return time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC) }),
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svcNoDelivery.BuildStore(ctx, "c_seller", "town1", "001"); err != nil {
		t.Fatalf("BuildStore failed: %v", err)
	}

	_ = f.depotRepo.Save(ctx, depot.Depot{
		CharacterID: "c_seller",
		Capacity:    10,
		Items:       []coreitem.Instance{{ID: "seller-item", DefinitionID: "wpn_001", Quantity: 1}},
	})
	_ = f.depotRepo.Save(ctx, depot.Depot{
		CharacterID: "c_buyer",
		Capacity:    10,
		Items:       []coreitem.Instance{{ID: "buyer-item", DefinitionID: "wpn_001", Quantity: 1}},
	})

	sale, err := svcNoDelivery.ListBarterItem(ctx, "c_seller", "seller-item", "ひのきのぼう")
	if err != nil {
		t.Fatalf("ListBarterItem failed: %v", err)
	}

	f.depotRepo.saveCalls = 0
	if _, err := svcNoDelivery.TradeItem(ctx, "c_buyer", sale.StoreID, sale.ID); err == nil {
		t.Fatal("expected error when store delivery service is nil")
	}
	if f.depotRepo.saveCalls != 0 {
		t.Fatalf("expected 0 depot saves when delivery is nil, got %d", f.depotRepo.saveCalls)
	}
	if _, err := f.storeRepo.GetSaleByIDForUpdate(ctx, sale.ID); err != nil {
		t.Fatalf("expected sale listing to remain intact, got %v", err)
	}
}
