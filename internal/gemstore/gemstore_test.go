package gemstore_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type noopInventoryRepo struct{}

func (noopInventoryRepo) FindByCharacterIDForUpdate(_ context.Context, characterID string) (coreinventory.Inventory, error) {
	return coreinventory.New(characterID)
}

func (noopInventoryRepo) Save(_ context.Context, _ coreinventory.Inventory) error {
	return nil
}

func testGemStoreRunner(t testing.TB, chars economy.CharacterRepository, tx economy.TransactionProvider) gemstore.Option {
	t.Helper()
	return gemstore.WithTransactionRunner(txtest.NewEconomy(t, chars, noopInventoryRepo{}, tx))
}

func TestNewServiceRequiresDependencies(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	chars := newMockCharacterRepo()
	runner := txtest.NewEconomy(t, chars, noopInventoryRepo{}, txtest.Passthrough{})
	if _, err := gemstore.NewService(catalog, chars, gemstore.WithTransactionRunner(runner), gemstore.WithGemBoxRepository(newMockGemBoxRepo())); !errors.Is(err, gemstore.ErrNilDependency) {
		t.Fatalf("expected ErrNilDependency without TransactionProvider, got %v", err)
	}
	if _, err := gemstore.NewService(catalog, chars, gemstore.WithTransactionProvider(txtest.Passthrough{}), gemstore.WithGemBoxRepository(newMockGemBoxRepo())); !errors.Is(err, gemstore.ErrNilDependency) {
		t.Fatalf("expected ErrNilDependency without TransactionRunner, got %v", err)
	}
	if _, err := gemstore.NewService(catalog, chars, gemstore.WithTransactionProvider(txtest.Passthrough{}), gemstore.WithTransactionRunner(runner)); !errors.Is(err, gemstore.ErrNilDependency) {
		t.Fatalf("expected ErrNilDependency without GemBoxRepository, got %v", err)
	}
}

// -------------------------------------------------------------------
// Mock Repositories
// -------------------------------------------------------------------

type mockCharacterRepo struct {
	mu         sync.RWMutex
	characters map[string]corecharacter.Character
	updateFn   func(ctx context.Context, char corecharacter.Character) error
}

func newMockCharacterRepo() *mockCharacterRepo {
	return &mockCharacterRepo{
		characters: make(map[string]corecharacter.Character),
	}
}

func (m *mockCharacterRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharacterRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *mockCharacterRepo) Update(ctx context.Context, character corecharacter.Character) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.updateFn != nil {
		return m.updateFn(ctx, character)
	}
	m.characters[character.ID] = character
	return nil
}

type mockItemProvider struct {
	items map[string]coreitem.Definition
}

func (m *mockItemProvider) FindByID(id string) (coreitem.Definition, error) {
	d, ok := m.items[id]
	if !ok {
		return coreitem.Definition{}, errors.New("item not found")
	}
	return d, nil
}

type fixedRandomSource struct {
	value int
}

func (f fixedRandomSource) Intn(n int) (int, error) {
	if n <= 0 {
		return 0, nil
	}
	return f.value % n, nil
}

type sequenceRandomSource struct {
	values []int
	index  int
}

func (s *sequenceRandomSource) Intn(n int) (int, error) {
	if len(s.values) == 0 {
		return 0, nil
	}
	v := s.values[s.index%len(s.values)]
	s.index++
	if n <= 0 {
		return 0, nil
	}
	return v % n, nil
}

type errRandomSource struct{}

func (errRandomSource) Intn(int) (int, error) {
	return 0, errors.New("random source failure")
}

type mockDepotRepo struct {
	mu     sync.RWMutex
	depots map[string]depot.Depot
}

// depotHolding seeds a Depot, the only place legacy kantei appraises from.
func depotHolding(characterID string, items ...coreitem.Instance) *mockDepotRepo {
	repo := newMockDepotRepo()
	dep, _ := depot.NewDepotWithCapacity(characterID, 0, 0, 0)
	dep.Items = items
	repo.depots[characterID] = dep
	return repo
}

func newMockDepotRepo() *mockDepotRepo {
	return &mockDepotRepo{
		depots: make(map[string]depot.Depot),
	}
}

func (m *mockDepotRepo) FindByCharacterID(_ context.Context, characterID string) (depot.Depot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.depots[characterID]
	if !ok {
		d, _ = depot.NewDepotWithCapacity(characterID, 0, 0, 0)
		m.depots[characterID] = d
	}
	return d, nil
}

func (m *mockDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *mockDepotRepo) Save(_ context.Context, d depot.Depot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.depots[d.CharacterID] = d
	return nil
}

// -------------------------------------------------------------------
// Unit Tests
// -------------------------------------------------------------------

func TestGemStore_BuyGem(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load default catalog: %v", err)
	}

	charRepo := newMockCharacterRepo()

	char := corecharacter.Character{
		ID:       "char_1",
		PlayerID: "player_1",
		Name:     "Hero",
		Level:    10,
		Money:    5000,
	}
	charRepo.characters[char.ID] = char

	svc, err := gemstore.NewService(catalog, charRepo, gemstore.WithTransactionProvider(txtest.Passthrough{}), testGemStoreRunner(t, charRepo, txtest.Passthrough{}), gemstore.WithGemBoxRepository(newMockGemBoxRepo()))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()

	// 1. Success purchase Lv1 gem (price 60 * 5 = 300)
	res, err := svc.BuyGem(ctx, "char_1", "gem_atk_1")
	if err != nil {
		t.Fatalf("expected BuyGem success, got: %v", err)
	}
	if res.Cost != 300 {
		t.Errorf("expected cost 300, got %d", res.Cost)
	}
	if res.Character.Money != 4700 {
		t.Errorf("expected money 4700, got %d", res.Character.Money)
	}
	if len(res.GemBox.Items) != 1 {
		t.Errorf("expected 1 gem box item, got %d", len(res.GemBox.Items))
	}

	// 2. Failure: gem_atk_2 is not on sale below job_lv 100
	_, err = svc.BuyGem(ctx, "char_1", "gem_atk_2")
	if !errors.Is(err, gemstore.ErrGemNotForSale) {
		t.Errorf("expected ErrGemNotForSale, got: %v", err)
	}

	// 3. Failure: Insufficient funds (overdraft by 1G)
	poorChar := corecharacter.Character{
		ID:       "char_poor",
		PlayerID: "player_2",
		Name:     "PoorHero",
		Level:    10,
		Money:    299,
	}
	charRepo.characters[poorChar.ID] = poorChar
	_, err = svc.BuyGem(ctx, "char_poor", "gem_atk_1")
	if !errors.Is(err, gemstore.ErrInsufficientFunds) {
		t.Errorf("expected ErrInsufficientFunds, got: %v", err)
	}
	if charRepo.characters["char_poor"].Money != 299 {
		t.Errorf("expected overdraft money unchanged at 299, got %d", charRepo.characters["char_poor"].Money)
	}

	// 3b. Success: Exact balance (300G -> 0G)
	exactChar := corecharacter.Character{
		ID:       "char_exact",
		PlayerID: "player_3",
		Name:     "ExactHero",
		Level:    10,
		Money:    300,
	}
	charRepo.characters[exactChar.ID] = exactChar
	exactRes, err := svc.BuyGem(ctx, "char_exact", "gem_atk_1")
	if err != nil {
		t.Fatalf("expected exact-balance BuyGem success, got: %v", err)
	}
	if exactRes.Character.Money != 0 || charRepo.characters["char_exact"].Money != 0 {
		t.Errorf("expected 0G remaining, got res=%d stored=%d", exactRes.Character.Money, charRepo.characters["char_exact"].Money)
	}

	// 4. Failure: Gem not found
	_, err = svc.BuyGem(ctx, "char_1", "gem_non_existent")
	if err != gemstore.ErrGemNotFound {
		t.Errorf("expected ErrGemNotFound, got: %v", err)
	}

	// 5. Failure: Character not found maps to corecharacter.ErrNotFound
	if _, err := svc.BuyGem(ctx, "missing_char", "gem_atk_1"); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Errorf("expected corecharacter.ErrNotFound, got: %v", err)
	}
}

func TestGemStore_SellGem(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	charRepo := newMockCharacterRepo()

	char := corecharacter.Character{
		ID:       "char_1",
		PlayerID: "player_1",
		Name:     "Hero",
		JobLevel: 10,
		Level:    10,
		Money:    100,
	}
	charRepo.characters[char.ID] = char

	svc, err := gemstore.NewService(catalog, charRepo, gemstore.WithTransactionProvider(txtest.Passthrough{}), testGemStoreRunner(t, charRepo, txtest.Passthrough{}), gemstore.WithGemBoxRepository(newMockGemBoxRepo()))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()

	// Buy a gem first to put it in Gem Box (price 60 * 5 = 300)
	char.Money = 1000
	charRepo.characters[char.ID] = char
	buyRes, err := svc.BuyGem(ctx, "char_1", "gem_atk_1")
	if err != nil {
		t.Fatalf("expected BuyGem success, got: %v", err)
	}

	initialMoney := buyRes.Character.Money

	// 1. Success sell (payout = 60 * 50% = 30)
	res, err := svc.SellGem(ctx, "char_1", buyRes.ItemInstance.ID)
	if err != nil {
		t.Fatalf("expected SellGem success, got: %v", err)
	}
	if res.Payout != 30 {
		t.Errorf("expected payout 30, got %d", res.Payout)
	}
	if res.Character.Money != initialMoney+30 {
		t.Errorf("expected money %d, got %d", initialMoney+30, res.Character.Money)
	}
	if len(res.GemBox.Items) != 0 {
		t.Errorf("expected 0 gem box items, got %d", len(res.GemBox.Items))
	}

	// 2. Failure: Item not in gem box
	_, err = svc.SellGem(ctx, "char_1", buyRes.ItemInstance.ID)
	if !errors.Is(err, gemstore.ErrItemNotOwned) {
		t.Errorf("expected ErrItemNotOwned, got: %v", err)
	}

	// 3. Failure: Character not found maps to corecharacter.ErrNotFound
	if _, err := svc.SellGem(ctx, "missing_char", "gem_atk_1"); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Errorf("expected corecharacter.ErrNotFound, got: %v", err)
	}
}

func TestGemStore_SendGem(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	charRepo := newMockCharacterRepo()

	char1 := corecharacter.Character{ID: "char_1", PlayerID: "p1", Name: "Sender", JobLevel: 10, Money: 1000}
	char2 := corecharacter.Character{ID: "char_2", PlayerID: "p2", Name: "Recipient", JobLevel: 10, Money: 1000}
	charRepo.characters[char1.ID] = char1
	charRepo.characters[char2.ID] = char2

	svc, err := gemstore.NewService(catalog, charRepo, gemstore.WithTransactionProvider(txtest.Passthrough{}), testGemStoreRunner(t, charRepo, txtest.Passthrough{}), gemstore.WithGemBoxRepository(newMockGemBoxRepo()))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	notices := &gemNoticeRecorder{}
	svc.SetDeliveryNotifier(notices)
	ctx := context.Background()

	buyRes, err := svc.BuyGem(ctx, "char_1", "gem_heal_1")
	if err != nil {
		t.Fatalf("expected BuyGem success: %v", err)
	}

	// 1. Cannot send to self
	_, err = svc.SendGem(ctx, "char_1", "char_1", buyRes.ItemInstance.ID)
	if err != gemstore.ErrCannotSendToSelf {
		t.Errorf("expected ErrCannotSendToSelf, got: %v", err)
	}

	// 2. Success send
	res, err := svc.SendGem(ctx, "char_1", "char_2", buyRes.ItemInstance.ID)
	if err != nil {
		t.Fatalf("expected SendGem success, got: %v", err)
	}
	if res.Gem.ID != "gem_heal_1" {
		t.Errorf("expected sent gem_heal_1, got %s", res.Gem.ID)
	}

	// Verify gem box states
	senderBox, _ := svc.GetGemBox(ctx, "char_1")
	recipBox, _ := svc.GetGemBox(ctx, "char_2")
	if len(senderBox.Items) != 0 {
		t.Errorf("expected sender 0 items, got %d", len(senderBox.Items))
	}
	if len(recipBox.Items) != 1 {
		t.Errorf("expected recipient 1 item, got %d", len(recipBox.Items))
	}
	// send_gem keeps send_item's Depot wording (system.cgi:1463–1479); only the recipient is notified.
	want := []string{"char_2 item_transfer Senderからの品物「" + res.Gem.Name + "」を預かり所で受け取れます。"}
	if !reflect.DeepEqual(notices.got, want) {
		t.Errorf("notices = %q", notices.got)
	}
}

type gemNoticeRecorder struct{ got []string }

func (r *gemNoticeRecorder) AddDeliveryNotice(_ context.Context, characterID, noticeType, message string) error {
	r.got = append(r.got, characterID+" "+noticeType+" "+message)
	return nil
}

func TestGemStore_SynthesizeGem(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	charRepo := newMockCharacterRepo()

	char := corecharacter.Character{ID: "char_1", PlayerID: "p1", Name: "Hero", JobLevel: 10, Money: 10000}
	charRepo.characters[char.ID] = char

	svc, err := gemstore.NewService(catalog, charRepo, gemstore.WithTransactionProvider(txtest.Passthrough{}), testGemStoreRunner(t, charRepo, txtest.Passthrough{}), gemstore.WithGemBoxRepository(newMockGemBoxRepo()))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()

	// Buy 2 x gem_atk_1 ("攻撃の宝珠Ⅰ") into Gem Box
	_, err = svc.BuyGem(ctx, "char_1", "gem_atk_1")
	if err != nil {
		t.Fatalf("BuyGem 1 failed: %v", err)
	}
	_, err = svc.BuyGem(ctx, "char_1", "gem_atk_1")
	if err != nil {
		t.Fatalf("BuyGem 2 failed: %v", err)
	}

	// 1. Success synthesis: 攻撃の宝珠Ⅱ = 攻撃の宝珠Ⅰ × 攻撃の宝珠Ⅰ (recipe_atk_2)
	res, err := svc.SynthesizeGem(ctx, "char_1", "recipe_atk_2")
	if err != nil {
		t.Fatalf("expected SynthesizeGem success, got: %v", err)
	}
	if res.CreatedGem.ID != "gem_atk_2" {
		t.Errorf("expected created gem_atk_2, got %s", res.CreatedGem.ID)
	}
	if len(res.GemBox.Items) != 1 {
		t.Errorf("expected 1 item in gem box (the synthesized gem), got %d", len(res.GemBox.Items))
	}

	// 2. Failure: Insufficient materials (now only has gem_atk_2)
	_, err = svc.SynthesizeGem(ctx, "char_1", "recipe_atk_2")
	if err == nil {
		t.Error("expected error due to insufficient materials, got nil")
	}

	// 3. Failure: Invalid recipe ID
	_, err = svc.SynthesizeGem(ctx, "char_1", "invalid_recipe")
	if err != gemstore.ErrRecipeNotFound {
		t.Errorf("expected ErrRecipeNotFound, got: %v", err)
	}
}

func TestGemStore_SynthesizeGem_Depot_StackedMaterial(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	charRepo := newMockCharacterRepo()

	depotRepo := newMockDepotRepo()

	char := corecharacter.Character{ID: "char_depot_synth", PlayerID: "p1", Name: "Hero", JobLevel: 10, Money: 10000}
	charRepo.characters[char.ID] = char

	dep, err := depot.NewDepotWithCapacity(char.ID, 0, 0, 0)
	if err != nil {
		t.Fatalf("NewDepot failed: %v", err)
	}
	// Add 5 x gem_atk_1 ("攻撃の宝珠Ⅰ") stacked in depot
	dep.Items = append(dep.Items, coreitem.Instance{
		ID:           "depot-gem-atk-1",
		DefinitionID: "gem_atk_1",
		Quantity:     5,
	})
	_ = depotRepo.Save(context.Background(), dep)

	svc, err := gemstore.NewService(
		catalog,
		charRepo,
		gemstore.WithTransactionProvider(txtest.Passthrough{}),
		testGemStoreRunner(t, charRepo, txtest.Passthrough{}),
		gemstore.WithGemBoxRepository(newMockGemBoxRepo()),
		gemstore.WithDepotRepository(depotRepo),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	ctx := context.Background()

	// 1. Synthesize recipe_atk_2: requires 2 x "攻撃の宝珠Ⅰ".
	// Both should be consumed from the single stacked slot in depot (5 -> 3).
	res, err := svc.SynthesizeGem(ctx, char.ID, "recipe_atk_2")
	if err != nil {
		t.Fatalf("SynthesizeGem failed: %v", err)
	}
	if res.CreatedGem.ID != "gem_atk_2" {
		t.Errorf("expected created gem_atk_2, got %s", res.CreatedGem.ID)
	}

	// Verify depot still contains remaining 3 items
	dep, err = depotRepo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatalf("FindByCharacterID failed: %v", err)
	}
	if len(dep.Items) != 1 {
		t.Fatalf("expected 1 item slot in depot, got %d", len(dep.Items))
	}
	if dep.Items[0].Quantity != 3 {
		t.Errorf("expected 3 remaining in depot stack, got %d", dep.Items[0].Quantity)
	}

	// 2. Synthesize recipe_atk_2 second time (3 -> 1).
	res2, err := svc.SynthesizeGem(ctx, char.ID, "recipe_atk_2")
	if err != nil {
		t.Fatalf("second SynthesizeGem failed: %v", err)
	}
	if res2.CreatedGem.ID != "gem_atk_2" {
		t.Errorf("expected created gem_atk_2, got %s", res2.CreatedGem.ID)
	}
	dep, _ = depotRepo.FindByCharacterID(ctx, char.ID)
	if len(dep.Items) != 1 || dep.Items[0].Quantity != 1 {
		t.Fatalf("expected 1 item with quantity 1 in depot, got %+v", dep.Items)
	}

	// 3. Attempt third synthesis: depot only has 1, requires 2 -> fails with ErrInsufficientMaterials
	_, err = svc.SynthesizeGem(ctx, char.ID, "recipe_atk_2")
	if !errors.Is(err, gemstore.ErrInsufficientMaterials) {
		t.Errorf("expected ErrInsufficientMaterials, got %v", err)
	}
}

func TestGemStore_AppraiseItem_RequiresDepotItem(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	charRepo := newMockCharacterRepo()

	char := corecharacter.Character{ID: "char_1", PlayerID: "p1", Name: "Hero"}
	charRepo.characters[char.ID] = char

	itemProvider := &mockItemProvider{
		items: map[string]coreitem.Definition{
			"unidentified_glowing_orb": {ID: "unidentified_glowing_orb", Name: "光る宝珠"},
			"iron_sword":               {ID: "iron_sword", Name: "鉄の剣"},
		},
	}

	svc, err := gemstore.NewService(
		catalog,
		charRepo,
		gemstore.WithTransactionProvider(txtest.Passthrough{}),
		testGemStoreRunner(t, charRepo, txtest.Passthrough{}),
		gemstore.WithGemBoxRepository(newMockGemBoxRepo()),
		gemstore.WithDepotRepository(newMockDepotRepo()),
		gemstore.WithItemDefinitionProvider(itemProvider),
		gemstore.WithRandomSource(fixedRandomSource{value: 0}),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	for _, target := range []string{"hand-orb", "hand-sword", "光る宝珠"} {
		if _, err := svc.AppraiseItem(context.Background(), "char_1", target); !errors.Is(err, gemstore.ErrItemNotOwned) {
			t.Fatalf("AppraiseItem(%q) error = %v, want ErrItemNotOwned", target, err)
		}
	}
}

func TestGemStore_AppraiseItem_FromDepot(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	charRepo := newMockCharacterRepo()

	depotRepo := newMockDepotRepo()
	boxRepo := newMockGemBoxRepo()

	char := corecharacter.Character{ID: "char_depot_appraise", PlayerID: "p1", Name: "Hero", JobLevel: 10}
	charRepo.characters[char.ID] = char

	itemProvider := &mockItemProvider{
		items: map[string]coreitem.Definition{
			"unidentified_glowing_orb": {ID: "unidentified_glowing_orb", Name: "光る宝珠"},
			"iron_sword":               {ID: "iron_sword", Name: "鉄の剣"},
		},
	}

	// Depot with stacked unidentified orb (qty 3) and normal sword
	dep, _ := depot.NewDepotWithCapacity(char.ID, 0, 0, 0)
	dep.Items = append(dep.Items,
		coreitem.Instance{ID: "depot_orb_stack", DefinitionID: "unidentified_glowing_orb", Quantity: 3},
		coreitem.Instance{ID: "depot_sword", DefinitionID: "iron_sword", Quantity: 1},
	)
	_ = depotRepo.Save(context.Background(), dep)

	svc, err := gemstore.NewService(
		catalog,
		charRepo,
		gemstore.WithTransactionProvider(txtest.Passthrough{}),
		testGemStoreRunner(t, charRepo, txtest.Passthrough{}),
		gemstore.WithGemBoxRepository(boxRepo),
		gemstore.WithDepotRepository(depotRepo),
		gemstore.WithItemDefinitionProvider(itemProvider),
		gemstore.WithRandomSource(fixedRandomSource{value: 0}), // index 0 in 光る宝珠 pool -> gem_sky_atk_1
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()

	// 1. Appraise unidentified orb from Depot -> converts to Gem, decrements stack (3 -> 2)
	resOrb, err := svc.AppraiseItem(ctx, char.ID, "depot_orb_stack")
	if err != nil {
		t.Fatalf("expected AppraiseItem success on depot orb, got: %v", err)
	}
	if !resOrb.IsGem {
		t.Errorf("expected IsGem to be true")
	}
	if resOrb.IdentifiedGem == nil || resOrb.IdentifiedGem.ID != "gem_sky_atk_1" {
		t.Errorf("expected revealed gem_sky_atk_1, got %+v", resOrb.IdentifiedGem)
	}

	// Verify Gem Box has the gem
	box, err := svc.GetGemBox(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetGemBox failed: %v", err)
	}
	if len(box.Items) != 1 || box.Items[0].DefinitionID != "gem_sky_atk_1" {
		t.Errorf("expected gem_sky_atk_1 in gem box, got %+v", box.Items)
	}

	// Verify Depot stack was decremented from 3 to 2
	updatedDepot, _ := depotRepo.FindByCharacterID(ctx, char.ID)
	var foundOrb *coreitem.Instance
	for _, it := range updatedDepot.Items {
		if it.ID == "depot_orb_stack" {
			inst := it
			foundOrb = &inst
			break
		}
	}
	if foundOrb == nil || foundOrb.Quantity != 2 {
		t.Fatalf("expected depot orb stack to have quantity 2, got %+v", foundOrb)
	}

	// 2. Appraise regular item from Depot -> reveals name without consuming
	resSword, err := svc.AppraiseItem(ctx, char.ID, "depot_sword")
	if err != nil {
		t.Fatalf("expected AppraiseItem success on depot sword, got: %v", err)
	}
	if resSword.IsGem {
		t.Errorf("expected IsGem to be false for sword")
	}
	if resSword.IdentifiedName != "鉄の剣" || resSword.ItemName != "鉄の剣" {
		t.Errorf("expected identified name 鉄の剣, got %s", resSword.IdentifiedName)
	}

	// Verify sword still exists in Depot
	updatedDepot, _ = depotRepo.FindByCharacterID(ctx, char.ID)
	foundSword := false
	for _, it := range updatedDepot.Items {
		if it.ID == "depot_sword" {
			foundSword = true
			break
		}
	}
	if !foundSword {
		t.Errorf("expected depot sword to remain unconsumed")
	}

	// 3. A full Gem Box still receives the appraised gem (gem_store.cgi:374 send_gem)
	curBox, _ := svc.GetGemBox(ctx, char.ID)
	// Add dummy items until box is full
	for len(curBox.Items) < curBox.Capacity {
		dummy, _ := coreitem.NewInstance("gem_sky_atk_1", 1)
		_ = curBox.AddItem(dummy)
	}
	_ = boxRepo.Save(ctx, curBox)

	if _, err = svc.AppraiseItem(ctx, char.ID, "depot_orb_stack"); err != nil {
		t.Fatalf("appraisal into full gem box: %v", err)
	}
	if overBox, _ := svc.GetGemBox(ctx, char.ID); len(overBox.Items) != curBox.Capacity+1 {
		t.Errorf("gem box = %d gems, want %d", len(overBox.Items), curBox.Capacity+1)
	}
	depotAfterFull, _ := depotRepo.FindByCharacterID(ctx, char.ID)
	for _, it := range depotAfterFull.Items {
		if it.ID == "depot_orb_stack" && it.Quantity != 1 {
			t.Errorf("expected one orb consumed, got quantity %d", it.Quantity)
		}
	}

	// 4. Test consuming last item in Depot slot (qty 1 -> slot removed)
	// Reset gem box with free space
	curBox.Items = curBox.Items[:1]
	_ = boxRepo.Save(ctx, curBox)

	// Set orb quantity to 1 in depot
	singleDep, _ := depotRepo.FindByCharacterID(ctx, char.ID)
	for i, it := range singleDep.Items {
		if it.ID == "depot_orb_stack" {
			singleDep.Items[i].Quantity = 1
			break
		}
	}
	_ = depotRepo.Save(ctx, singleDep)

	resLastOrb, err := svc.AppraiseItem(ctx, char.ID, "depot_orb_stack")
	if err != nil {
		t.Fatalf("expected appraisal of last orb to succeed, got %v", err)
	}
	if !resLastOrb.IsGem {
		t.Errorf("expected IsGem to be true")
	}

	// Verify slot is completely removed from depot
	depotAfterLast, _ := depotRepo.FindByCharacterID(ctx, char.ID)
	for _, it := range depotAfterLast.Items {
		if it.ID == "depot_orb_stack" {
			t.Errorf("expected depot_orb_stack slot to be removed, but still present: %+v", it)
		}
	}
}

func TestGemStore_AppraiseItem_AllOrbs_AllCandidateOutcomes(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	orbs := []string{
		"光る宝珠",
		"ひび割れた宝珠",
		"多彩色の宝珠",
		"黒ずんだ宝珠",
		"妖しい宝珠",
	}

	for _, orbName := range orbs {
		gemIDs, ok := catalog.GetOrbCandidateGemIDs(orbName)
		if !ok || len(gemIDs) == 0 {
			t.Fatalf("expected non-empty candidate pool for %s", orbName)
		}

		for idx, expectedGemID := range gemIDs {
			charRepo := newMockCharacterRepo()

			char := corecharacter.Character{ID: "char_test", PlayerID: "p_test", Name: "Tester"}
			charRepo.characters[char.ID] = char

			itemProvider := &mockItemProvider{
				items: map[string]coreitem.Definition{
					"orb_item": {ID: "orb_item", Name: orbName},
				},
			}

			orbInst, _ := coreitem.NewInstance("orb_item", 1)
			depots := depotHolding("char_test", orbInst)

			svc, err := gemstore.NewService(
				catalog,
				charRepo,
				gemstore.WithTransactionProvider(txtest.Passthrough{}),
				testGemStoreRunner(t, charRepo, txtest.Passthrough{}),
				gemstore.WithGemBoxRepository(newMockGemBoxRepo()),
				gemstore.WithDepotRepository(depots),
				gemstore.WithItemDefinitionProvider(itemProvider),
				gemstore.WithRandomSource(fixedRandomSource{value: idx}),
			)
			if err != nil {
				t.Fatalf("failed to create service: %v", err)
			}

			res, err := svc.AppraiseItem(context.Background(), "char_test", orbInst.ID)
			if err != nil {
				t.Fatalf("orb %s index %d: unexpected error: %v", orbName, idx, err)
			}
			if !res.IsGem {
				t.Fatalf("orb %s index %d: expected IsGem to be true", orbName, idx)
			}
			if res.IdentifiedGem == nil || res.IdentifiedGem.ID != expectedGemID {
				t.Errorf("orb %s index %d: expected gem %s, got %+v", orbName, idx, expectedGemID, res.IdentifiedGem)
			}
		}
	}
}

func TestGemStore_AppraiseItem_RandomSourceError(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	charRepo := newMockCharacterRepo()

	char := corecharacter.Character{ID: "char_1", PlayerID: "p1", Name: "Hero"}
	charRepo.characters[char.ID] = char

	itemProvider := &mockItemProvider{
		items: map[string]coreitem.Definition{
			"orb_item": {ID: "orb_item", Name: "光る宝珠"},
		},
	}

	orbInst, _ := coreitem.NewInstance("orb_item", 1)
	depots := depotHolding("char_1", orbInst)

	svc, err := gemstore.NewService(
		catalog,
		charRepo,
		gemstore.WithTransactionProvider(txtest.Passthrough{}),
		testGemStoreRunner(t, charRepo, txtest.Passthrough{}),
		gemstore.WithGemBoxRepository(newMockGemBoxRepo()),
		gemstore.WithDepotRepository(depots),
		gemstore.WithItemDefinitionProvider(itemProvider),
		gemstore.WithRandomSource(errRandomSource{}),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	_, err = svc.AppraiseItem(context.Background(), "char_1", orbInst.ID)
	if err == nil {
		t.Fatal("expected error from errRandomSource, got nil")
	}
}

func TestGemStore_AppraiseItem_Concurrency(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	const workerCount = 20
	errChan := make(chan error, workerCount)

	for i := 0; i < workerCount; i++ {
		go func(workerID int) {
			charRepo := newMockCharacterRepo()

			charID := fmt.Sprintf("char_%d", workerID)
			char := corecharacter.Character{ID: charID, PlayerID: "p", Name: "Worker"}
			charRepo.characters[charID] = char

			itemProvider := &mockItemProvider{
				items: map[string]coreitem.Definition{
					"orb": {ID: "orb", Name: "多彩色の宝珠"},
				},
			}

			orbInst, _ := coreitem.NewInstance("orb", 1)
			depots := depotHolding(charID, orbInst)

			eco, err := economy.NewService(charRepo, noopInventoryRepo{}, economy.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				errChan <- err
				return
			}
			svc, err := gemstore.NewService(
				catalog,
				charRepo,
				gemstore.WithTransactionProvider(txtest.Passthrough{}),
				gemstore.WithTransactionRunner(eco),
				gemstore.WithGemBoxRepository(newMockGemBoxRepo()),
				gemstore.WithDepotRepository(depots),
				gemstore.WithItemDefinitionProvider(itemProvider),
				gemstore.WithRandomSource(gemstore.DefaultRandomSource()),
			)
			if err != nil {
				errChan <- err
				return
			}

			res, err := svc.AppraiseItem(context.Background(), charID, orbInst.ID)
			if err != nil {
				errChan <- err
				return
			}
			if !res.IsGem || res.IdentifiedGem == nil {
				errChan <- errors.New("expected valid gem result in concurrency test")
				return
			}
			errChan <- nil
		}(i)
	}

	for i := 0; i < workerCount; i++ {
		if err := <-errChan; err != nil {
			t.Errorf("worker failed: %v", err)
		}
	}
}

func TestCatalog_OrbAppraisalPools(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	pools := catalog.GetOrbAppraisalPools()
	if len(pools) != 5 {
		t.Fatalf("expected 5 orb pools, got %d", len(pools))
	}

	expectedPoolCounts := map[string]int{
		"光る宝珠":    34,
		"ひび割れた宝珠": 45,
		"多彩色の宝珠":  17,
		"黒ずんだ宝珠":  15,
		"妖しい宝珠":   16,
	}

	for orbName, expectedCount := range expectedPoolCounts {
		if !catalog.IsUnidentifiedOrb(orbName) {
			t.Errorf("expected %s to be recognized as unidentified orb", orbName)
		}

		gemIDs, ok := catalog.GetOrbCandidateGemIDs(orbName)
		if !ok {
			t.Errorf("expected candidate gem IDs for %s", orbName)
		}
		if len(gemIDs) != expectedCount {
			t.Errorf("orb %s: expected %d total expanded entries, got %d", orbName, expectedCount, len(gemIDs))
		}
	}

	if catalog.IsUnidentifiedOrb("普通の剣") {
		t.Error("expected 普通の剣 not to be recognized as unidentified orb")
	}
}

func TestGemStore_GetCatalogAndRecipes(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	charRepo := newMockCharacterRepo()

	svc, err := gemstore.NewService(catalog, charRepo, gemstore.WithTransactionProvider(txtest.Passthrough{}), testGemStoreRunner(t, charRepo, txtest.Passthrough{}), gemstore.WithGemBoxRepository(newMockGemBoxRepo()))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// Check catalog filtering by level
	gemsLv1 := svc.GetCatalog(1)
	gemsLv50 := svc.GetCatalog(50)
	gemsLv100 := svc.GetCatalog(100)

	if len(gemsLv1) >= len(gemsLv50) || len(gemsLv50) >= len(gemsLv100) {
		t.Errorf("expected increasing gem counts: lv1=%d, lv50=%d, lv100=%d",
			len(gemsLv1), len(gemsLv50), len(gemsLv100))
	}

	// Check recipes
	recipes := svc.GetRecipes()
	if len(recipes) < 50 {
		t.Errorf("expected at least 50 recipes, got %d", len(recipes))
	}
}

type mockTxProvider struct {
	mu sync.Mutex
}

func (m *mockTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	type inTxKey struct{}
	if ctx.Value(inTxKey{}) != nil {
		return fn(ctx)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return fn(context.WithValue(ctx, inTxKey{}, struct{}{}))
}

type orderTrackingCharRepo struct {
	*mockCharacterRepo
	lockOrder *[]string
}

func (r *orderTrackingCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	*r.lockOrder = append(*r.lockOrder, "characters")
	return r.mockCharacterRepo.FindByIDForUpdate(ctx, id)
}

type mockGemBoxRepo struct {
	mu    sync.RWMutex
	boxes map[string]gemstore.GemBox
}

func newMockGemBoxRepo() *mockGemBoxRepo {
	return &mockGemBoxRepo{boxes: make(map[string]gemstore.GemBox)}
}

func (m *mockGemBoxRepo) FindByCharacterID(ctx context.Context, id string) (gemstore.GemBox, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.boxes[id]
	if !ok {
		return gemstore.GemBox{}, gemstore.ErrGemBoxNotFound
	}
	return b, nil
}

func (m *mockGemBoxRepo) FindByCharacterIDForUpdate(ctx context.Context, id string) (gemstore.GemBox, error) {
	return m.FindByCharacterID(ctx, id)
}

func (m *mockGemBoxRepo) Save(ctx context.Context, box gemstore.GemBox) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.boxes[box.CharacterID] = box
	return nil
}

type orderTrackingGemBoxRepo struct {
	*mockGemBoxRepo
	lockOrder *[]string
}

func (r *orderTrackingGemBoxRepo) FindByCharacterIDForUpdate(ctx context.Context, id string) (gemstore.GemBox, error) {
	*r.lockOrder = append(*r.lockOrder, "character_gem_boxes")
	return r.mockGemBoxRepo.FindByCharacterIDForUpdate(ctx, id)
}

func TestService_SellGem_LockHierarchy(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load default catalog: %v", err)
	}
	charRepo := newMockCharacterRepo()

	boxRepo := newMockGemBoxRepo()
	var lockOrder []string

	trackedCharRepo := &orderTrackingCharRepo{mockCharacterRepo: charRepo, lockOrder: &lockOrder}
	trackedBoxRepo := &orderTrackingGemBoxRepo{mockGemBoxRepo: boxRepo, lockOrder: &lockOrder}

	tx := &mockTxProvider{}
	svc, err := gemstore.NewService(catalog, trackedCharRepo,
		gemstore.WithGemBoxRepository(trackedBoxRepo),
		gemstore.WithTransactionProvider(tx),
		testGemStoreRunner(t, trackedCharRepo, tx),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	char := corecharacter.Character{ID: "char-lock-test", Name: "LockTester", JobLevel: 10, Level: 10, Money: 1000}
	charRepo.characters[char.ID] = char

	gemInst, _ := coreitem.NewInstance("gem_atk_1", 1)
	_ = boxRepo.Save(context.Background(), gemstore.GemBox{
		CharacterID: char.ID,
		Capacity:    10,
		Items:       []coreitem.Instance{gemInst},
	})

	_, err = svc.SellGem(context.Background(), char.ID, gemInst.ID)
	if err != nil {
		t.Fatalf("SellGem failed: %v", err)
	}

	if len(lockOrder) < 2 {
		t.Fatalf("expected at least 2 lock acquisitions, got %v", lockOrder)
	}
	if lockOrder[0] != "characters" {
		t.Errorf("lock hierarchy violation in SellGem: expected 'characters' locked first, got %v", lockOrder)
	}
	if lockOrder[1] != "character_gem_boxes" {
		t.Errorf("lock hierarchy violation in SellGem: expected 'character_gem_boxes' locked second, got %v", lockOrder)
	}
}

func TestService_Concurrent_SellGem_And_BuyGem(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load default catalog: %v", err)
	}
	charRepo := newMockCharacterRepo()

	boxRepo := newMockGemBoxRepo()

	tx := &mockTxProvider{}
	svc, err := gemstore.NewService(catalog, charRepo,
		gemstore.WithGemBoxRepository(boxRepo),
		gemstore.WithTransactionProvider(tx),
		testGemStoreRunner(t, charRepo, tx),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	char := corecharacter.Character{ID: "char-concurrent-test", Name: "ConcurrentTrader", JobLevel: 20, Level: 10, Money: 50000}
	charRepo.characters[char.ID] = char

	gemInst, _ := coreitem.NewInstance("gem_atk_1", 1)
	_ = boxRepo.Save(context.Background(), gemstore.GemBox{
		CharacterID: char.ID,
		Capacity:    100,
		Items:       []coreitem.Instance{gemInst},
	})

	var wg sync.WaitGroup
	numOps := 10
	errs := make(chan error, numOps*2)

	for i := 0; i < numOps; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := svc.BuyGem(context.Background(), char.ID, "gem_atk_1")
			errs <- err
		}()
		go func() {
			defer wg.Done()
			_, err := svc.SellGem(context.Background(), char.ID, gemInst.ID)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil && !errors.Is(err, gemstore.ErrItemNotOwned) {
			t.Errorf("unexpected error in concurrent Buy/Sell: %v", err)
		}
	}
}
