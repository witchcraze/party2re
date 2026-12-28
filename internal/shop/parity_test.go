package shop_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
)

type mockHelperProvider struct {
	activeIDs []string
	err       error
}

func (m *mockHelperProvider) GetActiveHelperItemIDs(_ context.Context, _ time.Time) ([]string, error) {
	return m.activeIDs, m.err
}

type mockCollectionRecorder struct {
	recorded []string
}

func (m *mockCollectionRecorder) RecordHeldItems(_ context.Context, _ string, inv coreinventory.Inventory, _ ...map[string]string) ([]string, error) {
	var added []string
	for _, held := range inv.Items {
		added = append(added, held.DefinitionID)
		m.recorded = append(m.recorded, held.DefinitionID)
	}
	return added, nil
}

func setupParityTest(t *testing.T) (*shop.Service, *characterRepoStub, *inventoryRepoStub, *depotRepoStub, *mockHelperProvider, *mockCollectionRecorder) {
	t.Helper()
	w1 := item.Definition{ID: "weapon-01", Name: "Club", Price: 50, Slot: item.SlotMainHand}
	w2 := item.Definition{ID: "weapon-02", Name: "Copper Sword", Price: 120, Slot: item.SlotMainHand}
	w7 := item.Definition{ID: "weapon-07", Name: "Rapier", Price: 300, Slot: item.SlotMainHand}
	a1 := item.Definition{ID: "armor-01", Name: "Plain Clothes", Price: 30, Slot: item.SlotBody}
	i1 := item.Definition{ID: "item-001", Name: "Herb", Price: 10}
	i2 := item.Definition{ID: "item-007", Name: "Antidote", Price: 15}
	i3 := item.Definition{ID: "item-008", Name: "Moon Herb", Price: 20}
	i4 := item.Definition{ID: "item-009", Name: "Angel Bell", Price: 30}
	i5 := item.Definition{ID: "item-127", Name: "Memory Bell", Price: 40}

	catalog, err := item.NewCatalog([]item.Definition{w1, w2, w7, a1, i1, i2, i3, i4, i5})
	if err != nil {
		t.Fatal(err)
	}

	charRepo := newCharacterRepoStub()
	invRepo := newInventoryRepoStub()
	depotRepo := newDepotRepoStub()
	helperMock := &mockHelperProvider{}
	recorderMock := &mockCollectionRecorder{}

	svc, err := shop.NewService(
		charRepo,
		invRepo,
		catalog, tradetest.Shop(),
		shop.WithDepotRepository(depotRepo),
		shop.WithHelperProvider(helperMock),
		shop.WithCollectionRecorder(recorderMock),
		shop.WithTransactionProvider(&mockTxProvider{}),
	)
	if err != nil {
		t.Fatal(err)
	}

	return svc, charRepo, invRepo, depotRepo, helperMock, recorderMock
}

func TestCalculateRetailPrice(t *testing.T) {
	svc, _, _, _, _, _ := setupParityTest(t)

	// Standard shop: 2x multiplier
	priceItem, err := svc.CalculateRetailPrice(shop.ShopTypeItem, "item-001", 100)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if priceItem != 200 {
		t.Errorf("retail price = %d, want 200", priceItem)
	}

	priceWeapon, err := svc.CalculateRetailPrice(shop.ShopTypeWeapon, "weapon-01", 50)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if priceWeapon != 100 {
		t.Errorf("retail price = %d, want 100", priceWeapon)
	}

	// Accessory shop: 10x multiplier
	priceAcce, err := svc.CalculateRetailPrice(shop.ShopTypeAccessory, "item-147", 50)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if priceAcce != 500 {
		t.Errorf("retail price = %d, want 500", priceAcce)
	}

	// Rare accessory items: 1000x multiplier
	price150, err := svc.CalculateRetailPrice(shop.ShopTypeAccessory, "item-150", 150)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if price150 != 150000 {
		t.Errorf("retail price = %d, want 150000", price150)
	}

	// Non-positive price
	zeroPrice, err := svc.CalculateRetailPrice(shop.ShopTypeItem, "item-001", 0)
	if err != nil || zeroPrice != 0 {
		t.Errorf("zero price = %d, err = %v", zeroPrice, err)
	}
}

func TestPurchase_SlotOccupied_AutoTransferToDepot(t *testing.T) {
	svc, charRepo, invRepo, depotRepo, _, recorder := setupParityTest(t)
	char := createTestCharacter(t, charRepo, "Fighter", 1000)

	// 1. First weapon purchase -> empty inventory -> goes to inventory
	res1, err := svc.PurchaseInShop(context.Background(), char.ID, shop.ShopTypeWeapon, "weapon-01")
	if err != nil {
		t.Fatalf("first purchase error: %v", err)
	}
	if res1.TransferredToDepot {
		t.Errorf("expected first weapon to be placed in inventory")
	}
	if res1.ItemName != "Club" {
		t.Errorf("first purchase name = %q, want Club", res1.ItemName)
	}
	if res1.TotalPrice != 100 { // 50 * 2
		t.Errorf("res1 TotalPrice = %d, want 100", res1.TotalPrice)
	}
	if len(recorder.recorded) != 1 || recorder.recorded[0] != "weapon-01" {
		t.Errorf("expected weapon-01 to be recorded to collection, got %v", recorder.recorded)
	}

	inv, _ := invRepo.FindByCharacterID(context.Background(), char.ID)
	if len(inv.Items) != 1 || inv.Items[0].DefinitionID != "weapon-01" {
		t.Fatalf("expected 1 weapon in inventory, got %#v", inv.Items)
	}

	// 2. Second weapon purchase -> slot occupied -> auto-transfers to depot
	res2, err := svc.PurchaseInShop(context.Background(), char.ID, shop.ShopTypeWeapon, "weapon-02")
	if err != nil {
		t.Fatalf("second purchase error: %v", err)
	}
	if !res2.TransferredToDepot {
		t.Errorf("expected second weapon to be auto-transferred to depot")
	}
	if res2.ItemName != "Copper Sword" || res2.Character.Name != char.Name {
		t.Errorf("depot purchase names = %q, %q", res2.ItemName, res2.Character.Name)
	}
	if res2.TotalPrice != 240 { // 120 * 2
		t.Errorf("res2 TotalPrice = %d, want 240", res2.TotalPrice)
	}

	// Inventory must still have only 1 item
	invAfter, _ := invRepo.FindByCharacterID(context.Background(), char.ID)
	if len(invAfter.Items) != 1 {
		t.Errorf("inventory item count = %d, want 1", len(invAfter.Items))
	}

	// Depot must have the second weapon
	dep, err := depotRepo.FindByCharacterID(context.Background(), char.ID)
	if err != nil {
		t.Fatalf("depot not found: %v", err)
	}
	if len(dep.Items) != 1 || dep.Items[0].DefinitionID != "weapon-02" {
		t.Errorf("depot items mismatch: %#v", dep.Items)
	}

	// Character money: 1000 - 100 - 240 = 660
	finalChar, _ := charRepo.FindByID(context.Background(), char.ID)
	if finalChar.Money != 660 {
		t.Errorf("finalChar.Money = %d, want 660", finalChar.Money)
	}
}

func TestPurchase_DepotFullDeliversOverCapacity(t *testing.T) {
	svc, charRepo, invRepo, depotRepo, _, _ := setupParityTest(t)
	char := createTestCharacter(t, charRepo, "Hero", 1000)

	// Pre-occupy weapon slot in inventory
	inv, _ := invRepo.FindByCharacterID(context.Background(), char.ID)
	w1Inst, _ := item.NewInstance("weapon-01", 1)
	_ = inv.Add(w1Inst)
	_ = invRepo.Save(context.Background(), inv)

	// Create a depot and fill it to capacity (5)
	dep, _ := depot.NewDepotWithCapacity(char.ID, 0, 0, 0)
	for i := 1; i <= 5; i++ {
		inst, _ := item.NewInstance("dummy_item", 1)
		inst.ID = "dummy-inst-" + string(rune('a'+i))
		inst.DefinitionID = "dummy-def-" + string(rune('a'+i))
		dep.Items = append(dep.Items, inst)
	}
	_ = depotRepo.Save(context.Background(), dep)

	// send_item appends to a full depot (system.cgi:818-837).
	if _, err := svc.PurchaseInShop(context.Background(), char.ID, shop.ShopTypeWeapon, "weapon-02"); err != nil {
		t.Fatalf("purchase into full depot: %v", err)
	}
	charAfter, _ := charRepo.FindByID(context.Background(), char.ID)
	depAfter, _ := depotRepo.FindByCharacterID(context.Background(), char.ID)
	if charAfter.Money >= 1000 || len(depAfter.Items) != 6 || depAfter.Quantity("weapon-02") != 1 {
		t.Errorf("want paid delivery as a 6th slot, got money=%d depot=%+v", charAfter.Money, depAfter.Items)
	}
}

func TestPurchase_ActiveHelperExclusion(t *testing.T) {
	svc, charRepo, _, _, helperMock, _ := setupParityTest(t)
	char := createTestCharacter(t, charRepo, "Hero", 1000)

	// Mark weapon-01 as active in a helper quest
	helperMock.activeIDs = []string{"weapon-01"}

	// Attempt to purchase weapon-01 -> rejected with ErrItemUnavailable
	_, err := svc.PurchaseInShop(context.Background(), char.ID, shop.ShopTypeWeapon, "weapon-01")
	if !errors.Is(err, shop.ErrItemUnavailable) {
		t.Fatalf("expected ErrItemUnavailable, got %v", err)
	}

	// Purchase weapon-02 (not in helper) -> succeeds
	res, err := svc.PurchaseInShop(context.Background(), char.ID, shop.ShopTypeWeapon, "weapon-02")
	if err != nil {
		t.Fatalf("weapon-02 purchase error: %v", err)
	}
	if res.TotalPrice != 240 {
		t.Errorf("TotalPrice = %d, want 240", res.TotalPrice)
	}
}

func TestGetCatalog_JobLevelProgression_And_HelperExclusion(t *testing.T) {
	svc, charRepo, _, _, helperMock, _ := setupParityTest(t)
	char := createTestCharacter(t, charRepo, "Hero", 1000)
	char.JobLevel = 0
	_ = charRepo.Update(context.Background(), char)

	// Helper has item-001
	helperMock.activeIDs = []string{"item-001"}

	catalog, err := svc.GetCatalog(context.Background(), shop.ShopTypeItem, char.ID)
	if err != nil {
		t.Fatalf("GetCatalog error: %v", err)
	}

	if catalog.ShopType != shop.ShopTypeItem {
		t.Errorf("ShopType = %s, want item", catalog.ShopType)
	}

	// For job_lv 0, item shop sells: item-001, item-007, item-008, item-009, item-127
	// But item-001 is excluded by helper!
	if len(catalog.Items) != 4 {
		t.Fatalf("catalog omitted valid entries: %+v", catalog.Items)
	}
	for _, it := range catalog.Items {
		if it.ID == "item-001" {
			t.Errorf("item-001 should have been excluded by active helper quest")
		}
		if it.ID == "item-007" {
			if it.RetailPrice != 30 { // 15 base * 2 = 30
				t.Errorf("item-007 retail price = %d, want 30", it.RetailPrice)
			}
		}
	}
}

func TestGetCatalogPropagatesRequiredHelperReadFailure(t *testing.T) {
	svc, chars, _, _, helper, _ := setupParityTest(t)
	char := createTestCharacter(t, chars, "Hero", 1000)
	helper.err = errors.New("helper store unavailable")
	got, err := svc.GetCatalog(context.Background(), shop.ShopTypeWeapon, char.ID)
	if !errors.Is(err, helper.err) || got.Items != nil {
		t.Fatalf("partial catalog: %+v %v", got, err)
	}
}

func TestBatchPurchase_DirectToDepot(t *testing.T) {
	svc, charRepo, invRepo, depotRepo, _, _ := setupParityTest(t)
	char := createTestCharacter(t, charRepo, "Hero", 2000)

	req := []shop.BatchPurchaseItemRequest{
		{ItemDefinitionID: "weapon-01", Quantity: 2}, // 50 * 2 * 2 = 200
		{ItemDefinitionID: "weapon-02", Quantity: 1}, // 100 * 2 * 1 = 200
	}

	result, err := svc.BatchPurchase(context.Background(), char.ID, shop.ShopTypeWeapon, req)
	if err != nil {
		t.Fatalf("BatchPurchase error: %v", err)
	}

	if result.TotalPrice != 440 {
		t.Errorf("result.TotalPrice = %d, want 440", result.TotalPrice)
	}
	if result.ItemNames["weapon-01"] != "Club" || result.ItemNames["weapon-02"] != "Copper Sword" || result.Character.Name != char.Name {
		t.Errorf("batch purchase names = %v, actor %q", result.ItemNames, result.Character.Name)
	}

	// Inventory must be untouched (all to depot)
	inv, _ := invRepo.FindByCharacterID(context.Background(), char.ID)
	if len(inv.Items) != 0 {
		t.Errorf("inventory should have remained empty, got %d items", len(inv.Items))
	}

	// Non-stackable weapons expand into 3 separate single-unit Depot rows
	if len(result.Purchased) != 3 {
		t.Fatalf("result.Purchased count = %d, want 3", len(result.Purchased))
	}
	dep, err := depotRepo.FindByCharacterID(context.Background(), char.ID)
	if err != nil {
		t.Fatalf("depot not found: %v", err)
	}
	if len(dep.Items) != 3 {
		t.Fatalf("depot items count = %d, want 3", len(dep.Items))
	}
	seenIDs := make(map[string]struct{}, 3)
	defCounts := make(map[string]int)
	for _, it := range dep.Items {
		if it.Quantity != 1 {
			t.Errorf("depot item %s quantity = %d, want 1", it.DefinitionID, it.Quantity)
		}
		if _, dup := seenIDs[it.ID]; dup {
			t.Errorf("duplicate depot instance id %q", it.ID)
		}
		seenIDs[it.ID] = struct{}{}
		defCounts[it.DefinitionID]++
	}
	if defCounts["weapon-01"] != 2 || defCounts["weapon-02"] != 1 {
		t.Errorf("depot def counts = %v, want weapon-01:2 weapon-02:1", defCounts)
	}

	// Money: 2000 - 440 = 1560
	savedChar, _ := charRepo.FindByID(context.Background(), char.ID)
	if savedChar.Money != 1560 {
		t.Errorf("savedChar.Money = %d, want 1560", savedChar.Money)
	}
}

func TestBatchPurchase_UnsupportedShop(t *testing.T) {
	svc, charRepo, _, _, _, _ := setupParityTest(t)
	char := createTestCharacter(t, charRepo, "Hero", 2000)

	req := []shop.BatchPurchaseItemRequest{
		{ItemDefinitionID: "weapon-01", Quantity: 1},
	}

	// Accessory shop does not support batch purchase
	_, err := svc.BatchPurchase(context.Background(), char.ID, shop.ShopTypeAccessory, req)
	if !errors.Is(err, shop.ErrInvalidShopType) {
		t.Errorf("expected ErrInvalidShopType for ShopTypeAccessory, got %v", err)
	}

	// Arbitrary/unknown shop type
	_, err = svc.BatchPurchase(context.Background(), char.ID, shop.ShopType("secret"), req)
	if !errors.Is(err, shop.ErrInvalidShopType) {
		t.Errorf("expected ErrInvalidShopType for unknown shop, got %v", err)
	}
}

func TestBatchPurchase_CatalogValidation(t *testing.T) {
	svc, charRepo, _, _, _, _ := setupParityTest(t)
	char := createTestCharacter(t, charRepo, "Hero", 2000)
	char.JobLevel = 0
	_ = charRepo.Update(context.Background(), char)

	// 1. Attempting to buy an item from the wrong shop (item-007 at weapon shop)
	reqWrongShop := []shop.BatchPurchaseItemRequest{
		{ItemDefinitionID: "item-007", Quantity: 1},
	}
	_, err := svc.BatchPurchase(context.Background(), char.ID, shop.ShopTypeWeapon, reqWrongShop)
	if !errors.Is(err, shop.ErrItemNotFound) {
		t.Errorf("expected ErrItemNotFound for item-007 in weapon shop, got %v", err)
	}

	// 2. Attempting to buy an unearned item due to low JobLevel
	// weapon-07 is available only for jobLv >= 1 (6 + jobLv = weapon-07 when jobLv=1)
	reqHigherTier := []shop.BatchPurchaseItemRequest{
		{ItemDefinitionID: "weapon-07", Quantity: 1},
	}
	_, err = svc.BatchPurchase(context.Background(), char.ID, shop.ShopTypeWeapon, reqHigherTier)
	if !errors.Is(err, shop.ErrItemNotFound) {
		t.Errorf("expected ErrItemNotFound for weapon-07 at jobLv 0, got %v", err)
	}

	// Now increase JobLevel to 1, weapon-07 should succeed
	char.JobLevel = 1
	_ = charRepo.Update(context.Background(), char)
	res, err := svc.BatchPurchase(context.Background(), char.ID, shop.ShopTypeWeapon, reqHigherTier)
	if err != nil {
		t.Fatalf("expected weapon-07 to succeed at jobLv 1, got error: %v", err)
	}
	if len(res.Purchased) != 1 || res.Purchased[0].DefinitionID != "weapon-07" {
		t.Errorf("expected weapon-07 purchased, got %v", res.Purchased)
	}
}

func TestBatchPurchase_HelperExclusion(t *testing.T) {
	svc, charRepo, _, _, helperMock, _ := setupParityTest(t)
	char := createTestCharacter(t, charRepo, "Hero", 2000)

	helperMock.activeIDs = []string{"weapon-01"}

	req := []shop.BatchPurchaseItemRequest{
		{ItemDefinitionID: "weapon-01", Quantity: 1},
	}
	_, err := svc.BatchPurchase(context.Background(), char.ID, shop.ShopTypeWeapon, req)
	if !errors.Is(err, shop.ErrItemUnavailable) {
		t.Errorf("expected ErrItemUnavailable for active helper quest item, got %v", err)
	}
}

func TestBatchPurchase_DepotFullDeliversOverCapacity(t *testing.T) {
	svc, charRepo, _, depotRepo, _, _ := setupParityTest(t)
	char := createTestCharacter(t, charRepo, "Hero", 2000)

	// Depot filled with 4 items (capacity is 5)
	dep, _ := depot.NewDepotWithCapacity(char.ID, 0, 0, 0)
	for i := 1; i <= 4; i++ {
		inst, _ := item.NewInstance("dummy_item", 1)
		inst.ID = "dummy-batch-" + string(rune('a'+i))
		inst.DefinitionID = "dummy-batch-def-" + string(rune('a'+i))
		dep.Items = append(dep.Items, inst)
	}
	_ = depotRepo.Save(context.Background(), dep)

	req := []shop.BatchPurchaseItemRequest{
		{ItemDefinitionID: "weapon-01", Quantity: 1},
		{ItemDefinitionID: "weapon-02", Quantity: 1},
	}

	// Both items are delivered even though the second exceeds capacity 5.
	if _, err := svc.BatchPurchase(context.Background(), char.ID, shop.ShopTypeWeapon, req); err != nil {
		t.Fatalf("batch purchase past capacity: %v", err)
	}
	savedChar, _ := charRepo.FindByID(context.Background(), char.ID)
	depAfter, _ := depotRepo.FindByCharacterID(context.Background(), char.ID)
	if savedChar.Money >= 2000 || len(depAfter.Items) != 6 {
		t.Errorf("want both weapons delivered (6 slots) and paid, got money=%d slots=%d", savedChar.Money, len(depAfter.Items))
	}
}

// Legacy armor.cgi kau filters armor requests (get_helper_item(2)), but
// matomete_kau filters weapon requests by number (get_helper_item(1)).
func TestArmorBatchPurchaseFiltersWeaponHelperRequests(t *testing.T) {
	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	chars, helper := newCharacterRepoStub(), &mockHelperProvider{}
	svc, err := shop.NewService(chars, newInventoryRepoStub(), catalog, tradetest.Shop(),
		shop.WithDepotRepository(newDepotRepoStub()), shop.WithHelperProvider(helper),
		shop.WithTransactionProvider(&mockTxProvider{}))
	if err != nil {
		t.Fatal(err)
	}
	char := createTestCharacter(t, chars, "Hero", 100000)
	ctx := context.Background()
	flags := func(id string) (bool, bool, bool) {
		got, err := svc.GetCatalog(ctx, shop.ShopTypeArmor, char.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range got.Items {
			if it.ID == id {
				return true, it.Purchasable, it.BatchPurchasable
			}
		}
		return false, false, false
	}
	batch := func(id string) error {
		_, err := svc.BatchPurchase(ctx, char.ID, shop.ShopTypeArmor, []shop.BatchPurchaseItemRequest{{ItemDefinitionID: id, Quantity: 1}})
		return err
	}

	helper.activeIDs = []string{"armor-01"}
	if listed, single, many := flags("armor-01"); !listed || single || !many {
		t.Fatalf("armor request: listed=%v single=%v batch=%v, want batch only", listed, single, many)
	}
	if _, err := svc.PurchaseInShop(ctx, char.ID, shop.ShopTypeArmor, "armor-01"); !errors.Is(err, shop.ErrItemUnavailable) {
		t.Fatalf("single purchase of requested armor: %v", err)
	}
	if err := batch("armor-01"); err != nil {
		t.Fatalf("batch purchase of requested armor: %v", err)
	}

	helper.activeIDs = []string{"weapon-02"}
	if listed, single, many := flags("armor-02"); !listed || !single || many {
		t.Fatalf("weapon request: listed=%v single=%v batch=%v, want single only", listed, single, many)
	}
	if err := batch("armor-02"); !errors.Is(err, shop.ErrItemUnavailable) {
		t.Fatalf("batch purchase of armor matching a requested weapon: %v", err)
	}
	if _, err := svc.PurchaseInShop(ctx, char.ID, shop.ShopTypeArmor, "armor-02"); err != nil {
		t.Fatalf("single purchase of armor matching a requested weapon: %v", err)
	}
}

func TestBatchPurchase_TotalQuantityCapAndExpansion(t *testing.T) {
	t.Run("49 weapons on one line create 49 single-unit depot rows", func(t *testing.T) {
		svc, charRepo, _, depotRepo, _, _ := setupParityTest(t)
		char := createTestCharacter(t, charRepo, "Hero", 100000)

		res, err := svc.BatchPurchase(context.Background(), char.ID, shop.ShopTypeWeapon, []shop.BatchPurchaseItemRequest{
			{ItemDefinitionID: "weapon-01", Quantity: shop.MaxTransactionQuantity},
		})
		if err != nil {
			t.Fatalf("49 weapons failed: %v", err)
		}
		if len(res.Purchased) != 49 {
			t.Fatalf("len(res.Purchased) = %d, want 49", len(res.Purchased))
		}
		dep, err := depotRepo.FindByCharacterID(context.Background(), char.ID)
		if err != nil {
			t.Fatalf("depot not found: %v", err)
		}
		if len(dep.Items) != 49 {
			t.Fatalf("depot rows = %d, want 49", len(dep.Items))
		}
		for i, it := range dep.Items {
			if it.DefinitionID != "weapon-01" || it.Quantity != 1 {
				t.Fatalf("row %d = %+v, want weapon-01 qty 1", i, it)
			}
		}
	})

	t.Run("49 armors split across lines create 49 single-unit depot rows", func(t *testing.T) {
		svc, charRepo, _, depotRepo, _, _ := setupParityTest(t)
		char := createTestCharacter(t, charRepo, "Hero", 100000)

		res, err := svc.BatchPurchase(context.Background(), char.ID, shop.ShopTypeArmor, []shop.BatchPurchaseItemRequest{
			{ItemDefinitionID: "armor-01", Quantity: 20},
			{ItemDefinitionID: "armor-01", Quantity: 29},
		})
		if err != nil {
			t.Fatalf("49 armors failed: %v", err)
		}
		if len(res.Purchased) != 49 {
			t.Fatalf("len(res.Purchased) = %d, want 49", len(res.Purchased))
		}
		dep, err := depotRepo.FindByCharacterID(context.Background(), char.ID)
		if err != nil {
			t.Fatalf("depot not found: %v", err)
		}
		if len(dep.Items) != 49 {
			t.Fatalf("depot rows = %d, want 49", len(dep.Items))
		}
		for i, it := range dep.Items {
			if it.DefinitionID != "armor-01" || it.Quantity != 1 {
				t.Fatalf("row %d = %+v, want armor-01 qty 1", i, it)
			}
		}
	})

	t.Run("49 stackable consumables split across lines merge into one depot row", func(t *testing.T) {
		svc, charRepo, _, depotRepo, _, _ := setupParityTest(t)
		char := createTestCharacter(t, charRepo, "Hero", 100000)

		res, err := svc.BatchPurchase(context.Background(), char.ID, shop.ShopTypeItem, []shop.BatchPurchaseItemRequest{
			{ItemDefinitionID: "item-001", Quantity: 20},
			{ItemDefinitionID: "item-001", Quantity: 29},
		})
		if err != nil {
			t.Fatalf("49 items failed: %v", err)
		}
		if res.TotalPrice != 49*20 {
			t.Errorf("TotalPrice = %d, want %d", res.TotalPrice, 49*20)
		}
		dep, err := depotRepo.FindByCharacterID(context.Background(), char.ID)
		if err != nil {
			t.Fatalf("depot not found: %v", err)
		}
		if len(dep.Items) != 1 || dep.Items[0].DefinitionID != "item-001" || dep.Items[0].Quantity != 49 {
			t.Fatalf("depot items = %+v, want single item-001 stack of 49", dep.Items)
		}
	})

	t.Run("rejects totals above 49 and overflow without changing wallet or depot", func(t *testing.T) {
		cases := []struct {
			name string
			req  []shop.BatchPurchaseItemRequest
		}{
			{
				name: "50 on one line",
				req:  []shop.BatchPurchaseItemRequest{{ItemDefinitionID: "weapon-01", Quantity: 50}},
			},
			{
				name: "49 plus 1 across lines",
				req: []shop.BatchPurchaseItemRequest{
					{ItemDefinitionID: "weapon-01", Quantity: 49},
					{ItemDefinitionID: "weapon-01", Quantity: 1},
				},
			},
			{
				name: "25 plus 25 across lines",
				req: []shop.BatchPurchaseItemRequest{
					{ItemDefinitionID: "weapon-01", Quantity: 25},
					{ItemDefinitionID: "weapon-02", Quantity: 25},
				},
			},
			{
				name: "overflow second line",
				req: []shop.BatchPurchaseItemRequest{
					{ItemDefinitionID: "weapon-01", Quantity: 1},
					{ItemDefinitionID: "weapon-01", Quantity: math.MaxInt},
				},
			},
			{
				name: "zero quantity line",
				req:  []shop.BatchPurchaseItemRequest{{ItemDefinitionID: "weapon-01", Quantity: 0}},
			},
			{
				name: "negative quantity line",
				req:  []shop.BatchPurchaseItemRequest{{ItemDefinitionID: "weapon-01", Quantity: -1}},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				svc, charRepo, _, depotRepo, _, _ := setupParityTest(t)
				char := createTestCharacter(t, charRepo, "Hero", 100000)

				_, err := svc.BatchPurchase(context.Background(), char.ID, shop.ShopTypeWeapon, tc.req)
				if !errors.Is(err, shop.ErrInvalidQuantity) {
					t.Fatalf("err = %v, want ErrInvalidQuantity", err)
				}
				savedChar, _ := charRepo.FindByID(context.Background(), char.ID)
				if savedChar.Money != 100000 {
					t.Errorf("wallet changed on rejection: got %d, want 100000", savedChar.Money)
				}
				if _, err := depotRepo.FindByCharacterID(context.Background(), char.ID); !errors.Is(err, depot.ErrNotFound) {
					t.Errorf("depot modified on rejection: err = %v, want ErrNotFound", err)
				}
			})
		}
	})
}
