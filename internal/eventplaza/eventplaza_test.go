package eventplaza

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/id"
)

type mockClock struct {
	now time.Time
}

func (m *mockClock) Now() time.Time {
	return m.now
}

func TestNewServiceRequiresDependencies(t *testing.T) {
	tracker := newTestTracker(t, newMockSortedSetStore().Client())
	chars, invs, tx := newMemoryCharacterRepo(), newMemoryInventoryRepo(), WithTransactionProvider(noopTxProvider{})
	if _, err := NewService(tracker, noVisitors, chars, invs, withStubs, tx); err != nil {
		t.Fatal(err)
	}
	for name, build := range map[string]func() (*Service, error){
		"presence":    func() (*Service, error) { return NewService(nil, noVisitors, chars, invs, withStubs, tx) },
		"visitors":    func() (*Service, error) { return NewService(tracker, nil, chars, invs, withStubs, tx) },
		"characters":  func() (*Service, error) { return NewService(tracker, noVisitors, nil, invs, withStubs, tx) },
		"inventories": func() (*Service, error) { return NewService(tracker, noVisitors, chars, nil, withStubs, tx) },
		"depots": func() (*Service, error) {
			return NewService(tracker, noVisitors, chars, invs, withStubs, tx, WithDepotRepository(nil))
		},
	} {
		if _, err := build(); !errors.Is(err, ErrNilDependency) {
			t.Errorf("without %s: err = %v, want %v", name, err, ErrNilDependency)
		}
	}
	if _, err := NewValkeyPresenceTracker(nil); !errors.Is(err, ErrNilDependency) {
		t.Errorf("tracker without client: err = %v, want %v", err, ErrNilDependency)
	}
}

type memoryCharacterRepo struct {
	mu         sync.Mutex
	characters map[string]corecharacter.Character
}

func newMemoryCharacterRepo() *memoryCharacterRepo {
	return &memoryCharacterRepo{
		characters: make(map[string]corecharacter.Character),
	}
}

func (m *memoryCharacterRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.characters[id]
	if !ok {
		return corecharacter.Character{}, errors.New("character not found")
	}
	return c, nil
}

func (m *memoryCharacterRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *memoryCharacterRepo) Update(ctx context.Context, value corecharacter.Character) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.characters[value.ID] = value
	return nil
}

type memoryInventoryRepo struct {
	mu          sync.Mutex
	inventories map[string]coreinventory.Inventory
}

func newMemoryInventoryRepo() *memoryInventoryRepo {
	return &memoryInventoryRepo{
		inventories: make(map[string]coreinventory.Inventory),
	}
}

func (m *memoryInventoryRepo) FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.inventories[characterID]
	if !ok {
		inv, _ = coreinventory.New(characterID)
	}
	return inv, nil
}

func (m *memoryInventoryRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *memoryInventoryRepo) Save(ctx context.Context, value coreinventory.Inventory) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inventories[value.CharacterID] = value
	return nil
}

type memoryDepotRepo struct {
	mu     sync.Mutex
	depots map[string]depot.Depot
}

func newMemoryDepotRepo() *memoryDepotRepo {
	return &memoryDepotRepo{
		depots: make(map[string]depot.Depot),
	}
}

func (m *memoryDepotRepo) FindByCharacterID(ctx context.Context, characterID string) (depot.Depot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.depots[characterID]
	if !ok {
		return depot.Depot{}, depot.ErrNotFound
	}
	return d, nil
}

func (m *memoryDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *memoryDepotRepo) Save(ctx context.Context, value depot.Depot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.depots[value.CharacterID] = value
	return nil
}

type mockHelperProvider struct {
	activeIDs []string
}

func (m *mockHelperProvider) GetActiveHelperItemIDs(ctx context.Context, now time.Time) ([]string, error) {
	return m.activeIDs, nil
}

type mockCollectionRecorder struct {
	mu       sync.Mutex
	recorded []string
	calls    []string
	err      error
}

func (m *mockCollectionRecorder) RecordHeldItems(_ context.Context, _ string, inv coreinventory.Inventory, _ ...map[string]string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	var added []string
	for _, held := range inv.Items {
		added = append(added, held.DefinitionID)
		m.recorded = append(m.recorded, held.DefinitionID)
		m.calls = append(m.calls, held.DefinitionID)
	}
	return added, nil
}

func TestCatalogLoading_ParityWithLegacyCGI(t *testing.T) {
	catalog, err := LoadDefaultBazaarCatalog()
	if err != nil {
		t.Fatalf("unexpected error loading catalog: %v", err)
	}
	if len(catalog) != 26 {
		t.Fatalf("expected exactly 26 items in authentic bazaar catalog, got %d", len(catalog))
	}

	items, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range catalog {
		if def, err := items.FindByID(it.ItemID); err != nil || def.Name != it.Name {
			t.Errorf("bazaar %s is named %q, catalog %q (err: %v)", it.ItemID, it.Name, def.Name, err)
		}
	}

	tier1Items := map[string]int{
		"item-072": 2400, // 800 * 3
		"item-081": 3600, // 1200 * 3
		"item-082": 4800, // 1600 * 3
		"item-083": 5100, // 1700 * 3
		"item-084": 2100, // 700 * 3
		"item-086": 3000, // 1000 * 3
	}

	tier2Items := map[string]int{
		"item-073": 3000,  // 1000 * 3
		"item-074": 3600,  // 1200 * 3
		"item-077": 15000, // 5000 * 3
		"item-005": 15000, // 5000 * 3
		"item-075": 4500,  // 1500 * 3
		"item-085": 10800, // 3600 * 3
	}

	tier3Items := map[string]int{
		"item-090": 600,   // 200 * 3
		"item-091": 600,   // 200 * 3
		"item-092": 540,   // 180 * 3
		"item-093": 450,   // 150 * 3
		"item-094": 600,   // 200 * 3
		"item-095": 600,   // 200 * 3
		"item-096": 540,   // 180 * 3
		"item-097": 540,   // 180 * 3
		"item-098": 450,   // 150 * 3
		"item-099": 600,   // 200 * 3
		"item-100": 600,   // 200 * 3
		"item-108": 60000, // 20000 * 3
		"item-142": 450,   // 150 * 3
		"item-217": 1500,  // 500 * 3
	}

	for _, it := range catalog {
		switch it.Tier {
		case 1:
			expectedPrice, exists := tier1Items[it.ItemID]
			if !exists {
				t.Errorf("unexpected tier 1 item: %s", it.ItemID)
			} else if it.Price != expectedPrice {
				t.Errorf("item %s expected price %d, got %d", it.ItemID, expectedPrice, it.Price)
			}
		case 2:
			expectedPrice, exists := tier2Items[it.ItemID]
			if !exists {
				t.Errorf("unexpected tier 2 item: %s", it.ItemID)
			} else if it.Price != expectedPrice {
				t.Errorf("item %s expected price %d, got %d", it.ItemID, expectedPrice, it.Price)
			}
		case 3:
			expectedPrice, exists := tier3Items[it.ItemID]
			if !exists {
				t.Errorf("unexpected tier 3 item: %s", it.ItemID)
			} else if it.Price != expectedPrice {
				t.Errorf("item %s expected price %d, got %d", it.ItemID, expectedPrice, it.Price)
			}
		default:
			t.Errorf("unexpected tier %d for item %s", it.Tier, it.ItemID)
		}
	}
}

func TestGoodsExcludeHelperQuestItems(t *testing.T) {
	ctx := context.Background()
	helper := &mockHelperProvider{activeIDs: []string{"item-081"}}
	svc, err := NewService(newTestTracker(t, newMockSortedSetStore().Client()),
		func(context.Context) (int, error) { return Tier1Threshold, nil },
		newMemoryCharacterRepo(), newMemoryInventoryRepo(), withStubs, WithHelperProvider(helper), WithTransactionProvider(noopTxProvider{}))
	if err != nil {
		t.Fatal(err)
	}
	plaza, err := svc.Observe(ctx)
	if err != nil || len(plaza.Goods) != 5 {
		t.Fatalf("goods = %+v, %v; want the 5 unrequested ones", plaza.Goods, err)
	}
	for _, item := range plaza.Goods {
		if item.ItemID == "item-081" {
			t.Fatal("requested item is on sale")
		}
	}
}

func TestPurchaseBazaarItem_InventoryAndDepotRouting(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 9, 13, 12, 0, 0, 0, time.UTC)
	clock := &mockClock{now: now}

	tracker := newTestTracker(t, newMockSortedSetStore().Client())

	charRepo := newMemoryCharacterRepo()
	invRepo := newMemoryInventoryRepo()
	depotRepo := newMemoryDepotRepo()
	helperMock := &mockHelperProvider{}
	recorderMock := &mockCollectionRecorder{}

	charID := id.New()
	char, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	char.ID = charID
	char.PlayerID = "player-1"
	char.Money = 50000
	char.JobLevel = 5
	charRepo.characters[charID] = char

	visitorCount := Tier1Threshold
	svc, err := NewService(
		tracker, func(context.Context) (int, error) { return visitorCount, nil }, charRepo, invRepo, withStubs,
		WithClock(clock),
		WithDepotRepository(depotRepo),
		WithHelperProvider(helperMock),
		WithCollectionRecorder(recorderMock),
		WithTransactionProvider(noopTxProvider{}),
	)
	if err != nil {
		t.Fatalf("failed to init service: %v", err)
	}

	// 1. Purchase Tier 1 item with empty consumable slot & quantity 1 -> Delivered to Inventory
	// item-072 (身代わり人形, price 2400)
	res, err := svc.PurchaseBazaarItem(ctx, charID, "item-072")
	if err != nil {
		t.Fatalf("purchase item-072 failed: %v", err)
	}
	if res.RemainingGold != 47600 {
		t.Errorf("expected remaining gold 47600, got %d", res.RemainingGold)
	}
	if res.TransferredToDepot {
		t.Errorf("expected transferred to depot = false")
	}

	inv, _ := invRepo.FindByCharacterID(ctx, charID)
	if len(inv.Items) != 1 || inv.Items[0].DefinitionID != "item-072" {
		t.Fatalf("expected item-072 in inventory, got %+v", inv.Items)
	}

	if len(recorderMock.calls) != 1 || recorderMock.calls[0] != "item-072" {
		t.Errorf("expected item-072 recorded, got %+v", recorderMock.calls)
	}
	if !slices.Equal(res.Registered, []string{"item-072"}) {
		t.Errorf("registered = %v", res.Registered)
	}

	// 2. Second purchase while consumable slot is now occupied -> Delivered to Depot (must NOT record collection)
	// item-081 (魔法の粉, price 3600)
	res, err = svc.PurchaseBazaarItem(ctx, charID, "item-081")
	if err != nil {
		t.Fatalf("purchase item-081 failed: %v", err)
	}
	if res.RemainingGold != 44000 {
		t.Errorf("expected remaining gold 44000, got %d", res.RemainingGold)
	}
	if !res.TransferredToDepot {
		t.Errorf("expected transferred to depot = true when inventory slot occupied")
	}
	if len(recorderMock.calls) != 1 {
		t.Errorf("expected Depot delivery not to record collection, got %+v", recorderMock.calls)
	}

	dep, err := depotRepo.FindByCharacterID(ctx, charID)
	if err != nil {
		t.Fatalf("failed to find depot: %v", err)
	}
	if len(dep.Items) != 1 || dep.Items[0].DefinitionID != "item-081" {
		t.Errorf("expected item-081 in depot, got %+v", dep.Items)
	}

	// 3. Purchase item active in helper quest -> ErrItemUnavailable
	helperMock.activeIDs = []string{"item-084"}
	_, err = svc.PurchaseBazaarItem(ctx, charID, "item-084")
	if !errors.Is(err, ErrItemUnavailable) {
		t.Errorf("expected ErrItemUnavailable, got %v", err)
	}

	// 4. Purchase Tier 2 item while plaza is only at Tier 1 -> ErrItemUnavailable
	_, err = svc.PurchaseBazaarItem(ctx, charID, "item-005")
	if !errors.Is(err, ErrItemUnavailable) {
		t.Errorf("expected ErrItemUnavailable, got %v", err)
	}

	visitorCount = 0
	if _, err = svc.PurchaseBazaarItem(ctx, charID, "item-072"); !errors.Is(err, ErrMerchantNotPresent) {
		t.Errorf("expected ErrMerchantNotPresent, got %v", err)
	}
	visitorCount = Tier1Threshold

	// 5. Insufficient funds
	char.Money = 100
	_ = charRepo.Update(ctx, char)
	_, err = svc.PurchaseBazaarItem(ctx, charID, "item-086")
	if !errors.Is(err, ErrInsufficientGold) {
		t.Errorf("expected ErrInsufficientGold, got %v", err)
	}

	// 6. Full depot still receives the purchase (event.cgi:94, send_item)
	char.Money = 50000
	_ = charRepo.Update(ctx, char)
	// Fill depot to max capacity for char's job level
	fullDepot, _ := depot.NewDepotWithCapacity(charID, char.JobLevel, 0, char.OverDepot)
	fullDepot.RefreshCapacity(char.JobLevel, char.OverDepot)
	for i := 0; i < fullDepot.Capacity; i++ {
		dummyInst, _ := coreitem.NewInstance(fmt.Sprintf("item-dummy-%d", i), 1)
		_ = fullDepot.AddItem(dummyInst)
	}
	_ = depotRepo.Save(ctx, fullDepot)

	if _, err = svc.PurchaseBazaarItem(ctx, charID, "item-082"); err != nil {
		t.Errorf("purchase into full depot: %v", err)
	}
	if got, _ := depotRepo.FindByCharacterIDForUpdate(ctx, charID); len(got.Items) != fullDepot.Capacity+1 {
		t.Errorf("expected %d slots, got %d", fullDepot.Capacity+1, len(got.Items))
	}

	// 7. Collection error propagation (inventory delivery)
	emptyCharID := id.New()
	emptyChar, _ := corecharacter.NewWithOptions("EmptHero", "job-01", "m", nil)
	emptyChar.ID = emptyCharID
	emptyChar.PlayerID = "player-empty"
	emptyChar.Money = 50000
	charRepo.characters[emptyCharID] = emptyChar

	colErr := errors.New("bazaar collection error")
	recorderMock.err = colErr

	_, err = svc.PurchaseBazaarItem(ctx, emptyCharID, "item-072")
	if !errors.Is(err, colErr) {
		t.Errorf("expected collection error %v on inventory delivery, got %v", colErr, err)
	}

	// 8. Depot delivery (occupied hand) skips collection recorder (event.cgi:94)
	invOcc, _ := coreinventory.New(emptyCharID)
	dummyItem, _ := coreitem.NewInstance("item-dummy", 1)
	_ = invOcc.Add(dummyItem)
	_ = invRepo.Save(ctx, invOcc)

	emptyDepot, _ := depot.NewDepotWithCapacity(emptyCharID, emptyChar.JobLevel, 0, emptyChar.OverDepot)
	_ = depotRepo.Save(ctx, emptyDepot)

	if res, err = svc.PurchaseBazaarItem(ctx, emptyCharID, "item-072"); err != nil || !res.TransferredToDepot {
		t.Errorf("expected occupied-hand depot delivery to succeed without calling recorder, got res=%+v err=%v", res, err)
	}

	recorderMock.err = nil
}

func TestPurchaseBazaarItem_RecordsAccessoryID(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 9, 13, 12, 0, 0, 0, time.UTC)
	clock := &mockClock{now: now}

	tracker := newTestTracker(t, newMockSortedSetStore().Client())

	charRepo := newMemoryCharacterRepo()
	invRepo := newMemoryInventoryRepo()
	depotRepo := newMemoryDepotRepo()
	recorder := &mockCollectionRecorder{}

	charID := id.New()
	char, _ := corecharacter.NewWithOptions("Tier3Hero", "job-01", "m", nil)
	char.ID = charID
	char.PlayerID = "player-t3"
	char.Money = 50000
	charRepo.characters[charID] = char

	svc, err := NewService(
		tracker, func(context.Context) (int, error) { return Tier3Threshold, nil }, charRepo, invRepo, withStubs,
		WithClock(clock),
		WithDepotRepository(depotRepo),
		WithCollectionRecorder(recorder),
		WithTransactionProvider(noopTxProvider{}),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	res, err := svc.PurchaseBazaarItem(ctx, charID, "item-090")
	if err != nil {
		t.Fatalf("PurchaseBazaarItem(item-090) failed: %v", err)
	}
	if res.TransferredToDepot {
		t.Fatalf("expected inventory delivery, got depot")
	}
	if len(recorder.calls) != 1 || recorder.calls[0] != "item-090" {
		t.Fatalf("recorded = %+v, want item-090", recorder.calls)
	}
}

type lockTrackingCharRepo struct {
	*memoryCharacterRepo
	locks *[]string
}

func (r *lockTrackingCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	*r.locks = append(*r.locks, "characters")
	return r.memoryCharacterRepo.FindByIDForUpdate(ctx, id)
}

type lockTrackingInvRepo struct {
	*memoryInventoryRepo
	locks *[]string
}

func (r *lockTrackingInvRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	*r.locks = append(*r.locks, "inventory_items")
	return r.memoryInventoryRepo.FindByCharacterIDForUpdate(ctx, characterID)
}

type lockTrackingDepotRepo struct {
	*memoryDepotRepo
	locks *[]string
}

func (r *lockTrackingDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error) {
	*r.locks = append(*r.locks, "depots")
	return r.memoryDepotRepo.FindByCharacterIDForUpdate(ctx, characterID)
}

type noopTxProvider struct{}

func (noopTxProvider) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func TestPurchaseBazaarItem_SingleReadAndLockOrder(t *testing.T) {
	chars := newMemoryCharacterRepo()
	invs := newMemoryInventoryRepo()
	depots := newMemoryDepotRepo()
	chars.characters["hero"] = corecharacter.Character{ID: "hero", Name: "Hero", Money: 50000}

	var locks []string
	svc, err := NewService(
		newTestTracker(t, newMockSortedSetStore().Client()),
		func(context.Context) (int, error) { return Tier1Threshold, nil },
		&lockTrackingCharRepo{memoryCharacterRepo: chars, locks: &locks},
		&lockTrackingInvRepo{memoryInventoryRepo: invs, locks: &locks}, withStubs,
		WithTransactionProvider(noopTxProvider{}),
		WithDepotRepository(&lockTrackingDepotRepo{memoryDepotRepo: depots, locks: &locks}),
	)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Empty tool hand -> inventory
	res, err := svc.PurchaseBazaarItem(context.Background(), "hero", "item-072")
	if err != nil {
		t.Fatalf("PurchaseBazaarItem (inventory) failed: %v", err)
	}
	if res.TransferredToDepot {
		t.Fatalf("expected inventory delivery on first purchase")
	}
	if want := []string{"characters", "inventory_items"}; !slices.Equal(locks, want) {
		t.Fatalf("inventory purchase locks = %v, want %v", locks, want)
	}

	// 2. Occupied tool hand -> depot
	locks = nil
	res, err = svc.PurchaseBazaarItem(context.Background(), "hero", "item-072")
	if err != nil {
		t.Fatalf("PurchaseBazaarItem (depot) failed: %v", err)
	}
	if !res.TransferredToDepot {
		t.Fatalf("expected depot delivery on second purchase")
	}
	if want := []string{"characters", "inventory_items", "depots"}; !slices.Equal(locks, want) {
		t.Fatalf("depot purchase locks = %v, want %v", locks, want)
	}
}

func TestPurchaseBazaarItem_RefusesWrongTierGoods(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)

	cases := []struct {
		name     string
		visitors int
		itemID   string
		wantErr  error
	}{
		{"absent refuses tier 1", Tier1Threshold - 1, "item-072", ErrMerchantNotPresent},
		{"tier 1 refuses tier 2", Tier1Threshold, "item-073", ErrItemUnavailable},
		{"tier 1 refuses tier 3", Tier1Threshold, "item-090", ErrItemUnavailable},
		{"tier 2 refuses tier 1", Tier2Threshold, "item-072", ErrItemUnavailable},
		{"tier 2 refuses tier 3", Tier2Threshold, "item-090", ErrItemUnavailable},
		{"tier 3 refuses tier 1", Tier3Threshold, "item-072", ErrItemUnavailable},
		{"tier 3 refuses tier 2", Tier3Threshold, "item-073", ErrItemUnavailable},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			charRepo := newMemoryCharacterRepo()
			invRepo := newMemoryInventoryRepo()
			charRepo.characters["hero"] = corecharacter.Character{ID: "hero", Name: "Hero", Money: 50000}
			tracker := newTestTracker(t, newMockSortedSetStore().Client())
			svc, err := NewService(tracker, func(context.Context) (int, error) { return tc.visitors, nil }, charRepo, invRepo, withStubs, WithClock(&mockClock{now: now}), WithTransactionProvider(noopTxProvider{}))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.PurchaseBazaarItem(ctx, "hero", tc.itemID); !errors.Is(err, tc.wantErr) {
				t.Fatalf("direct purchase(%s) = %v, want %v", tc.itemID, err, tc.wantErr)
			}
			visitCtx, present, err := svc.Visit(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if present != (tc.visitors >= Tier1Threshold) {
				t.Fatalf("present = %v, want %v", present, tc.visitors >= Tier1Threshold)
			}
			if _, err := svc.PurchaseBazaarItem(visitCtx, "hero", tc.itemID); !errors.Is(err, tc.wantErr) {
				t.Fatalf("post-visit purchase(%s) = %v, want %v", tc.itemID, err, tc.wantErr)
			}
		})
	}

	t.Run("visit tier survives cleanup for matching tier and still refuses wrong tier", func(t *testing.T) {
		charRepo := newMemoryCharacterRepo()
		invRepo := newMemoryInventoryRepo()
		charRepo.characters["hero"] = corecharacter.Character{ID: "hero", Name: "Hero", Money: 50000}
		tracker := newTestTracker(t, newMockSortedSetStore().Client())
		for i := 0; i < Tier1Threshold; i++ {
			if err := tracker.AppendCrowd(ctx, []Presence{{fmt.Sprint(i), now.Add(-PresenceWindow - time.Second)}}); err != nil {
				t.Fatal(err)
			}
		}
		svc, err := NewService(tracker, noVisitors, charRepo, invRepo, withStubs, WithClock(&mockClock{now: now}), WithTransactionProvider(noopTxProvider{}))
		if err != nil {
			t.Fatal(err)
		}
		visitCtx, present, err := svc.Visit(ctx)
		if err != nil || !present {
			t.Fatalf("Visit() present=%v err=%v", present, err)
		}
		// Wrong tier (tier 2) is refused even with the tier-1 visit context.
		if _, err := svc.PurchaseBazaarItem(visitCtx, "hero", "item-073"); !errors.Is(err, ErrItemUnavailable) {
			t.Fatalf("wrong-tier purchase = %v, want ErrItemUnavailable", err)
		}
		// Matching tier (tier 1) succeeds even though cleanup left fewer than 10 rows.
		if _, err := svc.PurchaseBazaarItem(visitCtx, "hero", "item-072"); err != nil {
			t.Fatalf("matching-tier purchase = %v, want nil", err)
		}
	})
}

func TestPurchaseBazaarItem_RegistersAllHeldItemsAndSkipsDepotDelivery(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 9, 13, 12, 0, 0, 0, time.UTC)
	clock := &mockClock{now: now}
	tracker := newTestTracker(t, newMockSortedSetStore().Client())

	charRepo := newMemoryCharacterRepo()
	invRepo := newMemoryInventoryRepo()
	depotRepo := newMemoryDepotRepo()
	recorder := &mockCollectionRecorder{}

	charID := id.New()
	char, _ := corecharacter.NewWithOptions("BazaarHeldHero", "job-01", "m", nil)
	char.ID = charID
	char.PlayerID = "player-bazaar-held"
	char.Money = 100000
	charRepo.characters[charID] = char

	inv, err := coreinventory.New(charID)
	if err != nil {
		t.Fatal(err)
	}
	heldWeapon, err := coreitem.NewInstance("weapon-01", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.Add(heldWeapon); err != nil {
		t.Fatal(err)
	}
	invRepo.inventories[charID] = inv

	svc, err := NewService(
		tracker, func(context.Context) (int, error) { return Tier3Threshold, nil }, charRepo, invRepo, withStubs,
		WithClock(clock),
		WithDepotRepository(depotRepo),
		WithCollectionRecorder(recorder),
		WithTransactionProvider(noopTxProvider{}),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	res, err := svc.PurchaseBazaarItem(ctx, charID, "item-090")
	if err != nil {
		t.Fatalf("PurchaseBazaarItem(item-090) failed: %v", err)
	}
	if res.TransferredToDepot {
		t.Fatal("expected inventory delivery, got depot")
	}
	want := []string{"weapon-01", "item-090"}
	if !slices.Equal(recorder.calls, want) {
		t.Fatalf("recorded = %v, want %v", recorder.calls, want)
	}

	// Buying a second tool delivers to Depot and must register nothing.
	recorder.calls = nil
	res2, err := svc.PurchaseBazaarItem(ctx, charID, "item-090")
	if err != nil {
		t.Fatalf("second PurchaseBazaarItem failed: %v", err)
	}
	if !res2.TransferredToDepot {
		t.Fatal("expected second purchase to transfer to depot")
	}
	if len(recorder.calls) != 0 {
		t.Fatalf("depot delivery must register nothing, got %v", recorder.calls)
	}
}
