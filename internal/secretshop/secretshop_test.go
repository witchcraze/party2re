package secretshop_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/secretshop"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
)

type mockCharacterRepo struct {
	chars   map[string]corecharacter.Character
	findErr error
}

func newMockCharacterRepo() *mockCharacterRepo {
	return &mockCharacterRepo{
		chars: make(map[string]corecharacter.Character),
	}
}

func (m *mockCharacterRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	if m.findErr != nil {
		return corecharacter.Character{}, m.findErr
	}
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharacterRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *mockCharacterRepo) Update(ctx context.Context, value corecharacter.Character) error {
	m.chars[value.ID] = value
	return nil
}

type mockInventoryRepo struct {
	invs map[string]coreinventory.Inventory
}

func newMockInventoryRepo() *mockInventoryRepo {
	return &mockInventoryRepo{
		invs: make(map[string]coreinventory.Inventory),
	}
}

func (m *mockInventoryRepo) FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	inv, ok := m.invs[characterID]
	if !ok {
		return coreinventory.New(characterID)
	}
	return inv, nil
}

func (m *mockInventoryRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *mockInventoryRepo) Save(ctx context.Context, value coreinventory.Inventory) error {
	m.invs[value.CharacterID] = value
	return nil
}

type mockDepotRepo struct {
	depots map[string]depot.Depot
}

func newMockDepotRepo() *mockDepotRepo {
	return &mockDepotRepo{
		depots: make(map[string]depot.Depot),
	}
}

func (m *mockDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error) {
	d, ok := m.depots[characterID]
	if !ok {
		return depot.Depot{}, depot.ErrNotFound
	}
	return d, nil
}

func (m *mockDepotRepo) Save(ctx context.Context, value depot.Depot) error {
	m.depots[value.CharacterID] = value
	return nil
}

type mockHelperFilter struct {
	activeHelperItemIDs []string
	err                 error
}

func (m *mockHelperFilter) GetActiveHelperItemIDs(ctx context.Context) ([]string, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.activeHelperItemIDs, nil
}

type mockTxProvider struct{}

func (m *mockTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type mockCollectionRecorder struct {
	calls []recordedItem
	err   error
}

type recordedItem struct {
	CharacterID string
	ItemID      string
}

func (m *mockCollectionRecorder) RecordHeldItems(_ context.Context, characterID string, inv coreinventory.Inventory, _ ...map[string]string) ([]string, error) {
	if m.err != nil {
		return nil, m.err
	}
	var added []string
	for _, held := range inv.Items {
		added = append(added, held.DefinitionID)
		m.calls = append(m.calls, recordedItem{
			CharacterID: characterID,
			ItemID:      held.DefinitionID,
		})
	}
	return added, nil
}

func setupTest(t *testing.T, opts ...secretshop.Option) (*secretshop.Service, *mockCharacterRepo, *mockInventoryRepo, *secretshop.Catalog) {
	t.Helper()

	catalog, err := secretshop.LoadDefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load default catalog: %v", err)
	}

	charRepo := newMockCharacterRepo()
	invRepo := newMockInventoryRepo()

	defaultOpts := []secretshop.Option{
		secretshop.WithTransactionProvider(&mockTxProvider{}),
	}
	defaultOpts = append(defaultOpts, opts...)

	svc, err := secretshop.NewService(
		charRepo,
		invRepo,
		catalog, append([]secretshop.Option{tradetest.SecretShop()}, defaultOpts...)...)
	if err != nil {
		t.Fatalf("failed to create secret shop service: %v", err)
	}

	return svc, charRepo, invRepo, catalog
}

func createTestCharacter(id, name string, level, jobLevel, money int) corecharacter.Character {
	return corecharacter.Character{
		ID:       id,
		PlayerID: "player-1",
		Name:     name,
		Stats: corecharacter.Stats{
			MaxHP:   100,
			MaxMP:   50,
			HP:      50,
			MP:      20,
			Attack:  10,
			Defense: 10,
			Agility: 10,
		},
		Level:    level,
		JobLevel: jobLevel,
		Money:    money,
	}
}

func TestCatalog(t *testing.T) {
	catalog, err := secretshop.LoadDefaultCatalog()
	if err != nil {
		t.Fatalf("LoadDefaultCatalog failed: %v", err)
	}

	items := catalog.Items()
	if len(items) != 8 {
		t.Fatalf("expected exactly 8 items, got %d", len(items))
	}

	// Verify legacy items and 3x prices
	expectedItems := []struct {
		id       string
		defID    string
		name     string
		expPrice int
	}{
		{"secret_item_herbal_root", "item-010", "薬草の根っこ", 750},
		{"secret_item_magic_mirror", "item-015", "魔法の鏡", 900},
		{"secret_item_ruby_of_protection", "item-080", "守りのルビー", 1500},
		{"secret_item_silver_harp", "item-078", "銀のたてごと", 4200},
		{"secret_item_staff_of_change", "item-043", "へんげの杖", 3000},
		{"secret_item_philosophers_enlightenment", "item-027", "賢者の悟り", 30000},
		{"secret_item_spirits_ward", "item-030", "精霊の守り", 15000},
		{"secret_item_counts_blood", "item-031", "伯爵の血", 15000},
	}

	for _, exp := range expectedItems {
		it, ok := catalog.FindByID(exp.id)
		if !ok {
			t.Fatalf("expected item %s not found in catalog", exp.id)
		}
		if it.ItemDefinitionID != exp.defID {
			t.Errorf("item %s: expected defID %s, got %s", exp.id, exp.defID, it.ItemDefinitionID)
		}
		if it.Name != exp.name {
			t.Errorf("item %s: expected name %s, got %s", exp.id, exp.name, it.Name)
		}
		if it.Price != exp.expPrice {
			t.Errorf("item %s: expected price %d, got %d", exp.id, exp.expPrice, it.Price)
		}
	}

	// Fictional Dragon Quest items must be purged
	fictionalIDs := []string{
		"secret_item_philosopher_stone",
		"secret_item_sacred_dew",
		"secret_item_sacred_leaf",
		"secret_item_elven_elixir",
		"secret_item_prayer_ring",
		"secret_item_dark_rosary",
		"secret_item_life_ring",
		"secret_item_holy_water",
	}
	for _, fID := range fictionalIDs {
		if _, ok := catalog.FindByID(fID); ok {
			t.Errorf("fictional item %s must not exist in catalog", fID)
		}
	}
}

func TestCheckEligibility(t *testing.T) {
	tests := []struct {
		name     string
		level    int
		jobLevel int
		expected bool
	}{
		{"job level 0 (novice)", 50, 0, false},
		{"job level 6 (high level novice)", 99, 6, false},
		{"job level 7 minimum qualified", 1, 7, true},
		{"job level 8 qualified", 10, 8, true},
		{"job level 30 master", 50, 30, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := createTestCharacter("c1", "Hero", tt.level, tt.jobLevel, 1000)
			eligible := secretshop.CheckEligibility(c)
			if eligible != tt.expected {
				t.Errorf("expected eligibility %v for jobLevel=%d, got %v", tt.expected, tt.jobLevel, eligible)
			}
		})
	}
}

func TestGetShopStatus(t *testing.T) {
	svc, charRepo, _, _ := setupTest(t)
	ctx := context.Background()

	// Ineligible character (JobLevel < 7)
	ineligible := createTestCharacter("char-low", "Novice", 50, 6, 5000)
	_ = charRepo.Update(ctx, ineligible)

	_, err := svc.GetShopStatus(ctx, "char-low")
	if !errors.Is(err, secretshop.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied, got %v", err)
	}

	// Eligible character (JobLevel >= 7)
	eligible := createTestCharacter("char-high", "Veteran", 1, 7, 50000)
	_ = charRepo.Update(ctx, eligible)

	status, err := svc.GetShopStatus(ctx, "char-high")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !status.IsEligible || len(status.Items) != 8 {
		t.Fatalf("invalid status: %+v", status)
	}
	if status.NPCName != secretshop.NPCName || status.LocationName != secretshop.LocationName {
		t.Fatalf("mismatched NPC or location name: %+v", status)
	}
}

func TestHelperQuestFilter(t *testing.T) {
	filter := &mockHelperFilter{
		activeHelperItemIDs: []string{"item-010"}, // Exclude herbal root
	}

	svc, charRepo, _, _ := setupTest(t, secretshop.WithHelperFilter(filter))

	ctx := context.Background()
	eligible := createTestCharacter("char-high", "Veteran", 20, 7, 50000)
	_ = charRepo.Update(ctx, eligible)

	status, err := svc.GetShopStatus(ctx, "char-high")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, it := range status.Items {
		if it.ItemDefinitionID == "item-010" {
			t.Fatalf("item-010 should have been filtered out by helper quest filter")
		}
	}

	// Attempting to purchase filtered item returns ErrItemUnavailableInHelperQuest
	_, err = svc.PurchaseItem(ctx, "char-high", "secret_item_herbal_root")
	if !errors.Is(err, secretshop.ErrItemUnavailableInHelperQuest) {
		t.Fatalf("expected ErrItemUnavailableInHelperQuest, got %v", err)
	}
}

func TestPurchaseItemDirectToInventory(t *testing.T) {
	depotRepo := newMockDepotRepo()
	svc, charRepo, invRepo, _ := setupTest(t, secretshop.WithDepotRepository(depotRepo))
	ctx := context.Background()

	eligible := createTestCharacter("char-high", "Veteran", 20, 7, 100000)
	_ = charRepo.Update(ctx, eligible)

	// Single purchase into empty inventory -> goes to inventory
	result, err := svc.PurchaseItem(ctx, "char-high", "secret_item_herbal_root")
	if err != nil {
		t.Fatalf("PurchaseItem failed: %v", err)
	}

	if result.TotalPrice != 750 {
		t.Fatalf("expected total price 750, got %d", result.TotalPrice)
	}
	if result.RemainingGold != 100000-750 {
		t.Fatalf("expected remaining gold %d, got %d", 100000-750, result.RemainingGold)
	}
	if result.TransferredToDepot {
		t.Fatal("expected item to be in inventory, not depot")
	}
	if result.ActorName != eligible.Name {
		t.Errorf("inventory purchase actor = %q, want %q", result.ActorName, eligible.Name)
	}

	// Verify inventory
	inv, _ := invRepo.FindByCharacterID(ctx, "char-high")
	if len(inv.Items) != 1 {
		t.Fatalf("expected 1 inventory item stack, got %d", len(inv.Items))
	}
	if inv.Items[0].DefinitionID != "item-010" || inv.Items[0].Quantity != 1 {
		t.Fatalf("expected 1 of item-010, got %+v", inv.Items[0])
	}
}

func TestPurchaseItemTransferToDepot(t *testing.T) {
	depotRepo := newMockDepotRepo()
	svc, charRepo, invRepo, _ := setupTest(t, secretshop.WithDepotRepository(depotRepo))
	ctx := context.Background()

	eligible := createTestCharacter("char-high", "Veteran", 20, 7, 100000)
	_ = charRepo.Update(ctx, eligible)

	// 1. Buy first item -> enters inventory
	_, err := svc.PurchaseItem(ctx, "char-high", "secret_item_herbal_root")
	if err != nil {
		t.Fatalf("first PurchaseItem failed: %v", err)
	}

	// 2. Buy second item -> inventory consumable slot is occupied, transfers to depot
	res2, err := svc.PurchaseItem(ctx, "char-high", "secret_item_magic_mirror")
	if err != nil {
		t.Fatalf("second PurchaseItem failed: %v", err)
	}

	if !res2.TransferredToDepot {
		t.Fatal("expected second item to be transferred to depot")
	}
	if res2.ActorName != eligible.Name {
		t.Errorf("depot purchase actor = %q, want %q", res2.ActorName, eligible.Name)
	}

	// Verify depot has the second item
	dep, err := depotRepo.FindByCharacterIDForUpdate(ctx, "char-high")
	if err != nil {
		t.Fatalf("FindByCharacterIDForUpdate failed: %v", err)
	}
	if len(dep.Items) != 1 {
		t.Fatalf("expected 1 depot item, got %d", len(dep.Items))
	}
	if dep.Items[0].DefinitionID != "item-015" {
		t.Fatalf("expected item-015 in depot, got %+v", dep.Items[0])
	}

	// Verify inventory still only has 1 item
	inv, _ := invRepo.FindByCharacterID(ctx, "char-high")
	if len(inv.Items) != 1 {
		t.Fatalf("expected 1 inventory item, got %d", len(inv.Items))
	}
}

func TestPurchaseItemDepotFullDeliversOverCapacity(t *testing.T) {
	depotRepo := newMockDepotRepo()
	cap := depot.CalculateCapacity(7, 0, 0)
	fullDepot, _ := depot.NewDepotWithCapacity("char-high", 7, 0, 0)
	for i := 0; i < cap; i++ {
		dummyItem, _ := coreitem.NewInstance(fmt.Sprintf("item-test-%03d", i), 1)
		_ = fullDepot.AddItem(dummyItem)
	}
	_ = depotRepo.Save(context.Background(), fullDepot)

	svc, charRepo, _, _ := setupTest(t, secretshop.WithDepotRepository(depotRepo))
	ctx := context.Background()

	eligible := createTestCharacter("char-high", "Veteran", 20, 7, 100000)
	_ = charRepo.Update(ctx, eligible)

	// The first purchase fills the tool hand, so the second takes the depot
	// route; send_item ignores capacity (secret.cgi:55).
	for range 2 {
		if _, err := svc.PurchaseItem(ctx, "char-high", "secret_item_ruby_of_protection"); err != nil {
			t.Fatalf("purchase into full depot: %v", err)
		}
	}
	dep, _ := depotRepo.FindByCharacterIDForUpdate(ctx, "char-high")
	if len(dep.Items) != cap+1 {
		t.Fatalf("expected %d slots after over-capacity delivery, got %d", cap+1, len(dep.Items))
	}
}

func TestPurchaseItemValidationErrors(t *testing.T) {
	svc, charRepo, _, _ := setupTest(t)
	ctx := context.Background()

	// Ineligible (JobLevel < 7)
	ineligible := createTestCharacter("char-low", "Novice", 99, 6, 100000)
	_ = charRepo.Update(ctx, ineligible)
	_, err := svc.PurchaseItem(ctx, "char-low", "secret_item_herbal_root")
	if !errors.Is(err, secretshop.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied, got %v", err)
	}

	// Eligible (JobLevel >= 7) but insufficient funds
	broke := createTestCharacter("char-broke", "Veteran", 20, 7, 100)
	_ = charRepo.Update(ctx, broke)
	_, err = svc.PurchaseItem(ctx, "char-broke", "secret_item_herbal_root")
	if !errors.Is(err, secretshop.ErrInsufficientFunds) {
		t.Fatalf("expected ErrInsufficientFunds, got %v", err)
	}

	eligible := createTestCharacter("char-high", "Veteran", 20, 7, 100000)
	_ = charRepo.Update(ctx, eligible)

	// Non-existent item
	_, err = svc.PurchaseItem(ctx, "char-high", "non_existent_item")
	if !errors.Is(err, secretshop.ErrItemNotFound) {
		t.Fatalf("expected ErrItemNotFound, got %v", err)
	}
}

func TestPurchaseItem_RecordsCollectionDiscovery(t *testing.T) {
	recorder := &mockCollectionRecorder{}
	depotRepo := newMockDepotRepo()
	svc, charRepo, _, _ := setupTest(t,
		secretshop.WithDepotRepository(depotRepo),
		secretshop.WithCollectionRecorder(recorder),
	)
	ctx := context.Background()

	eligible := createTestCharacter("char-high", "Veteran", 20, 7, 100000)
	_ = charRepo.Update(ctx, eligible)

	// Single purchase into empty inventory -> goes to inventory and records collection discovery
	res, err := svc.PurchaseItem(ctx, "char-high", "secret_item_herbal_root")
	if err != nil {
		t.Fatalf("PurchaseItem failed: %v", err)
	}
	if res.TransferredToDepot {
		t.Fatal("expected item to be in inventory")
	}
	if !slices.Equal(res.Registered, []string{"item-010"}) {
		t.Fatalf("registered = %v", res.Registered)
	}

	if len(recorder.calls) != 1 {
		t.Fatalf("expected 1 collection record call, got %d", len(recorder.calls))
	}
	record := recorder.calls[0]
	if record.CharacterID != "char-high" {
		t.Errorf("expected character ID char-high, got %s", record.CharacterID)
	}
	if record.ItemID != "item-010" {
		t.Errorf("expected item ID item-010, got %s", record.ItemID)
	}
}

func TestPurchaseItem_DepotTransferDoesNotRecordCollection(t *testing.T) {
	recorder := &mockCollectionRecorder{}
	depotRepo := newMockDepotRepo()
	svc, charRepo, _, _ := setupTest(t,
		secretshop.WithDepotRepository(depotRepo),
		secretshop.WithCollectionRecorder(recorder),
	)
	ctx := context.Background()

	eligible := createTestCharacter("char-high", "Veteran", 20, 7, 100000)
	_ = charRepo.Update(ctx, eligible)

	// Buy first item -> enters inventory, records collection
	_, err := svc.PurchaseItem(ctx, "char-high", "secret_item_herbal_root")
	if err != nil {
		t.Fatalf("first purchase failed: %v", err)
	}
	if len(recorder.calls) != 1 {
		t.Fatalf("expected 1 record after first purchase, got %d", len(recorder.calls))
	}

	// Buy second item -> transfers to depot, MUST NOT record collection (legacy parity)
	res2, err := svc.PurchaseItem(ctx, "char-high", "secret_item_magic_mirror")
	if err != nil {
		t.Fatalf("second purchase failed: %v", err)
	}
	if !res2.TransferredToDepot {
		t.Fatal("expected second item to transfer to depot")
	}
	if len(recorder.calls) != 1 {
		t.Fatalf("expected still 1 record after depot transfer, got %d", len(recorder.calls))
	}
}

func TestPurchaseItem_CollectionRecorderErrorPropagated(t *testing.T) {
	colErr := errors.New("collection repository failure")
	recorder := &mockCollectionRecorder{
		err: colErr,
	}
	depotRepo := newMockDepotRepo()
	svc, charRepo, _, _ := setupTest(t,
		secretshop.WithDepotRepository(depotRepo),
		secretshop.WithCollectionRecorder(recorder),
	)
	ctx := context.Background()

	eligible := createTestCharacter("char-high", "Veteran", 20, 7, 100000)
	_ = charRepo.Update(ctx, eligible)

	// Mandatory collection discovery: purchase must fail and propagate collection error
	_, err := svc.PurchaseItem(ctx, "char-high", "secret_item_herbal_root")
	if !errors.Is(err, colErr) {
		t.Fatalf("expected purchase to fail with collection error, got %v", err)
	}
}

func TestService_SetCollectionRecorder(t *testing.T) {
	recorder := &mockCollectionRecorder{}
	depotRepo := newMockDepotRepo()
	svc, charRepo, _, _ := setupTest(t, secretshop.WithDepotRepository(depotRepo))
	svc.SetCollectionRecorder(recorder)

	ctx := context.Background()
	eligible := createTestCharacter("char-high", "Veteran", 20, 7, 100000)
	_ = charRepo.Update(ctx, eligible)

	_, err := svc.PurchaseItem(ctx, "char-high", "secret_item_herbal_root")
	if err != nil {
		t.Fatalf("purchase failed: %v", err)
	}
	if len(recorder.calls) != 1 {
		t.Fatalf("expected 1 record call after SetCollectionRecorder, got %d", len(recorder.calls))
	}
}

func TestPurchaseItem_RecordsShieldAndAccessoryIDs(t *testing.T) {
	catalogJSON := []byte(`[
		{"id":"secret_shield","item_definition_id":"item-071","name":"天上の盾と兜","category":"armor","price":15000,"description":"shield"},
		{"id":"secret_ring","item_definition_id":"item-012","name":"祈りの指輪","category":"armor","price":6000,"description":"accessory"}
	]`)
	secretCat, err := secretshop.LoadCatalog(catalogJSON)
	if err != nil {
		t.Fatalf("LoadCatalog failed: %v", err)
	}

	charRepo := newMockCharacterRepo()
	invRepo := newMockInventoryRepo()
	depotRepo := newMockDepotRepo()
	recorder := &mockCollectionRecorder{}

	svc, err := secretshop.NewService(
		charRepo,
		invRepo,
		secretCat, tradetest.SecretShop(),
		secretshop.WithDepotRepository(depotRepo),
		secretshop.WithCollectionRecorder(recorder),
		secretshop.WithTransactionProvider(&mockTxProvider{}),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	ctx := context.Background()
	for _, tc := range []struct {
		charID   string
		secretID string
		wantID   string
	}{
		{"char-shield", "secret_shield", "item-071"},
		{"char-ring", "secret_ring", "item-012"},
	} {
		_ = charRepo.Update(ctx, createTestCharacter(tc.charID, tc.charID, 20, 7, 100000))
		if _, err := svc.PurchaseItem(ctx, tc.charID, tc.secretID); err != nil {
			t.Fatalf("PurchaseItem(%s) failed: %v", tc.secretID, err)
		}
		last := recorder.calls[len(recorder.calls)-1]
		if last.ItemID != tc.wantID {
			t.Errorf("recorded = %+v, want ItemID=%s", last, tc.wantID)
		}
	}
}

type trackingCharRepo struct {
	*mockCharacterRepo
	locks *[]string
}

func (r *trackingCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	*r.locks = append(*r.locks, "characters")
	return r.mockCharacterRepo.FindByIDForUpdate(ctx, id)
}

type trackingInvRepo struct {
	*mockInventoryRepo
	locks *[]string
}

func (r *trackingInvRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	*r.locks = append(*r.locks, "inventory_items")
	return r.mockInventoryRepo.FindByCharacterIDForUpdate(ctx, characterID)
}

type trackingDepotRepo struct {
	*mockDepotRepo
	locks *[]string
}

func (r *trackingDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error) {
	*r.locks = append(*r.locks, "depots")
	return r.mockDepotRepo.FindByCharacterIDForUpdate(ctx, characterID)
}

func TestPurchaseItem_SingleReadAndLockOrder(t *testing.T) {
	chars := newMockCharacterRepo()
	invs := newMockInventoryRepo()
	depots := newMockDepotRepo()
	chars.chars["hero"] = createTestCharacter("hero", "Hero", 1, 7, 50000)

	catalog, err := secretshop.LoadDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var locks []string
	svc, err := secretshop.NewService(
		&trackingCharRepo{mockCharacterRepo: chars, locks: &locks},
		&trackingInvRepo{mockInventoryRepo: invs, locks: &locks},
		catalog, tradetest.SecretShop(),
		secretshop.WithTransactionProvider(&mockTxProvider{}),
		secretshop.WithDepotRepository(&trackingDepotRepo{mockDepotRepo: depots, locks: &locks}),
	)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Empty tool hand -> inventory
	res, err := svc.PurchaseItem(context.Background(), "hero", "secret_item_herbal_root")
	if err != nil {
		t.Fatalf("PurchaseItem (inventory) failed: %v", err)
	}
	if res.TransferredToDepot {
		t.Fatalf("expected inventory delivery on first purchase")
	}
	if want := []string{"characters", "inventory_items"}; !slices.Equal(locks, want) {
		t.Fatalf("inventory purchase locks = %v, want %v", locks, want)
	}

	// 2. Occupied tool hand -> depot
	locks = nil
	res, err = svc.PurchaseItem(context.Background(), "hero", "secret_item_herbal_root")
	if err != nil {
		t.Fatalf("PurchaseItem (depot) failed: %v", err)
	}
	if !res.TransferredToDepot {
		t.Fatalf("expected depot delivery on second purchase")
	}
	if want := []string{"characters", "inventory_items", "depots"}; !slices.Equal(locks, want) {
		t.Fatalf("depot purchase locks = %v, want %v", locks, want)
	}
}

func TestGetShopStatus_CharacterReadError(t *testing.T) {
	ctx := context.Background()
	catalog, err := secretshop.LoadDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	chars := newMockCharacterRepo()
	svc, err := secretshop.NewService(chars, newMockInventoryRepo(), catalog, tradetest.SecretShop(), secretshop.WithTransactionProvider(&mockTxProvider{}))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.GetShopStatus(ctx, "missing"); !errors.Is(err, secretshop.ErrCharacterNotFound) {
		t.Fatalf("missing character err = %v, want ErrCharacterNotFound", err)
	}

	dbErr := errors.New("db down")
	chars.findErr = dbErr
	if _, err := svc.GetShopStatus(ctx, "hero"); !errors.Is(err, dbErr) || errors.Is(err, secretshop.ErrCharacterNotFound) {
		t.Fatalf("transient read err = %v, want %v", err, dbErr)
	}
}

func TestService_HasItem(t *testing.T) {
	ctx := context.Background()
	catalog, err := secretshop.LoadDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	chars := newMockCharacterRepo()
	chars.chars["eligible"] = corecharacter.Character{ID: "eligible", JobLevel: secretshop.MinAccessJobLevel}
	chars.chars["novice"] = corecharacter.Character{ID: "novice", JobLevel: secretshop.MinAccessJobLevel - 1}
	helper := &mockHelperFilter{activeHelperItemIDs: []string{"item-015"}}
	svc, err := secretshop.NewService(chars, newMockInventoryRepo(), catalog, tradetest.SecretShop(),
		secretshop.WithHelperFilter(helper), secretshop.WithTransactionProvider(&mockTxProvider{}))
	if err != nil {
		t.Fatal(err)
	}

	if ok, err := svc.HasItem(ctx, "eligible", "secret_item_herbal_root"); err != nil || !ok {
		t.Fatalf("offered item = (%t, %v), want (true, nil)", ok, err)
	}
	if ok, err := svc.HasItem(ctx, "eligible", "unknown"); err != nil || ok {
		t.Fatalf("unknown item = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := svc.HasItem(ctx, "eligible", "secret_item_magic_mirror"); err != nil || ok {
		t.Fatalf("helper-excluded item = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := svc.HasItem(ctx, "novice", "secret_item_herbal_root"); err != nil || ok {
		t.Fatalf("ineligible actor = (%t, %v), want (false, nil)", ok, err)
	}

	helper.err = errors.New("helper read failed")
	if ok, err := svc.HasItem(ctx, "eligible", "secret_item_herbal_root"); ok || !errors.Is(err, helper.err) {
		t.Fatalf("helper failure = (%t, %v), want (false, %v)", ok, err, helper.err)
	}
	helper.err = nil

	chars.findErr = errors.New("db unavailable")
	if ok, err := svc.HasItem(ctx, "eligible", "secret_item_herbal_root"); ok || !errors.Is(err, chars.findErr) {
		t.Fatalf("character failure = (%t, %v), want (false, %v)", ok, err, chars.findErr)
	}
}

func TestPurchaseItem_RegistersAllHeldItems(t *testing.T) {
	recorder := &mockCollectionRecorder{}
	depotRepo := newMockDepotRepo()
	svc, charRepo, invRepo, _ := setupTest(t,
		secretshop.WithDepotRepository(depotRepo),
		secretshop.WithCollectionRecorder(recorder),
	)
	ctx := context.Background()

	eligible := createTestCharacter("char-held", "Veteran", 20, 7, 100000)
	_ = charRepo.Update(ctx, eligible)

	inv, err := coreinventory.New(eligible.ID)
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
	if err := invRepo.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}

	res, err := svc.PurchaseItem(ctx, eligible.ID, "secret_item_herbal_root")
	if err != nil {
		t.Fatalf("PurchaseItem failed: %v", err)
	}
	if res.TransferredToDepot {
		t.Fatal("expected item in hand, got depot")
	}
	if res.InventoryInstanceID == "" {
		t.Fatal("expected non-empty InventoryInstanceID")
	}
	got := make([]string, 0, len(recorder.calls))
	for _, c := range recorder.calls {
		got = append(got, c.ItemID)
	}
	want := []string{"weapon-01", "item-010"}
	if !slices.Equal(got, want) {
		t.Fatalf("recorded = %v, want %v", got, want)
	}
}

func TestNewServiceRequiresDependencies(t *testing.T) {
	chars, invs := newMockCharacterRepo(), newMockInventoryRepo()
	catalog, err := secretshop.LoadDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := secretshop.NewService(chars, invs, catalog, tradetest.SecretShop()); err != nil {
		t.Fatal(err)
	}
	for name, build := range map[string]func() (*secretshop.Service, error){
		"characters": func() (*secretshop.Service, error) {
			return secretshop.NewService(nil, invs, catalog, tradetest.SecretShop())
		},
		"inventories": func() (*secretshop.Service, error) {
			return secretshop.NewService(chars, nil, catalog, tradetest.SecretShop())
		},
		"catalog": func() (*secretshop.Service, error) {
			return secretshop.NewService(chars, invs, nil, tradetest.SecretShop())
		},
		"helpers": func() (*secretshop.Service, error) {
			return secretshop.NewService(chars, invs, catalog, tradetest.SecretShop(), secretshop.WithHelperFilter(nil))
		},
		"depots": func() (*secretshop.Service, error) {
			return secretshop.NewService(chars, invs, catalog, tradetest.SecretShop(), secretshop.WithDepotRepository(nil))
		},
	} {
		if _, err := build(); !errors.Is(err, secretshop.ErrNilDependency) {
			t.Errorf("without %s: err = %v, want %v", name, err, secretshop.ErrNilDependency)
		}
	}
}
