package store_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/collection"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

type mockInvRepo struct {
	inventories map[string]coreinventory.Inventory
}

func (m *mockInvRepo) FindByCharacterIDForUpdate(_ context.Context, charID string) (coreinventory.Inventory, error) {
	if m.inventories == nil {
		m.inventories = make(map[string]coreinventory.Inventory)
	}
	inv, ok := m.inventories[charID]
	if !ok {
		inv, _ = coreinventory.New(charID)
		m.inventories[charID] = inv
	}
	return inv, nil
}

func (m *mockInvRepo) Save(_ context.Context, inv coreinventory.Inventory) error {
	if m.inventories == nil {
		m.inventories = make(map[string]coreinventory.Inventory)
	}
	m.inventories[inv.CharacterID] = inv
	return nil
}

type mockCollectionRecorder struct {
	catalog coreitem.DefinitionProvider
	records []string
	calls   []collectionRecordCall
	err     error
}

type collectionRecordCall struct {
	CharacterID string
	ItemID      string
	ItemName    string
	Category    string
}

func (m *mockCollectionRecorder) RecordMonsterDefeat(context.Context, string, collection.DefeatedMonsterRecord) (bool, error) {
	return false, nil
}

func (m *mockCollectionRecorder) GetMonsterBook(context.Context, string) ([]collection.MonsterBookEntry, error) {
	return nil, nil
}

func (m *mockCollectionRecorder) GetMonsterBookCount(context.Context, string) (int, error) {
	return 0, nil
}

func (m *mockCollectionRecorder) GetItemCollection(context.Context, string, string) ([]collection.ItemCollectionEntry, error) {
	return nil, nil
}

func (m *mockCollectionRecorder) MarkCompleted(context.Context, string, collection.CompletionKind) (bool, error) {
	return false, nil
}

func (m *mockCollectionRecorder) IsCompleted(context.Context, string, collection.CompletionKind) (bool, error) {
	return false, nil
}

func (m *mockCollectionRecorder) RecordHeldItems(ctx context.Context, charID string, inv coreinventory.Inventory, fallbackNames ...map[string]string) ([]string, error) {
	var opts []collection.Option
	if m.catalog != nil {
		opts = append(opts, collection.WithItemDefinitionProvider(m.catalog))
	}
	svc, err := collection.NewService(m, 0, 0, opts...)
	if err != nil {
		return nil, err
	}
	return svc.RecordHeldItems(ctx, charID, inv, fallbackNames...)
}

func (m *mockCollectionRecorder) RecordItemDiscovered(_ context.Context, charID, itemID, itemName string, category coreitem.CollectionCategory) (bool, error) {
	m.records = append(m.records, fmt.Sprintf("%s:%s:%s", charID, itemID, category))
	m.calls = append(m.calls, collectionRecordCall{
		CharacterID: charID,
		ItemID:      itemID,
		ItemName:    itemName,
		Category:    string(category),
	})
	return m.err == nil, m.err
}

type mockHelperProvider struct {
	activeItemIDs []string
	err           error
}

func (m *mockHelperProvider) GetActiveHelperItemIDs(_ context.Context, _ time.Time) ([]string, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.activeItemIDs, nil
}

type mockHomeWallpaperRepo struct {
	wallpapers map[string]string
}

func (m *mockHomeWallpaperRepo) UpdateHomeWallpaper(_ context.Context, charID string, wallpaper string) error {
	if m.wallpapers == nil {
		m.wallpapers = make(map[string]string)
	}
	m.wallpapers[charID] = wallpaper
	return nil
}

// oracleCatalog is a mutable copy of the production item catalog.
func oracleCatalog(t *testing.T) *mockCatalog {
	t.Helper()
	catalog, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	items := make(map[string]coreitem.Definition)
	for _, def := range catalog.Definitions() {
		items[def.ID] = def
	}
	return &mockCatalog{items: items}
}

func TestAvailableCostumes_LegacyGatingParity(t *testing.T) {
	catalog := oracleCatalog(t)
	tests := []struct {
		name      string
		jobLevel  int
		wantCount int
		wantItems []int
		unwanted  []int
	}{
		{
			name:      "JobLevel 0 has 2 items (44..45)",
			jobLevel:  0,
			wantCount: 2,
			wantItems: []int{44, 45},
			unwanted:  []int{46, 56, 138, 141},
		},
		{
			name:      "JobLevel 1 has 3 items (44..46)",
			jobLevel:  1,
			wantCount: 3,
			wantItems: []int{44, 45, 46},
			unwanted:  []int{47, 56, 138},
		},
		{
			name:      "JobLevel 5 has 7 items (44..50)",
			jobLevel:  5,
			wantCount: 7,
			wantItems: []int{44, 45, 46, 47, 48, 49, 50},
			unwanted:  []int{51, 56, 138},
		},
		{
			name:      "JobLevel 10 has 12 items (44..55)",
			jobLevel:  10,
			wantCount: 12,
			wantItems: []int{44, 55},
			unwanted:  []int{56, 138},
		},
		{
			name:      "JobLevel 11 has all 13 base items (44..56)",
			jobLevel:  11,
			wantCount: 13,
			wantItems: []int{44, 56},
			unwanted:  []int{138, 141},
		},
		{
			name:      "JobLevel 15 has all 13 base items (not yet extended)",
			jobLevel:  15,
			wantCount: 13,
			wantItems: []int{44, 56},
			unwanted:  []int{138, 141},
		},
		{
			name:      "JobLevel 16 has 17 items (44..56 and 138..141)",
			jobLevel:  16,
			wantCount: 17,
			wantItems: []int{44, 56, 138, 139, 140, 141},
			unwanted:  []int{},
		},
		{
			name:      "JobLevel 50 has 17 items",
			jobLevel:  50,
			wantCount: 17,
			wantItems: []int{44, 56, 138, 141},
			unwanted:  []int{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := store.AvailableCostumes(catalog, tt.jobLevel)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != tt.wantCount {
				t.Fatalf("AvailableCostumes(%d) returned %d items, want %d", tt.jobLevel, len(got), tt.wantCount)
			}

			itemsMap := make(map[int]store.OracleItem)
			for _, it := range got {
				itemsMap[it.ItemNo] = it
			}

			for _, wantNo := range tt.wantItems {
				if _, ok := itemsMap[wantNo]; !ok {
					t.Errorf("expected item %d to be in available costumes for job_lv %d", wantNo, tt.jobLevel)
				}
			}

			for _, unwantedNo := range tt.unwanted {
				if _, ok := itemsMap[unwantedNo]; ok {
					t.Errorf("item %d should NOT be available for job_lv %d", unwantedNo, tt.jobLevel)
				}
			}
		})
	}
}

func TestOracleService_GetOracleStatus(t *testing.T) {
	ctx := context.Background()
	charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
	char := corecharacter.Character{
		ID:       "char-1",
		Name:     "勇者",
		JobLevel: 16,
		Money:    5000,
	}
	_ = charRepo.Save(ctx, char)

	costumeRepo := costume.NewMemoryCostumeRepository()
	wallpaperRepo := &mockHomeWallpaperRepo{}

	svc, err := store.NewService(
		newMockStoreRepo(),
		charRepo,
		&mockDepotRepo{depots: make(map[string]depot.Depot)},
		oracleCatalog(t),
		&mockTxProvider{},
		store.WithTransactionRunner(txtest.UnusedRunner{}),
		store.WithCostumeRepository(costumeRepo),
		store.WithHomeWallpaperRepository(wallpaperRepo),
	)
	if err != nil {
		t.Fatal(err)
	}

	status, err := svc.GetOracleStatus(ctx, "char-1")
	if err != nil {
		t.Fatalf("GetOracleStatus failed: %v", err)
	}

	if len(status.AvailableCostumes) != 17 {
		t.Errorf("expected 17 costumes for job_lv 16, got %d", len(status.AvailableCostumes))
	}
	if len(status.AvailableWallpapers) != 50 {
		t.Errorf("expected 50 wallpapers to be listed, got %d", len(status.AvailableWallpapers))
	}
	wallpaperPrices := make(map[string]int, len(status.AvailableWallpapers))
	for _, w := range status.AvailableWallpapers {
		wallpaperPrices[w.Name] = w.Price
	}
	expectedRestored := map[string]int{
		"stage26_3": 10000,
		"stage26_4": 10000,
		"map1":      3000,
		"map2":      4500,
		"map3":      5000,
		"map14":     10000,
	}
	for name, wantPrice := range expectedRestored {
		price, ok := wallpaperPrices[name]
		if !ok {
			t.Errorf("expected restored wallpaper %s to be listed", name)
		} else if price != wantPrice {
			t.Errorf("expected wallpaper %s price %d, got %d", name, wantPrice, price)
		}
	}
	if status.ActiveCostume != nil {
		t.Errorf("expected no active costume initially")
	}
}

type failingCostumeRepo struct {
	*costume.MemoryCostumeRepository
}

func (failingCostumeRepo) GetActiveCostume(context.Context, string) (*costume.ActiveCostume, error) {
	return nil, errors.New("costume store down")
}

func TestOracleService_GetOracleStatusPropagatesCostumeReadErrors(t *testing.T) {
	ctx := context.Background()
	charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
	_ = charRepo.Save(ctx, corecharacter.Character{ID: "char-1", JobLevel: 16})
	svc, err := store.NewService(newMockStoreRepo(), charRepo, &mockDepotRepo{depots: make(map[string]depot.Depot)},
		oracleCatalog(t), &mockTxProvider{},
		store.WithTransactionRunner(txtest.UnusedRunner{}),
		store.WithCostumeRepository(failingCostumeRepo{costume.NewMemoryCostumeRepository()}))
	if err != nil {
		t.Fatal(err)
	}
	if status, err := svc.GetOracleStatus(ctx, "char-1"); err == nil || status != nil {
		t.Fatalf("costume read failure hidden: %+v %v", status, err)
	}
}

func TestOracleService_GetOracleStatus_HelperScenarios(t *testing.T) {
	ctx := context.Background()
	charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
	char := corecharacter.Character{
		ID:       "char-1",
		Name:     "勇者",
		JobLevel: 16,
		Money:    5000,
	}
	_ = charRepo.Save(ctx, char)

	helper := &mockHelperProvider{}
	svc, err := store.NewService(
		newMockStoreRepo(),
		charRepo,
		&mockDepotRepo{depots: make(map[string]depot.Depot)},
		oracleCatalog(t),
		&mockTxProvider{},
		store.WithTransactionRunner(txtest.UnusedRunner{}),
		store.WithHelperProvider(helper),
	)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Helper read error fails catalog retrieval
	helperErr := errors.New("helper storage read failed")
	helper.err = helperErr
	status, err := svc.GetOracleStatus(ctx, "char-1")
	if !errors.Is(err, helperErr) {
		t.Fatalf("expected helper error %v, got: %v", helperErr, err)
	}
	if status != nil {
		t.Errorf("expected nil status on helper error, got %+v", status)
	}

	// 2. Empty helper requests returns full catalog
	helper.err = nil
	helper.activeItemIDs = []string{}
	status, err = svc.GetOracleStatus(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected error with empty helper requests: %v", err)
	}
	if len(status.AvailableCostumes) != 17 {
		t.Errorf("expected 17 costumes for empty helper requests, got %d", len(status.AvailableCostumes))
	}

	// 3. Target active helper item is excluded
	helper.activeItemIDs = []string{"item-045"}
	status, err = svc.GetOracleStatus(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected error with target helper item: %v", err)
	}
	if len(status.AvailableCostumes) != 16 {
		t.Errorf("expected 16 costumes when item-045 is active, got %d", len(status.AvailableCostumes))
	}
	for _, c := range status.AvailableCostumes {
		if c.ItemNo == 45 {
			t.Errorf("expected item 45 to be excluded from available costumes")
		}
	}

	// 4. Unrelated active helper item does not exclude oracle costumes
	helper.activeItemIDs = []string{"item-999"}
	status, err = svc.GetOracleStatus(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected error with unrelated helper item: %v", err)
	}
	if len(status.AvailableCostumes) != 17 {
		t.Errorf("expected 17 costumes for unrelated helper requests, got %d", len(status.AvailableCostumes))
	}
}

func TestOracleService_BuyCostumeItem(t *testing.T) {
	ctx := context.Background()
	charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
	char := corecharacter.Character{
		ID:       "char-1",
		Name:     "アリス",
		Gender:   "female",
		JobLevel: 5,
		Money:    1000,
	}
	_ = charRepo.Save(ctx, char)

	invRepo := &mockInvRepo{inventories: make(map[string]coreinventory.Inventory)}
	depotRepo := &mockDepotRepo{depots: make(map[string]depot.Depot)}
	catalog := oracleCatalog(t)
	collector := &mockCollectionRecorder{catalog: catalog}
	helper := &mockHelperProvider{activeItemIDs: []string{"item-045"}}

	tx := &mockTxProvider{}
	svc, err := store.NewService(
		newMockStoreRepo(),
		charRepo,
		depotRepo,
		catalog,
		tx,
		store.WithInventoryRepository(invRepo),
		store.WithTransactionRunner(txtest.NewEconomy(t, charRepo, invRepo, tx)),
		store.WithCollectionRecorder(collector),
		store.WithHelperProvider(helper),
	)
	if err != nil {
		t.Fatal(err)
	}

	// 0. Helper read error fails purchase and preserves wallet/inventory/depot/collection state
	helperErr := errors.New("helper quest storage read failure")
	helper.err = helperErr
	_, err = svc.BuyCostumeItem(ctx, "char-1", 44)
	if !errors.Is(err, helperErr) {
		t.Fatalf("expected helper error %v, got: %v", helperErr, err)
	}
	cAfterErr, _ := charRepo.FindByID(ctx, "char-1")
	if cAfterErr.Money != 1000 {
		t.Errorf("expected money to remain 1000, got %d", cAfterErr.Money)
	}
	invAfterErr, _ := invRepo.FindByCharacterIDForUpdate(ctx, "char-1")
	if len(invAfterErr.Items) != 0 {
		t.Errorf("expected inventory to remain empty, got %d items", len(invAfterErr.Items))
	}
	if len(depotRepo.depots) != 0 {
		t.Errorf("expected depot to remain empty, got %d depots", len(depotRepo.depots))
	}
	if len(collector.records) != 0 {
		t.Errorf("expected collection to remain empty, got %d records", len(collector.records))
	}
	helper.err = nil

	// 1. Gating error: Item 56 requires jobLevel > 10
	_, err = svc.BuyCostumeItem(ctx, "char-1", 56)
	if !errors.Is(err, store.ErrCostumeNotAvailable) {
		t.Fatalf("expected ErrCostumeNotAvailable, got: %v", err)
	}

	// 2. Helper exclusion: Item 45 is active in helper quest
	_, err = svc.BuyCostumeItem(ctx, "char-1", 45)
	if !errors.Is(err, store.ErrItemUnavailableInHelperQuest) {
		t.Fatalf("expected ErrItemUnavailableInHelperQuest, got: %v", err)
	}

	// 3. Insufficient funds
	charPoor := char
	charPoor.ID = "poor-1"
	charPoor.Money = 100
	_ = charRepo.Save(ctx, charPoor)
	_, err = svc.BuyCostumeItem(ctx, "poor-1", 44)
	if !errors.Is(err, store.ErrInsufficientFunds) {
		t.Fatalf("expected ErrInsufficientFunds, got: %v", err)
	}

	// 4. Success -> Delivered to inventory
	res, err := svc.BuyCostumeItem(ctx, "char-1", 44)
	if err != nil {
		t.Fatalf("BuyCostumeItem failed: %v", err)
	}
	if res.DeliveredTo != "inventory" || res.ItemName != "ピンクスカート" || res.Price != 300 || !slices.Equal(res.Registered, []string{"ピンクスカート"}) {
		t.Errorf("unexpected buy result: %+v", res)
	}

	// Verify money deducted and collection recorded
	updatedChar, _ := charRepo.FindByID(ctx, "char-1")
	if updatedChar.Money != 700 {
		t.Errorf("expected money 700, got %d", updatedChar.Money)
	}
	wantCall := collectionRecordCall{
		CharacterID: "char-1",
		ItemID:      "item-044",
		ItemName:    "ピンクスカート",
		Category:    "item",
	}
	if len(collector.calls) != 1 || collector.calls[0] != wantCall {
		t.Errorf("unexpected collection calls: %+v, want [%+v]", collector.calls, wantCall)
	}

	// 5. Occupied tool hand -> Overflow to depot without collection discovery
	collector.records = nil
	collector.calls = nil
	resOverflow, err := svc.BuyCostumeItem(ctx, "char-1", 44)
	if err != nil {
		t.Fatalf("BuyCostumeItem overflow failed: %v", err)
	}
	if resOverflow.DeliveredTo != "depot" {
		t.Errorf("expected delivered to depot, got %s", resOverflow.DeliveredTo)
	}
	if len(collector.calls) != 0 {
		t.Errorf("expected no collection calls on depot overflow, got %+v", collector.calls)
	}

	// Depot overflow does not consult collection recorder even if recorder would fail
	colErr := errors.New("oracle collection failure")
	collector.err = colErr
	if resOverflowWithErr, err := svc.BuyCostumeItem(ctx, "char-1", 44); err != nil {
		t.Fatalf("expected depot overflow to skip collection recorder, got %v", err)
	} else if resOverflowWithErr.DeliveredTo != "depot" {
		t.Errorf("expected delivered to depot, got %s", resOverflowWithErr.DeliveredTo)
	}
	if len(collector.calls) != 0 {
		t.Errorf("expected no collection calls on depot overflow, got %+v", collector.calls)
	}

	// 6. Collection error propagates when delivered to empty tool hand
	charErr := char
	charErr.ID = "char-err"
	charErr.Money = 1000
	_ = charRepo.Save(ctx, charErr)
	_, err = svc.BuyCostumeItem(ctx, "char-err", 44)
	if !errors.Is(err, colErr) {
		t.Fatalf("expected collection error %v, got %v", colErr, err)
	}
	collector.err = nil

	// Replenish money for subsequent helper scenarios
	char.Money = 1000
	_ = charRepo.Save(ctx, char)

	// 7. Unrelated active helper item allows purchase of item 45
	helper.activeItemIDs = []string{"item-999"}
	resUnrelated, err := svc.BuyCostumeItem(ctx, "char-1", 45)
	if err != nil {
		t.Fatalf("unexpected error when buying with unrelated helper item: %v", err)
	}
	if resUnrelated.ItemNo != 45 {
		t.Errorf("expected bought item 45, got %d", resUnrelated.ItemNo)
	}

	// 8. Empty helper items allows purchase
	helper.activeItemIDs = []string{}
	resEmpty, err := svc.BuyCostumeItem(ctx, "char-1", 45)
	if err != nil {
		t.Fatalf("unexpected error when buying with empty helper items: %v", err)
	}
	if resEmpty.ItemNo != 45 {
		t.Errorf("expected bought item 45, got %d", resEmpty.ItemNo)
	}
}

func TestOracleService_BuyCostumeItem_CollectionAddSemantics(t *testing.T) {
	ctx := context.Background()
	charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
	_ = charRepo.Save(ctx, corecharacter.Character{
		ID:       "char-held",
		Name:     "アリス",
		JobLevel: 5,
		Money:    2000,
	})
	_ = charRepo.Save(ctx, corecharacter.Character{
		ID:       "char-occupied",
		Name:     "ボブ",
		JobLevel: 5,
		Money:    2000,
	})

	catalog := oracleCatalog(t)
	maps.Copy(catalog.items, map[string]coreitem.Definition{
		"weapon-02": {ID: "weapon-02", Name: "どうのつるぎ", Slot: coreitem.SlotMainHand},
		"armor-01":  {ID: "armor-01", Name: "ぬののふく", Slot: coreitem.SlotBody},
		"item-071":  {ID: "item-071", Name: "天上の盾と兜", Slot: coreitem.SlotOffHand},
	})

	invRepo := &mockInvRepo{inventories: make(map[string]coreinventory.Inventory)}
	heldInv, _ := coreinventory.New("char-held")
	_ = heldInv.Add(coreitem.Instance{ID: "h-w", DefinitionID: "weapon-02", Quantity: 1})
	_ = heldInv.Add(coreitem.Instance{ID: "h-a", DefinitionID: "armor-01", Quantity: 1})
	invRepo.inventories["char-held"] = heldInv

	occupiedInv, _ := coreinventory.New("char-occupied")
	_ = occupiedInv.Add(coreitem.Instance{ID: "o-w", DefinitionID: "weapon-02", Quantity: 1})
	_ = occupiedInv.Add(coreitem.Instance{ID: "o-t", DefinitionID: "item-071", Quantity: 1})
	invRepo.inventories["char-occupied"] = occupiedInv

	depotRepo := &mockDepotRepo{depots: make(map[string]depot.Depot)}
	collector := &mockCollectionRecorder{catalog: catalog}
	tx := &mockTxProvider{}
	svc, err := store.NewService(
		newMockStoreRepo(),
		charRepo,
		depotRepo,
		catalog,
		tx,
		store.WithInventoryRepository(invRepo),
		store.WithTransactionRunner(txtest.NewEconomy(t, charRepo, invRepo, tx)),
		store.WithCollectionRecorder(collector),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Hand delivery runs add_collection for all held hand items (weapon, armor, and bought costume).
	resHand, err := svc.BuyCostumeItem(ctx, "char-held", 44)
	if err != nil {
		t.Fatalf("BuyCostumeItem hand delivery failed: %v", err)
	}
	if resHand.DeliveredTo != string(depot.DeliveredToInventory) {
		t.Fatalf("expected inventory delivery, got %s", resHand.DeliveredTo)
	}
	wantCalls := []collectionRecordCall{
		{CharacterID: "char-held", ItemID: "weapon-02", ItemName: "どうのつるぎ", Category: "weapon"},
		{CharacterID: "char-held", ItemID: "armor-01", ItemName: "ぬののふく", Category: "armor"},
		{CharacterID: "char-held", ItemID: "item-044", ItemName: "ピンクスカート", Category: "item"},
	}
	if len(collector.calls) != len(wantCalls) {
		t.Fatalf("collection calls = %+v, want %+v", collector.calls, wantCalls)
	}
	for i, want := range wantCalls {
		if collector.calls[i] != want {
			t.Errorf("call[%d] = %+v, want %+v", i, collector.calls[i], want)
		}
	}

	// Occupied tool hand routes to Depot and skips add_collection altogether.
	collector.calls = nil
	resDepot, err := svc.BuyCostumeItem(ctx, "char-occupied", 44)
	if err != nil {
		t.Fatalf("BuyCostumeItem depot delivery failed: %v", err)
	}
	if resDepot.DeliveredTo != string(depot.DeliveredToDepot) {
		t.Fatalf("expected depot delivery, got %s", resDepot.DeliveredTo)
	}
	if len(collector.calls) != 0 {
		t.Fatalf("expected no collection calls when tool hand is occupied, got %+v", collector.calls)
	}
	dep := depotRepo.depots["char-occupied"]
	if len(dep.Items) != 1 || dep.Items[0].DefinitionID != "item-044" {
		t.Fatalf("expected item-044 in depot, got %+v", dep.Items)
	}
}

func TestOracleService_BuyHomeWallpaper(t *testing.T) {
	ctx := context.Background()
	charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
	char := corecharacter.Character{
		ID:    "char-1",
		Name:  "ボブ",
		Money: 5000,
	}
	_ = charRepo.Save(ctx, char)

	wallpaperRepo := &mockHomeWallpaperRepo{}
	tx := &mockTxProvider{}
	svc, err := store.NewService(
		newMockStoreRepo(),
		charRepo,
		&mockDepotRepo{depots: make(map[string]depot.Depot)},
		oracleCatalog(t),
		tx,
		store.WithTransactionRunner(txtest.NewEconomy(t, charRepo, &mockInvRepo{}, tx)),
		store.WithHomeWallpaperRepository(wallpaperRepo),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Invalid wallpaper
	_, err = svc.BuyHomeWallpaper(ctx, "char-1", "invalid_wallpaper")
	if !errors.Is(err, store.ErrInvalidWallpaper) {
		t.Fatalf("expected ErrInvalidWallpaper, got: %v", err)
	}

	// Valid wallpaper: "goods" (2500 G)
	res, err := svc.BuyHomeWallpaper(ctx, "char-1", "goods")
	if err != nil {
		t.Fatalf("BuyHomeWallpaper failed: %v", err)
	}

	if res.Wallpaper != "goods.gif" {
		t.Errorf("expected goods.gif, got %s", res.Wallpaper)
	}

	// Check wallpaper updated in repo
	if wallpaperRepo.wallpapers["char-1"] != "goods.gif" {
		t.Errorf("expected home wallpaper goods.gif, got %s", wallpaperRepo.wallpapers["char-1"])
	}

	// Check money deducted (5000 - 2500 = 2500)
	updatedChar, _ := charRepo.FindByID(ctx, "char-1")
	if updatedChar.Money != 2500 {
		t.Errorf("expected 2500 G remaining, got %d", updatedChar.Money)
	}

	// Insufficient funds for expensive wallpaper: "stage20" (50,000 G)
	_, err = svc.BuyHomeWallpaper(ctx, "char-1", "stage20")
	if !errors.Is(err, store.ErrInsufficientFunds) {
		t.Errorf("expected ErrInsufficientFunds, got: %v", err)
	}
}

func TestOracleService_ApplyAndResetCostume(t *testing.T) {
	ctx := context.Background()

	// 1. Without costumeRepo (nil safe)
	svcNoRepo, err := store.NewService(nil, nil, nil, nil, &mockTxProvider{}, store.WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svcNoRepo.ApplyCostume(ctx, "char-1", "chr_012"); err != nil {
		t.Errorf("expected nil error on nil costumeRepo apply, got %v", err)
	}
	if err := svcNoRepo.ResetCostume(ctx, "char-1"); err != nil {
		t.Errorf("expected nil error on nil costumeRepo reset, got %v", err)
	}

	// 2. With costumeRepo — costume survives past midnight JST until reset
	charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{
		"char-1": {ID: "char-1", Name: "勇者", JobLevel: 16},
	}}
	costumeRepo := costume.NewMemoryCostumeRepository()
	now := time.Date(2026, 11, 28, 14, 59, 0, 0, time.UTC) // 23:59 JST
	svcWithRepo, err := store.NewService(
		newMockStoreRepo(),
		charRepo,
		&mockDepotRepo{depots: make(map[string]depot.Depot)},
		oracleCatalog(t),
		&mockTxProvider{},
		store.WithTransactionRunner(txtest.UnusedRunner{}),
		store.WithCostumeRepository(costumeRepo),
		store.WithNowFunc(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = svcWithRepo.ApplyCostume(ctx, "char-1", "chr_012")
	if err != nil {
		t.Fatalf("ApplyCostume failed: %v", err)
	}

	// Advance past midnight JST (and across multiple days) without sleeping or changing job.
	now = now.Add(25 * time.Hour)
	status, err := svcWithRepo.GetOracleStatus(ctx, "char-1")
	if err != nil {
		t.Fatalf("GetOracleStatus failed: %v", err)
	}
	if status.ActiveCostume == nil || status.ActiveCostume.Icon != "chr_012" {
		t.Fatalf("expected the active costume to survive midnight JST, got %+v", status.ActiveCostume)
	}

	// Test ResetCostume
	if err := svcWithRepo.ResetCostume(ctx, "char-1"); err != nil {
		t.Fatalf("ResetCostume failed: %v", err)
	}
	got, _ := costumeRepo.GetActiveCostume(ctx, "char-1")
	if got != nil {
		t.Errorf("expected costume cleared after reset, got %+v", got)
	}
}

func TestOracleService_ResetCostumeWithClaim(t *testing.T) {
	ctx := context.Background()

	// 1. Without timer: refuses unsafe deletion
	costumeRepo := costume.NewMemoryCostumeRepository()
	svcNoTimer, err := store.NewService(nil, nil, nil, nil, &mockTxProvider{}, store.WithTransactionRunner(txtest.UnusedRunner{}), store.WithCostumeRepository(costumeRepo))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = svcNoTimer.ApplyCostume(ctx, "char-1", "icon")
	reset, err := svcNoTimer.ResetCostumeWithClaim(ctx, "char-1", "waking", "any-token")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reset {
		t.Errorf("expected ResetCostumeWithClaim to return false when timer is nil")
	}
	active, _ := costumeRepo.GetActiveCostume(ctx, "char-1")
	if active == nil || active.Icon != "icon" {
		t.Fatalf("costume should not be deleted when timer is nil")
	}

	// 2. With timer: token mismatch preserves costume in MemoryCostumeRepository
	tm := timertest.NewMemoryService()
	svcWithTimer, err := store.NewService(nil, nil, nil, nil, &mockTxProvider{}, store.WithTransactionRunner(txtest.UnusedRunner{}), store.WithCostumeRepository(costumeRepo), store.WithTimer(tm))
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := tm.TryLockWithToken(ctx, "waking", "char-1", "valid-token", time.Hour)
	if err != nil || !claimed {
		t.Fatalf("failed to setup claim: %v", err)
	}

	reset, err = svcWithTimer.ResetCostumeWithClaim(ctx, "char-1", "waking", "wrong-token")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reset {
		t.Errorf("expected ResetCostumeWithClaim to return false on token mismatch")
	}
	active, _ = costumeRepo.GetActiveCostume(ctx, "char-1")
	if active == nil || active.Icon != "icon" {
		t.Fatalf("costume should NOT be cleared on token mismatch")
	}

	// 3. With timer: matching token clears costume from MemoryCostumeRepository
	reset, err = svcWithTimer.ResetCostumeWithClaim(ctx, "char-1", "waking", "valid-token")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reset {
		t.Errorf("expected ResetCostumeWithClaim to return true on matching token")
	}
	active, _ = costumeRepo.GetActiveCostume(ctx, "char-1")
	if active != nil {
		t.Fatalf("costume should be cleared from MemoryCostumeRepository after verified claim reset")
	}

	// 4. Without costumeRepo, with timer: verifies claim via ExecuteWithClaim
	svcNoCostumeRepo, err := store.NewService(nil, nil, nil, nil, &mockTxProvider{}, store.WithTransactionRunner(txtest.UnusedRunner{}), store.WithTimer(tm))
	if err != nil {
		t.Fatal(err)
	}
	reset, err = svcNoCostumeRepo.ResetCostumeWithClaim(ctx, "char-1", "waking", "wrong-token")
	if err != nil || reset {
		t.Fatalf("expected (false, nil) on token mismatch without costumeRepo, got (%v, %v)", reset, err)
	}
	reset, err = svcNoCostumeRepo.ResetCostumeWithClaim(ctx, "char-1", "waking", "valid-token")
	if err != nil || !reset {
		t.Fatalf("expected (true, nil) on matching token without costumeRepo, got (%v, %v)", reset, err)
	}
}

func TestOracleService_ResetCostumeWithClaim_PauseAfterOwnershipVerification(t *testing.T) {
	ctx := context.Background()

	t.Run("memory", func(t *testing.T) {
		tm := timertest.NewMemoryService()
		costumeRepo := costume.NewMemoryCostumeRepository()
		svc, err := store.NewService(nil, nil, nil, nil, &mockTxProvider{}, store.WithTransactionRunner(txtest.UnusedRunner{}), store.WithCostumeRepository(costumeRepo), store.WithTimer(tm))
		if err != nil {
			t.Fatal(err)
		}

		// 1. Initial costume
		_, _ = svc.ApplyCostume(ctx, "c1", "icon")

		// 2. Setup claim
		const oldToken = "old-token-123"
		const successorToken = "successor-token-456"
		claimed, err := tm.TryLockWithToken(ctx, "waking", "c1", oldToken, time.Hour)
		if err != nil || !claimed {
			t.Fatalf("failed to claim waking lock: %v", err)
		}

		// Wrap claim executor with pause hook to pause processing before atomic execution
		hookEntered := make(chan struct{})
		releaseHook := make(chan struct{})

		costumeRepo.SetClaimExecutor(func(chkCtx context.Context, category, targetID, token string, action func() error) (bool, error) {
			// Stop processing before atomic execution
			close(hookEntered)
			<-releaseHook
			// Delegate directly to production ExecuteWithClaim without test-side re-verification
			return tm.ExecuteWithClaim(chkCtx, category, targetID, token, action)
		})

		done := make(chan struct {
			reset bool
			err   error
		}, 1)

		go func() {
			reset, err := svc.ResetCostumeWithClaim(ctx, "c1", "waking", oldToken)
			done <- struct {
				reset bool
				err   error
			}{reset, err}
		}()

		select {
		case <-hookEntered:
		case <-time.After(5 * time.Second):
			t.Fatal("hook never entered")
		}

		// 3. While paused: claim expires, successor takes over, completes, and registers new costume!
		_ = tm.ReleaseLock(ctx, "waking", "c1")
		claimed, err = tm.TryLockWithToken(ctx, "waking", "c1", successorToken, time.Hour)
		if err != nil || !claimed {
			t.Fatalf("successor failed to take lock: %v", err)
		}
		// Successor registers new costume
		_ = costumeRepo.SaveActiveCostume(ctx, costume.ActiveCostume{
			CharacterID: "c1",
			Icon:        "new",
		})

		// 4. Old Wake resumes
		close(releaseHook)

		res := <-done
		if res.reset {
			t.Errorf("expected ResetCostumeWithClaim to return false after claim lost during pause")
		}

		// 5. Verification: The new costume MUST remain intact!
		active, err := costumeRepo.GetActiveCostume(ctx, "c1")
		if err != nil {
			t.Fatalf("GetActiveCostume failed: %v", err)
		}
		if active == nil || active.Icon != "new" {
			t.Fatalf("expected successor's new costume to be preserved, got: %+v", active)
		}
	})

	t.Run("valkey_no_double_deletion", func(t *testing.T) {
		var delCalls, evalCalls int
		mock := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
			cs := cmd.Commands()
			if len(cs) >= 1 && cs[0] == "DEL" {
				delCalls++
				return valkeytest.MakeOKResult()
			}
			if len(cs) >= 1 && (cs[0] == "EVAL" || cs[0] == "EVALSHA") {
				evalCalls++
				return valkeytest.MakeIntResult(1) // Lua script succeeds
			}
			return valkeytest.MakeOKResult()
		}))

		valkeyRepo := costume.NewValkeyCostumeRepository(mock)
		tm := timer.NewService(mock)
		svc, err := store.NewService(nil, nil, nil, nil, &mockTxProvider{}, store.WithTransactionRunner(txtest.UnusedRunner{}), store.WithCostumeRepository(valkeyRepo), store.WithTimer(tm))
		if err != nil {
			t.Fatal(err)
		}

		reset, err := svc.ResetCostumeWithClaim(ctx, "c1", "waking", "token-valkey")
		if err != nil || !reset {
			t.Fatalf("ResetCostumeWithClaim failed: reset=%v, err=%v", reset, err)
		}

		// Ensure NO separate unconditional DEL command or second Lua call was sent to Valkey (only one atomic Lua script ran)
		if delCalls != 0 {
			t.Fatalf("expected 0 separate DEL calls to Valkey (atomic Lua only), got %d DEL calls", delCalls)
		}
		if evalCalls != 1 {
			t.Fatalf("expected 1 atomic Lua call to Valkey, got %d", evalCalls)
		}
	})
}

func TestOracleService_BuyHomeWallpaper_RestoredChoices(t *testing.T) {
	cases := []struct {
		key       string
		wantPrice int
	}{
		{"stage26_3", 10000},
		{"stage26_4", 10000},
		{"map1", 3000},
		{"map2", 4500},
		{"map3", 5000},
		{"map14", 10000},
	}

	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			ctx := context.Background()
			charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
			char := corecharacter.Character{
				ID:    "char-1",
				Name:  "ボブ",
				Money: tc.wantPrice + 1000,
			}
			_ = charRepo.Save(ctx, char)

			wallpaperRepo := &mockHomeWallpaperRepo{}
			tx := &mockTxProvider{}
			svc, err := store.NewService(
				newMockStoreRepo(),
				charRepo,
				&mockDepotRepo{depots: make(map[string]depot.Depot)},
				oracleCatalog(t),
				tx,
				store.WithTransactionRunner(txtest.NewEconomy(t, charRepo, &mockInvRepo{}, tx)),
				store.WithHomeWallpaperRepository(wallpaperRepo),
			)
			if err != nil {
				t.Fatal(err)
			}

			// 1. Successful purchase
			res, err := svc.BuyHomeWallpaper(ctx, "char-1", tc.key)
			if err != nil {
				t.Fatalf("BuyHomeWallpaper(%s) failed: %v", tc.key, err)
			}
			expectedFile := tc.key + ".gif"
			if res.Wallpaper != expectedFile {
				t.Errorf("expected %s, got %s", expectedFile, res.Wallpaper)
			}
			if wallpaperRepo.wallpapers["char-1"] != expectedFile {
				t.Errorf("expected home wallpaper %s, got %s", expectedFile, wallpaperRepo.wallpapers["char-1"])
			}
			char, _ = charRepo.FindByID(ctx, "char-1")
			if char.Money != 1000 {
				t.Errorf("expected 1000 G remaining, got %d", char.Money)
			}

			// 2. Insufficient funds
			char.Money = tc.wantPrice - 1
			_ = charRepo.Save(ctx, char)
			_, err = svc.BuyHomeWallpaper(ctx, "char-1", tc.key)
			if !errors.Is(err, store.ErrInsufficientFunds) {
				t.Errorf("expected ErrInsufficientFunds, got: %v", err)
			}
			char, _ = charRepo.FindByID(ctx, "char-1")
			if char.Money != tc.wantPrice-1 {
				t.Errorf("money should be unchanged, got %d", char.Money)
			}
			if wallpaperRepo.wallpapers["char-1"] != expectedFile {
				t.Errorf("home wallpaper should be unchanged, got %s", wallpaperRepo.wallpapers["char-1"])
			}
		})
	}

	t.Run("invalid_key_rejected", func(t *testing.T) {
		ctx := context.Background()
		charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
		char := corecharacter.Character{
			ID:    "char-1",
			Name:  "ボブ",
			Money: 50000,
		}
		_ = charRepo.Save(ctx, char)

		wallpaperRepo := &mockHomeWallpaperRepo{}
		tx := &mockTxProvider{}
		svc, err := store.NewService(
			newMockStoreRepo(),
			charRepo,
			&mockDepotRepo{depots: make(map[string]depot.Depot)},
			oracleCatalog(t),
			tx,
			store.WithTransactionRunner(txtest.NewEconomy(t, charRepo, &mockInvRepo{}, tx)),
			store.WithHomeWallpaperRepository(wallpaperRepo),
		)
		if err != nil {
			t.Fatal(err)
		}

		for _, name := range []string{"invalid_key", "farm.gif", " farm "} {
			if _, err := svc.BuyHomeWallpaper(ctx, "char-1", name); !errors.Is(err, store.ErrInvalidWallpaper) {
				t.Errorf("%q: expected ErrInvalidWallpaper, got: %v", name, err)
			}
		}
		char, _ = charRepo.FindByID(ctx, "char-1")
		if char.Money != 50000 {
			t.Errorf("money should be unchanged, got %d", char.Money)
		}
		if _, ok := wallpaperRepo.wallpapers["char-1"]; ok {
			t.Errorf("home wallpaper should not be set")
		}
	})
}

// Every costume on sale is an item that changes the wearer's appearance.
func TestOracleCostumesAreWearableItems(t *testing.T) {
	catalog := oracleCatalog(t)
	costumes, err := store.AvailableCostumes(catalog, 99)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range costumes {
		def := catalog.items[fmt.Sprintf("item-%03d", c.ItemNo)]
		if c.Price <= 0 || def.Appearance == "" && c.ItemNo != 141 { // 141 draws its appearance on use
			t.Errorf("item %d is not a priced costume: %+v %+v", c.ItemNo, c, def)
		}
	}
	delete(catalog.items, "item-044")
	if _, err := store.AvailableCostumes(catalog, 0); !errors.Is(err, coreitem.ErrDefinitionNotFound) {
		t.Errorf("missing costume item: got %v", err)
	}
}

func TestOracleService_RequiresTransactionRunnerAndExactBalance(t *testing.T) {
	ctx := context.Background()
	catalog := oracleCatalog(t)

	// Nil txProvider or nil txRunner fails fast at construction.
	if _, err := store.NewService(newMockStoreRepo(), &mockCharRepo{}, &mockDepotRepo{}, catalog, nil, store.WithTransactionRunner(txtest.UnusedRunner{})); err == nil {
		t.Fatal("NewService without txProvider succeeded, want error")
	}
	if _, err := store.NewService(newMockStoreRepo(), &mockCharRepo{}, &mockDepotRepo{}, catalog, &mockTxProvider{}); err == nil {
		t.Fatal("NewService without txRunner succeeded, want error")
	}

	// Exact balance vs overdraft for BuyCostumeItem (item-044 = 300 G) and BuyHomeWallpaper (goods = 2500 G).
	charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{
		"hero": {ID: "hero", Name: "Hero", JobLevel: 5, Money: 299},
	}}
	invRepo := &mockInvRepo{}
	depotRepo := &mockDepotRepo{depots: map[string]depot.Depot{}}
	wpRepo := &mockHomeWallpaperRepo{}
	tx := &mockTxProvider{}
	svc, err := store.NewService(
		newMockStoreRepo(), charRepo, depotRepo, catalog, tx,
		store.WithInventoryRepository(invRepo),
		store.WithTransactionRunner(txtest.NewEconomy(t, charRepo, invRepo, tx)),
		store.WithHomeWallpaperRepository(wpRepo),
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.BuyCostumeItem(ctx, "hero", 44); !errors.Is(err, store.ErrInsufficientFunds) {
		t.Fatalf("overdraft BuyCostumeItem = %v, want ErrInsufficientFunds", err)
	}
	c := charRepo.chars["hero"]
	c.Money = 300
	charRepo.chars["hero"] = c
	if _, err := svc.BuyCostumeItem(ctx, "hero", 44); err != nil {
		t.Fatalf("exact-balance BuyCostumeItem failed: %v", err)
	}
	if charRepo.chars["hero"].Money != 0 {
		t.Fatalf("remaining gold after exact-balance costume = %d, want 0", charRepo.chars["hero"].Money)
	}

	c = charRepo.chars["hero"]
	c.Money = 2499
	charRepo.chars["hero"] = c
	if _, err := svc.BuyHomeWallpaper(ctx, "hero", "goods"); !errors.Is(err, store.ErrInsufficientFunds) {
		t.Fatalf("overdraft BuyHomeWallpaper = %v, want ErrInsufficientFunds", err)
	}
	c.Money = 2500
	charRepo.chars["hero"] = c
	if _, err := svc.BuyHomeWallpaper(ctx, "hero", "goods"); err != nil {
		t.Fatalf("exact-balance BuyHomeWallpaper failed: %v", err)
	}
	if charRepo.chars["hero"].Money != 0 {
		t.Fatalf("remaining gold after exact-balance home wallpaper = %d, want 0", charRepo.chars["hero"].Money)
	}
}
