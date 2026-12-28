package altar

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
)

type mockCharRepo struct {
	chars map[string]corecharacter.Character
}

func (m *mockCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *mockCharRepo) Update(_ context.Context, c corecharacter.Character) error {
	m.chars[c.ID] = c
	return nil
}

type mockInvRepo struct {
	invs map[string]coreinventory.Inventory
}

func (m *mockInvRepo) FindByCharacterIDForUpdate(_ context.Context, characterID string) (coreinventory.Inventory, error) {
	inv, ok := m.invs[characterID]
	if !ok {
		newInv, _ := coreinventory.New(characterID)
		m.invs[characterID] = newInv
		return newInv, nil
	}
	return inv, nil
}

func (m *mockInvRepo) Save(_ context.Context, inv coreinventory.Inventory) error {
	m.invs[inv.CharacterID] = inv
	return nil
}

type mockDepotRepo struct {
	depots map[string]depot.Depot
}

func (m *mockDepotRepo) FindByCharacterIDForUpdate(_ context.Context, characterID string) (depot.Depot, error) {
	d, ok := m.depots[characterID]
	if !ok {
		return depot.Depot{}, depot.ErrNotFound
	}
	return d, nil
}

func (m *mockDepotRepo) Save(_ context.Context, dep depot.Depot) error {
	m.depots[dep.CharacterID] = dep
	return nil
}

type mockAltarRepo struct {
	awakenings []RamiaAwakening
}

func (m *mockAltarRepo) SaveAwakening(_ context.Context, a RamiaAwakening) error {
	m.awakenings = append(m.awakenings, a)
	return nil
}

func (m *mockAltarRepo) GetLatestAwakening(_ context.Context) (*RamiaAwakening, error) {
	if len(m.awakenings) == 0 {
		return nil, nil
	}
	return &m.awakenings[len(m.awakenings)-1], nil
}

type mockTxProvider struct{}

func (m *mockTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type mockItemDefProvider struct {
	defs map[string]coreitem.Definition
}

func (m *mockItemDefProvider) FindByID(id string) (coreitem.Definition, error) {
	def, ok := m.defs[id]
	if !ok {
		return coreitem.Definition{}, coreitem.ErrDefinitionNotFound
	}
	return def, nil
}

type mockCollector struct {
	recorded []string
	calls    []string
	err      error
}

func (m *mockCollector) RecordHeldItems(_ context.Context, _ string, inv coreinventory.Inventory, _ ...map[string]string) ([]string, error) {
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

func setupTestService(t *testing.T) (*Service, *mockCharRepo, *mockInvRepo, *mockDepotRepo, *mockAltarRepo, *mockCollector) {
	charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
	invRepo := &mockInvRepo{invs: make(map[string]coreinventory.Inventory)}
	depotRepo := &mockDepotRepo{depots: make(map[string]depot.Depot)}
	altarRepo := &mockAltarRepo{}
	collector := &mockCollector{}
	itemDefs := &mockItemDefProvider{
		defs: map[string]coreitem.Definition{
			ItemMirrorOfTruth:  {ID: ItemMirrorOfTruth, Name: "真実の鏡"},
			ItemMadamsInvite:   {ID: ItemMadamsInvite, Name: "マダムの招待状"},
			ItemTreasureMap:    {ID: ItemTreasureMap, Name: "宝の地図"},
			ItemLampOfDarkness: {ID: ItemLampOfDarkness, Name: "闇のランプ"},
		},
	}
	txProvider := &mockTxProvider{}

	svc, err := NewService(
		charRepo,
		invRepo,
		depotRepo,
		altarRepo,
		itemDefs,
		txProvider,
		WithCollectionRecorder(collector),
		WithNowFunc(func() time.Time {
			return time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
		}),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}
	return svc, charRepo, invRepo, depotRepo, altarRepo, collector
}

func TestNewServiceRequiresDependencies(t *testing.T) {
	base, _, _, _, _, _ := setupTestService(t)
	for name, drop := range map[string]Option{
		"characters":       func(s *Service) { s.chars = nil },
		"inventories":      func(s *Service) { s.invs = nil },
		"depots":           func(s *Service) { s.depots = nil },
		"altars":           func(s *Service) { s.altars = nil },
		"item definitions": func(s *Service) { s.itemDefs = nil },
		"transactions":     func(s *Service) { s.txProvider = nil },
		"collection":       WithCollectionRecorder(nil),
	} {
		_, err := NewService(base.chars, base.invs, base.depots, base.altars, base.itemDefs, base.txProvider, WithCollectionRecorder(base.collector), drop)
		if !errors.Is(err, ErrNilDependency) {
			t.Errorf("without %s: err = %v, want %v", name, err, ErrNilDependency)
		}
	}
}

func TestGetStatusProgression(t *testing.T) {
	svc, charRepo, _, _, _, _ := setupTestService(t)
	ctx := context.Background()

	c, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	c.ID = "char-1"
	charRepo.chars[c.ID] = c

	// 1. Initial: 0 orbs
	status, err := svc.GetStatus(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if status.OrbCount != 0 || status.HasAllOrbs || status.RamiaAwakened || status.RamiaPresent || status.AvailableItems == nil {
		t.Fatalf("unexpected initial status: %+v", status)
	}

	// 2. All 6 orbs offered
	c.Orb = "srbgyp"
	charRepo.chars[c.ID] = c
	status, err = svc.GetStatus(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if status.OrbCount != 6 || !status.HasAllOrbs || status.RamiaAwakened {
		t.Fatalf("unexpected all orbs status: %+v", status)
	}

	// 3. Ramia awakened
	c.Orb = "G"
	charRepo.chars[c.ID] = c
	status, err = svc.GetStatus(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !status.RamiaAwakened {
		t.Fatalf("expected RamiaAwakened to be true")
	}
	if len(status.AvailableItems) != 4 {
		t.Fatalf("expected 4 available items, got %d", len(status.AvailableItems))
	}
}

func TestPrayInsufficientOrbs(t *testing.T) {
	svc, charRepo, _, _, _, _ := setupTestService(t)
	ctx := context.Background()

	c, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	c.ID = "char-1"
	c.Orb = "srb" // only 3 orbs
	charRepo.chars[c.ID] = c

	_, err := svc.Pray(ctx, "char-1")
	if !errors.Is(err, ErrInsufficientOrbs) {
		t.Fatalf("expected ErrInsufficientOrbs, got %v", err)
	}
}

func TestPraySuccessAwakensRamia(t *testing.T) {
	svc, charRepo, _, _, altarRepo, _ := setupTestService(t)
	ctx := context.Background()

	c, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	c.ID = "char-1"
	c.Orb = "srbgyp" // all 6 orbs
	charRepo.chars[c.ID] = c

	res, err := svc.Pray(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected pray error: %v", err)
	}
	if !res.RamiaAwakened {
		t.Fatalf("unexpected pray result: %+v", res)
	}

	// Character orb should now be "G"
	updatedChar := charRepo.chars["char-1"]
	if updatedChar.Orb != "G" {
		t.Fatalf("expected character orb 'G', got %q", updatedChar.Orb)
	}

	// AltarRepo should have awakening
	if len(altarRepo.awakenings) != 1 {
		t.Fatalf("expected 1 awakening, got %d", len(altarRepo.awakenings))
	}
	awakening := altarRepo.awakenings[0]
	if awakening.CharacterID != "char-1" || awakening.CharacterName != "Hero" {
		t.Fatalf("unexpected awakening record: %+v", awakening)
	}

	// GetStatus should now show RamiaPresent
	status, err := svc.GetStatus(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !status.RamiaPresent || status.AwakenedBy != "Hero" {
		t.Fatalf("expected RamiaPresent by Hero, got %+v", status)
	}
}

func TestWishNotAwakened(t *testing.T) {
	svc, charRepo, _, _, _, _ := setupTestService(t)
	ctx := context.Background()

	c, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	c.ID = "char-1"
	c.Orb = "srbgyp" // 6 orbs but not prayed yet
	charRepo.chars[c.ID] = c

	_, err := svc.Wish(ctx, "char-1", ItemMirrorOfTruth)
	if !errors.Is(err, ErrRamiaNotAwakened) {
		t.Fatalf("expected ErrRamiaNotAwakened, got %v", err)
	}
}

func TestWishInvalidItem(t *testing.T) {
	svc, charRepo, _, _, _, _ := setupTestService(t)
	ctx := context.Background()

	c, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	c.ID = "char-1"
	c.Orb = "G"
	charRepo.chars[c.ID] = c

	_, err := svc.Wish(ctx, "char-1", "invalid-item")
	if !errors.Is(err, ErrInvalidWishItem) {
		t.Fatalf("expected ErrInvalidWishItem, got %v", err)
	}
}

func TestWishDeliveredToInventory(t *testing.T) {
	svc, charRepo, invRepo, _, _, collector := setupTestService(t)
	ctx := context.Background()

	c, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	c.ID = "char-1"
	c.Orb = "G"
	charRepo.chars[c.ID] = c

	// Inventory is empty (len == 0 < maxInvCap 1)
	res, err := svc.Wish(ctx, "char-1", ItemMirrorOfTruth)
	if err != nil {
		t.Fatalf("unexpected wish error: %v", err)
	}
	if res.DeliveredTo != "inventory" || res.ItemID != ItemMirrorOfTruth || !slices.Equal(res.Registered, []string{ItemMirrorOfTruth}) {
		t.Fatalf("unexpected wish result: %+v", res)
	}

	// Verify inventory received item
	inv := invRepo.invs["char-1"]
	if len(inv.Items) != 1 || inv.Items[0].DefinitionID != ItemMirrorOfTruth {
		t.Fatalf("expected inventory to have %s, got %+v", ItemMirrorOfTruth, inv.Items)
	}

	// Verify collector recorded
	if len(collector.recorded) != 1 || collector.recorded[0] != ItemMirrorOfTruth {
		t.Fatalf("expected collector to record %s, got %+v", ItemMirrorOfTruth, collector.recorded)
	}

	// Verify orbs cleared
	updatedChar := charRepo.chars["char-1"]
	if updatedChar.Orb != "" {
		t.Fatalf("expected cleared orb, got %q", updatedChar.Orb)
	}
}

func TestWishDeliveredToDepotWhenInventoryFull(t *testing.T) {
	svc, charRepo, invRepo, depotRepo, _, _ := setupTestService(t)
	ctx := context.Background()

	c, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	c.ID = "char-1"
	c.Orb = "G"
	charRepo.chars[c.ID] = c

	// Pre-fill inventory so len == 1 (== maxInvCap)
	inv, _ := coreinventory.New("char-1")
	dummy, _ := coreitem.NewInstance("item-001", 1)
	_ = inv.Add(dummy)
	invRepo.invs["char-1"] = inv

	res, err := svc.Wish(ctx, "char-1", ItemTreasureMap)
	if err != nil {
		t.Fatalf("unexpected wish error: %v", err)
	}
	if res.DeliveredTo != "depot" || res.ItemID != ItemTreasureMap || res.CharacterName != "Hero" {
		t.Fatalf("unexpected wish result: %+v", res)
	}

	// Inventory still has only dummy item
	if len(invRepo.invs["char-1"].Items) != 1 {
		t.Fatalf("expected inventory to remain 1 item")
	}

	// Depot should have received ItemTreasureMap
	dep := depotRepo.depots["char-1"]
	if len(dep.Items) != 1 || dep.Items[0].DefinitionID != ItemTreasureMap {
		t.Fatalf("expected depot to have %s, got %+v", ItemTreasureMap, dep.Items)
	}

	// Verify orbs cleared
	updatedChar := charRepo.chars["char-1"]
	if updatedChar.Orb != "" {
		t.Fatalf("expected cleared orb, got %q", updatedChar.Orb)
	}
}

func TestWishDeliveredToDepot_RefreshesCapacityWithJobLevelAndOverDepot(t *testing.T) {
	svc, charRepo, invRepo, depotRepo, _, _ := setupTestService(t)
	ctx := context.Background()

	c, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	c.ID = "char-lv12"
	c.Orb = "G"
	c.JobLevel = 12
	c.OverDepot = 1
	charRepo.chars[c.ID] = c

	// Pre-fill inventory so wish must go to depot
	inv, _ := coreinventory.New(c.ID)
	dummy, _ := coreitem.NewInstance("item-001", 1)
	_ = inv.Add(dummy)
	invRepo.invs[c.ID] = inv

	// Case 1: Existing depot with stale capacity 5 and ExDepot = 1
	existingDepot, _ := depot.NewDepotWithCapacity(c.ID, 0, 0, 0)
	existingDepot.ExDepot = 1
	existingDepot.Capacity = 5
	depotRepo.depots[c.ID] = existingDepot

	res, err := svc.Wish(ctx, c.ID, ItemTreasureMap)
	if err != nil {
		t.Fatalf("unexpected wish error: %v", err)
	}
	if res.DeliveredTo != "depot" {
		t.Fatalf("expected delivered to depot, got %s", res.DeliveredTo)
	}

	dep := depotRepo.depots[c.ID]
	// JobLevel 12 (65) + ExDepot 1 (5) + OverDepot 1 (50) = 120
	expectedCap := depot.CalculateCapacity(12, 1, 1)
	if dep.Capacity != expectedCap {
		t.Errorf("expected refreshed depot capacity %d, got %d", expectedCap, dep.Capacity)
	}

	// Case 2: No existing depot -> created with JobLevel 12 and OverDepot 1
	c2, _ := corecharacter.NewWithOptions("Hero2", "job-01", "m", nil)
	c2.ID = "char-lv12-fresh"
	c2.Orb = "G"
	c2.JobLevel = 12
	c2.OverDepot = 1
	charRepo.chars[c2.ID] = c2

	inv2, _ := coreinventory.New(c2.ID)
	_ = inv2.Add(dummy)
	invRepo.invs[c2.ID] = inv2

	res2, err := svc.Wish(ctx, c2.ID, ItemTreasureMap)
	if err != nil {
		t.Fatalf("unexpected wish error: %v", err)
	}
	if res2.DeliveredTo != "depot" {
		t.Fatalf("expected delivered to depot, got %s", res2.DeliveredTo)
	}

	dep2 := depotRepo.depots[c2.ID]
	expectedCap2 := depot.CalculateCapacity(12, 0, 1) // 65 + 50 = 115
	if dep2.Capacity != expectedCap2 {
		t.Errorf("expected newly created depot capacity %d, got %d", expectedCap2, dep2.Capacity)
	}
}

func TestAltarEligibilityAfterOrbReplacement(t *testing.T) {
	svc, charRepo, _, _, _, _ := setupTestService(t)
	ctx := context.Background()

	// Initial: character had already awakened Ramia (Orb = "G")
	c, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	c.ID = "char-1"
	c.Orb = "G"
	charRepo.chars[c.ID] = c

	// With "G", character cannot pray: legacy offers only ＠ねがう.
	_, err := svc.Pray(ctx, "char-1")
	if !errors.Is(err, ErrRamiaAwakened) {
		t.Fatalf("expected ErrRamiaAwakened before wish, got %v", err)
	}
	// Home offerings may add all six runes after G; prayer stays rejected.
	c.Orb = "Gsrbgyp"
	charRepo.chars[c.ID] = c
	if _, err := svc.Pray(ctx, "char-1"); !errors.Is(err, ErrRamiaAwakened) || charRepo.chars[c.ID].Orb != "Gsrbgyp" {
		t.Fatalf("expected ErrRamiaAwakened and unchanged orbs, got %v / %q", err, charRepo.chars[c.ID].Orb)
	}
	c.Orb = "G"

	// Receive 6 orbs via SetAllOrbs (replaces existing state, clearing G)
	c.SetAllOrbs()
	charRepo.chars[c.ID] = c

	// 1. Post-replacement status check
	status, err := svc.GetStatus(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected status error: %v", err)
	}
	if !status.HasAllOrbs || status.OrbCount != 6 || status.RamiaAwakened {
		t.Fatalf("expected 6 orbs, not awakened, got %+v", status)
	}

	// 2. Travel item wish is NOT eligible yet (Ramia not awakened)
	_, err = svc.Wish(ctx, "char-1", ItemMirrorOfTruth)
	if !errors.Is(err, ErrRamiaNotAwakened) {
		t.Fatalf("expected ErrRamiaNotAwakened, got %v", err)
	}

	// 3. Pray is eligible and succeeds
	prayRes, err := svc.Pray(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected pray error: %v", err)
	}
	if !prayRes.RamiaAwakened {
		t.Fatalf("unexpected pray result: %+v", prayRes)
	}

	// 4. After prayer, character now has "G"
	updatedChar := charRepo.chars["char-1"]
	if updatedChar.Orb != "G" || !updatedChar.IsRamiaAwakened() {
		t.Fatalf("expected Orb to be 'G', got %q", updatedChar.Orb)
	}

	// 5. Pray again should now fail (Ramia is awakened)
	_, err = svc.Pray(ctx, "char-1")
	if !errors.Is(err, ErrRamiaAwakened) {
		t.Fatalf("expected ErrRamiaAwakened after pray, got %v", err)
	}

	// 6. Travel item wish is now eligible and succeeds
	wishRes, err := svc.Wish(ctx, "char-1", ItemMirrorOfTruth)
	if err != nil {
		t.Fatalf("unexpected wish error: %v", err)
	}
	if wishRes.DeliveredTo != "inventory" || wishRes.ItemID != ItemMirrorOfTruth {
		t.Fatalf("unexpected wish result: %+v", wishRes)
	}

	// 7. After wish, orbs are cleared
	clearedChar := charRepo.chars["char-1"]
	if clearedChar.Orb != "" || clearedChar.OrbCount() != 0 || clearedChar.IsRamiaAwakened() {
		t.Fatalf("expected cleared orb, got %q", clearedChar.Orb)
	}
}

func TestWish_PropagatesCollectionError(t *testing.T) {
	svc, charRepo, _, _, _, collector := setupTestService(t)
	ctx := context.Background()

	colErr := errors.New("altar collection failure")
	collector.err = colErr

	charRepo.chars["char-1"] = corecharacter.Character{
		ID:   "char-1",
		Name: "Hero",
		Orb:  "G",
	}

	_, err := svc.Wish(ctx, "char-1", ItemMirrorOfTruth)
	if !errors.Is(err, colErr) {
		t.Fatalf("expected collection error %v, got: %v", colErr, err)
	}
}

func TestWish_RecordsItemID(t *testing.T) {
	svc, charRepo, _, _, _, collector := setupTestService(t)
	ctx := context.Background()

	charRepo.chars["char-1"] = corecharacter.Character{
		ID:   "char-1",
		Name: "Hero",
		Orb:  "G",
	}

	if _, err := svc.Wish(ctx, "char-1", ItemMirrorOfTruth); err != nil {
		t.Fatalf("Wish failed: %v", err)
	}
	if len(collector.calls) != 1 || collector.calls[0] != ItemMirrorOfTruth {
		t.Fatalf("recorded = %+v, want itemID=%s", collector.calls, ItemMirrorOfTruth)
	}
}

func TestWish_RegistersAllHeldItemsAndSkipsDepotDelivery(t *testing.T) {
	svc, charRepo, invRepo, _, _, collector := setupTestService(t)
	ctx := context.Background()

	charRepo.chars["char-held"] = corecharacter.Character{
		ID:   "char-held",
		Name: "Hero",
		Orb:  "G",
	}
	inv, err := coreinventory.New("char-held")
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
	invRepo.invs["char-held"] = inv

	res, err := svc.Wish(ctx, "char-held", ItemMirrorOfTruth)
	if err != nil {
		t.Fatalf("Wish failed: %v", err)
	}
	if res.DeliveredTo != "inventory" {
		t.Fatalf("DeliveredTo = %q, want inventory", res.DeliveredTo)
	}
	want := []string{"weapon-01", ItemMirrorOfTruth}
	if !slices.Equal(collector.calls, want) {
		t.Fatalf("recorded = %v, want %v", collector.calls, want)
	}

	// With tool hand occupied, wish delivers to Depot and registers nothing.
	collector.calls = nil
	char := charRepo.chars["char-held"]
	char.Orb = "G"
	charRepo.chars["char-held"] = char
	res2, err := svc.Wish(ctx, "char-held", ItemTreasureMap)
	if err != nil {
		t.Fatalf("second Wish failed: %v", err)
	}
	if res2.DeliveredTo != "depot" {
		t.Fatalf("DeliveredTo = %q, want depot", res2.DeliveredTo)
	}
	if len(collector.calls) != 0 {
		t.Fatalf("depot delivery must register nothing, got %v", collector.calls)
	}
}
