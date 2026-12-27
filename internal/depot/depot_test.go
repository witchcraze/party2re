package depot

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
)

type memoryDepotRepo struct {
	mu          sync.Mutex
	depots      map[string]Depot
	remittances []Remittance
}

func newMemoryDepotRepo() *memoryDepotRepo {
	return &memoryDepotRepo{depots: make(map[string]Depot)}
}

func (r *memoryDepotRepo) AddRemittance(_ context.Context, value Remittance) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.remittances = append(r.remittances, value)
	return nil
}

func (r *memoryDepotRepo) ListRemittances(_ context.Context, characterID string) ([]Remittance, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Remittance
	for _, v := range r.remittances {
		if v.CharacterID == characterID {
			out = append(out, v)
		}
	}
	return out, nil
}

func (r *memoryDepotRepo) SetRemittanceAmount(_ context.Context, characterID, remittanceID string, amount int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, v := range r.remittances {
		if v.ID == remittanceID && v.CharacterID == characterID {
			if amount == 0 {
				r.remittances = append(r.remittances[:i], r.remittances[i+1:]...)
			} else {
				r.remittances[i].Amount = amount
			}
			return nil
		}
	}
	return errors.New("remittance not found")
}

func (r *memoryDepotRepo) FindByCharacterID(_ context.Context, characterID string) (Depot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.depots[characterID]
	if !ok {
		return Depot{}, ErrNotFound
	}
	return d, nil
}

func (r *memoryDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (Depot, error) {
	return r.FindByCharacterID(ctx, characterID)
}

func (r *memoryDepotRepo) Save(_ context.Context, value Depot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.depots[value.CharacterID] = value
	return nil
}

type memoryCharRepo struct {
	mu         sync.Mutex
	characters map[string]corecharacter.Character
}

func newMemoryCharRepo() *memoryCharRepo {
	return &memoryCharRepo{characters: make(map[string]corecharacter.Character)}
}

func (r *memoryCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (r *memoryCharRepo) FindByName(_ context.Context, name string) (corecharacter.Character, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.characters {
		if c.Name == name {
			return c, nil
		}
	}
	return corecharacter.Character{}, corecharacter.ErrNotFound
}

func (r *memoryCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return r.FindByID(ctx, id)
}

func (r *memoryCharRepo) Update(_ context.Context, character corecharacter.Character) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.characters[character.ID] = character
	return nil
}

type memoryInvRepo struct {
	mu          sync.Mutex
	inventories map[string]coreinventory.Inventory
}

func newMemoryInvRepo() *memoryInvRepo {
	return &memoryInvRepo{inventories: make(map[string]coreinventory.Inventory)}
}

func (r *memoryInvRepo) FindByCharacterID(_ context.Context, characterID string) (coreinventory.Inventory, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	inv, ok := r.inventories[characterID]
	if !ok {
		return coreinventory.New(characterID)
	}
	return inv, nil
}

func (r *memoryInvRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	return r.FindByCharacterID(ctx, characterID)
}

func (r *memoryInvRepo) Save(_ context.Context, inventory coreinventory.Inventory) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inventories[inventory.CharacterID] = inventory
	return nil
}

type memoryTxProvider struct{}

func (p *memoryTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type memoryItemCatalog struct {
	items map[string]item.Definition
}

func newMemoryItemCatalog() *memoryItemCatalog {
	c := &memoryItemCatalog{items: make(map[string]item.Definition)}
	defWeapon := item.Definition{ID: "wea-01", Name: "Iron Sword", Price: 1000, Slot: item.SlotMainHand}
	defShield := item.Definition{ID: "arm-01", Name: "Iron Shield", Price: 800, Slot: item.SlotOffHand}
	defPotion := item.Definition{ID: "item-001", Name: "Herb", Price: 100}
	defHerb2 := item.Definition{ID: "item-002", Name: "Herb 2", Price: 100}
	defCanonicalWeapon := item.Definition{ID: "weapon-01", Name: "Canonical Sword", Price: 1000, Slot: item.SlotMainHand}
	c.items[defHerb2.ID] = defHerb2
	c.items[defCanonicalWeapon.ID] = defCanonicalWeapon
	c.items[defWeapon.ID] = defWeapon
	c.items[defShield.ID] = defShield
	c.items[defPotion.ID] = defPotion
	return c
}

func (c *memoryItemCatalog) FindByID(id string) (item.Definition, error) {
	def, ok := c.items[id]
	if !ok {
		return item.Definition{}, errors.New("item not found")
	}
	return def, nil
}

type memoryCollectionRecorder struct {
	mu       sync.Mutex
	recorded []string
	calls    []string
	err      error
}

func (m *memoryCollectionRecorder) RecordHeldItems(_ context.Context, _ string, inv coreinventory.Inventory, _ ...map[string]string) ([]string, error) {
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

func TestCalculateCapacity(t *testing.T) {
	tests := []struct {
		name      string
		jobLv     int
		exDepot   int
		overDepot int
		want      int
	}{
		{"Initial state (all zero)", 0, 0, 0, 5},
		{"JobLv 1", 1, 0, 0, 10},
		{"JobLv 2", 2, 0, 0, 15},
		{"JobLv 28", 28, 0, 0, 145},
		{"JobLv 29 (cap at 150)", 29, 0, 0, 150},
		{"JobLv 100", 100, 0, 0, 150},
		{"ExDepot 1", 0, 1, 0, 10},
		{"ExDepot 20 (max +100)", 0, 20, 0, 105},
		{"ExDepot 25 (clamped to 20)", 0, 25, 0, 105},
		{"OverDepot 1 (+50)", 0, 0, 1, 55},
		{"OverDepot 5 (max +250)", 0, 0, 5, 255},
		{"OverDepot 10 (clamped to 5)", 0, 0, 10, 255},
		{"Max Theoretical (150 + 100 + 250 = 500)", 29, 20, 5, 500},
		{"Negative numbers clamped", -5, -2, -1, 5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CalculateCapacity(tt.jobLv, tt.exDepot, tt.overDepot)
			if got != tt.want {
				t.Errorf("CalculateCapacity(%d, %d, %d) = %d, want %d", tt.jobLv, tt.exDepot, tt.overDepot, got, tt.want)
			}
		})
	}
}

func TestDepot_RefreshCapacity(t *testing.T) {
	d, err := NewDepotWithCapacity("char-1", 0, 0, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Capacity != MinDepotCapacity {
		t.Errorf("expected initial capacity %d, got %d", MinDepotCapacity, d.Capacity)
	}

	// Refresh with JobLevel 20 -> 20 * 5 + 5 = 105
	d.RefreshCapacity(20, 0)
	if d.Capacity != 105 {
		t.Errorf("expected capacity 105 for JobLevel 20, got %d", d.Capacity)
	}

	// Refresh with OverDepot 2 -> 105 + 100 = 205
	d.RefreshCapacity(20, 2)
	if d.Capacity != 205 {
		t.Errorf("expected capacity 205 for JobLevel 20 + OverDepot 2, got %d", d.Capacity)
	}

	// Refresh with ExDepot 5, JobLevel 30 (clamped to base 150) -> 150 + 25 + 50 = 225
	d.ExDepot = 5
	d.RefreshCapacity(30, 1)
	if d.Capacity != 225 {
		t.Errorf("expected capacity 225, got %d", d.Capacity)
	}
}

func TestExpansionCost(t *testing.T) {
	wantCosts := []int{
		200000, 200000,
		400000, 400000,
		600000, 600000,
		800000, 800000,
		999999, 999999, 999999, 999999, 999999, 999999,
		999999, 999999, 999999, 999999, 999999, 999999,
	}
	for count, want := range wantCosts {
		got, err := ExpansionCost(count)
		if err != nil || got != want {
			t.Errorf("ExpansionCost(%d) = %d, err=%v; want %d", count, got, err, want)
		}
	}
	for _, invalid := range []int{-1, MaxExDepot, MaxExDepot + 1} {
		if _, err := ExpansionCost(invalid); !errors.Is(err, ErrDepotMaxExpanded) {
			t.Errorf("ExpansionCost(%d) err = %v, want ErrDepotMaxExpanded", invalid, err)
		}
	}
}

// TestDepot_AddItem_StackingAndCapacity verifies Issue #452 fix:
// Stacking items merge even when at full capacity; non-stacking items are rejected.
func TestDepot_AddItem_StackingAndCapacity(t *testing.T) {
	dep, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
	dep.Capacity = 2

	itemA, _ := item.NewInstance("item-001", 1)
	itemB, _ := item.NewInstance("item-002", 1)
	itemAExtra, _ := item.NewInstance("item-001", 3)
	itemC, _ := item.NewInstance("item-003", 1)

	// Fill depot to capacity (2/2)
	if err := dep.AddItem(itemA); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := dep.AddItem(itemB); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(dep.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(dep.Items))
	}

	// Issue #452: Adding existing itemA when depot is at full capacity (2/2) MUST succeed!
	if err := dep.AddItem(itemAExtra); err != nil {
		t.Fatalf("expected stacking item to succeed at full capacity, got: %v", err)
	}
	if dep.Items[0].Quantity != 4 {
		t.Errorf("expected quantity 4, got %d", dep.Items[0].Quantity)
	}

	// Adding new non-existing itemC MUST fail with ErrDepotFull
	if err := dep.AddItem(itemC); !errors.Is(err, ErrDepotFull) {
		t.Fatalf("expected ErrDepotFull for new item, got: %v", err)
	}
}

func TestDepot_AddItem_EnhancementLevels(t *testing.T) {
	dep, _ := NewDepotWithCapacity("char-enh-test", 0, 0, 0)
	dep.Capacity = 4

	sword0, _ := item.NewInstanceWithEnhancement("sword-1", 1, 0)
	sword5, _ := item.NewInstanceWithEnhancement("sword-1", 1, 5)
	sword5Second, _ := item.NewInstanceWithEnhancement("sword-1", 1, 5)

	// 1. Add +0 sword
	if err := dep.AddItem(sword0); err != nil {
		t.Fatalf("failed to add +0 sword: %v", err)
	}
	if len(dep.Items) != 1 || dep.Items[0].EnhancementLevel != 0 {
		t.Fatalf("expected 1 item with +0, got %+v", dep.Items)
	}

	// 2. Add +5 sword: MUST NOT collapse into +0 slot
	if err := dep.AddItem(sword5); err != nil {
		t.Fatalf("failed to add +5 sword: %v", err)
	}
	if len(dep.Items) != 2 {
		t.Fatalf("expected 2 distinct slots for +0 and +5 swords, got %d", len(dep.Items))
	}
	if dep.Items[0].EnhancementLevel != 0 || dep.Items[0].Quantity != 1 {
		t.Errorf("slot 0 corrupted: %+v", dep.Items[0])
	}
	if dep.Items[1].EnhancementLevel != 5 || dep.Items[1].Quantity != 1 {
		t.Errorf("slot 1 corrupted: %+v", dep.Items[1])
	}

	// 3. Add second +5 sword: upgraded equipment must NOT merge into existing +5 slot
	if err := dep.AddItem(sword5Second); err != nil {
		t.Fatalf("failed to add second +5 sword: %v", err)
	}
	if len(dep.Items) != 3 {
		t.Fatalf("expected 3 distinct slots, got %d", len(dep.Items))
	}
	if dep.Items[2].EnhancementLevel != 5 || dep.Items[2].Quantity != 1 {
		t.Errorf("slot 2 corrupted: %+v", dep.Items[2])
	}

	// 4. Add unenhanced consumable: should merge with identical unenhanced consumable
	herbA, _ := item.NewInstanceWithEnhancement("herb-1", 2, 0)
	herbB, _ := item.NewInstanceWithEnhancement("herb-1", 3, 0)
	if err := dep.AddItem(herbA); err != nil {
		t.Fatalf("failed to add herbA: %v", err)
	}
	if len(dep.Items) != 4 {
		t.Fatalf("expected 4 slots (3 swords + 1 herb), got %d", len(dep.Items))
	}

	// Depot is now at full capacity (4/4).
	// Adding more unenhanced herbs MUST succeed because they stack into slot 3.
	if err := dep.AddItem(herbB); err != nil {
		t.Fatalf("expected stacking herbB to succeed at full capacity, got %v", err)
	}
	if dep.Items[3].Quantity != 5 {
		t.Errorf("expected herb quantity 5, got %d", dep.Items[3].Quantity)
	}

	// Adding another +5 sword at full capacity MUST fail with ErrDepotFull
	swordExtra, _ := item.NewInstanceWithEnhancement("sword-1", 1, 5)
	if err := dep.AddItem(swordExtra); !errors.Is(err, ErrDepotFull) {
		t.Errorf("expected ErrDepotFull for enhanced equipment at full capacity, got %v", err)
	}
}

// TestDepot_AddItem_EquipmentNeverStacks verifies Issue #563:
// Equipment items (weapons, armor, shields, accessories) must NEVER stack into a single slot
// even if both instances are unenhanced (+0). Each equipment piece occupies an individual slot.
func TestDepot_AddItem_EquipmentNeverStacks(t *testing.T) {
	catalog := newMemoryItemCatalog() // wea-01 (main-hand), arm-01 (off-hand), item-001 (consumable)

	dep, _ := NewDepotWithCapacity("char-equip-stack-test", 0, 0, 0)
	dep.Capacity = 3
	dep.ItemDefs = catalog

	// 1. Add first unenhanced +0 sword (wea-01)
	swordA, _ := item.NewInstanceWithEnhancement("wea-01", 1, 0)
	if err := dep.AddItem(swordA); err != nil {
		t.Fatalf("failed to add first +0 sword: %v", err)
	}
	if len(dep.Items) != 1 {
		t.Fatalf("expected 1 item slot, got %d", len(dep.Items))
	}

	// 2. Add second identical unenhanced +0 sword (wea-01)
	// MUST NOT merge into slot 0! Must create a distinct second slot.
	swordB, _ := item.NewInstanceWithEnhancement("wea-01", 1, 0)
	if err := dep.AddItem(swordB); err != nil {
		t.Fatalf("failed to add second +0 sword: %v", err)
	}
	if len(dep.Items) != 2 {
		t.Fatalf("expected 2 distinct slots for two +0 swords, got %d", len(dep.Items))
	}
	if dep.Items[0].Quantity != 1 || dep.Items[1].Quantity != 1 {
		t.Errorf("expected both swords to have Quantity=1, got slot0=%d, slot1=%d",
			dep.Items[0].Quantity, dep.Items[1].Quantity)
	}

	// 3. Add third identical +0 sword (wea-01) -> fills depot (3/3)
	swordC, _ := item.NewInstanceWithEnhancement("wea-01", 1, 0)
	if err := dep.AddItem(swordC); err != nil {
		t.Fatalf("failed to add third +0 sword: %v", err)
	}
	if len(dep.Items) != 3 {
		t.Fatalf("expected 3 distinct slots, got %d", len(dep.Items))
	}

	// 4. Add fourth identical +0 sword at capacity (3/3) -> MUST fail with ErrDepotFull
	swordD, _ := item.NewInstanceWithEnhancement("wea-01", 1, 0)
	if err := dep.AddItem(swordD); !errors.Is(err, ErrDepotFull) {
		t.Fatalf("expected ErrDepotFull for non-stackable equipment at full capacity, got %v", err)
	}

	// 5. Test with default catalog fallback (without explicit ItemDefs provider set)
	depDefault, _ := NewDepotWithCapacity("char-default-cat", 0, 0, 0)
	depDefault.Capacity = 3

	// "weapon-01" is in embedded default catalog (weapons.json)
	defSword1, _ := item.NewInstance("weapon-01", 1)
	defSword2, _ := item.NewInstance("weapon-01", 1)

	if err := depDefault.AddItem(defSword1); err != nil {
		t.Fatalf("failed to add first default catalog sword: %v", err)
	}
	if err := depDefault.AddItem(defSword2); err != nil {
		t.Fatalf("failed to add second default catalog sword: %v", err)
	}
	if len(depDefault.Items) != 2 {
		t.Fatalf("expected 2 distinct slots for default catalog weapons, got %d", len(depDefault.Items))
	}

	// Consumables ("item-001") in default catalog MUST merge
	herb1, _ := item.NewInstance("item-001", 2)
	herb2, _ := item.NewInstance("item-001", 3)
	if err := depDefault.AddItem(herb1); err != nil {
		t.Fatalf("failed to add first herb: %v", err)
	}
	if len(depDefault.Items) != 3 {
		t.Fatalf("expected 3 slots (2 swords + 1 herb), got %d", len(depDefault.Items))
	}
	// Depot is now at full capacity (3/3). Adding more herbs should merge into slot 2!
	if err := depDefault.AddItem(herb2); err != nil {
		t.Fatalf("expected stacking herb to succeed at full capacity, got %v", err)
	}
	if depDefault.Items[2].Quantity != 5 {
		t.Errorf("expected herb quantity to be 5, got %d", depDefault.Items[2].Quantity)
	}
}

func TestDepositAndWithdrawItem(t *testing.T) {
	ctx := context.Background()
	depotRepo := newMemoryDepotRepo()
	charRepo := newMemoryCharRepo()
	invRepo := newMemoryInvRepo()
	catalog := newMemoryItemCatalog()
	collector := &memoryCollectionRecorder{}

	char, _ := corecharacter.NewWithOptions("ItemColl", "job-01", "m", nil)
	charRepo.characters[char.ID] = char

	inv, _ := coreinventory.New(char.ID)
	potion, _ := item.NewInstance("item-001", 3)
	inv.Items = []item.Instance{potion} // An older inventory can still contain a stack.
	invRepo.inventories[char.ID] = inv

	service, _ := newDepotTestService(
		depotRepo, charRepo, invRepo,
		&memoryTxProvider{},
		WithItemDefinitionProvider(catalog),
		WithCollectionRecorder(collector),
	)

	// Deposit potion (leaves inventory empty)
	dep, err := service.DepositItem(ctx, char.ID, potion.ID)
	if err != nil {
		t.Fatalf("DepositItem error: %v", err)
	}
	if len(dep.Items) != 1 || dep.Items[0].DefinitionID != "item-001" {
		t.Fatalf("unexpected depot items: %#v", dep.Items)
	}

	// Withdraw potion (succeeds into empty inventory: moves 1 unit to hand with a new ID, leaves 2 in depot)
	dep, _, err = service.WithdrawItem(ctx, char.ID, potion.ID)
	if err != nil {
		t.Fatalf("WithdrawItem error: %v", err)
	}
	if len(dep.Items) != 1 || dep.Items[0].ID != potion.ID || dep.Items[0].Quantity != 2 {
		t.Fatalf("expected 1 depot stack with ID=%s Quantity=2, got %#v", potion.ID, dep.Items)
	}
	currentInv, err := invRepo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatalf("FindByCharacterID error: %v", err)
	}
	if len(currentInv.Items) != 1 || currentInv.Items[0].DefinitionID != "item-001" || currentInv.Items[0].Quantity != 1 || currentInv.Items[0].ID == potion.ID {
		t.Fatalf("expected 1 inventory item with Quantity=1 and new ID, got %#v", currentInv.Items)
	}

	// Verify collection was recorded on withdrawal
	if len(collector.recorded) != 1 || collector.recorded[0] != "item-001" || !slices.Equal(dep.Registered, collector.recorded) {
		t.Errorf("expected item-001 recorded in collection, got %v", collector.recorded)
	}

	// Redeposit the withdrawn unit, then withdraw the remaining 3 units one by one
	dep, err = service.DepositItem(ctx, char.ID, currentInv.Items[0].ID)
	if err != nil {
		t.Fatalf("DepositItem redeposit error: %v", err)
	}
	if len(dep.Items) != 1 || dep.Items[0].ID != potion.ID || dep.Items[0].Quantity != 3 {
		t.Fatalf("expected redeposited unit to merge into stack of 3, got %#v", dep.Items)
	}

	// Withdraw from stack of 1 moves the row keeping its ID
	singleItem, _ := item.NewInstance("item-002", 1)
	dep.Items = []item.Instance{singleItem}
	_ = depotRepo.Save(ctx, dep.Depot)
	dep, _, err = service.WithdrawItem(ctx, char.ID, singleItem.ID)
	if err != nil {
		t.Fatalf("WithdrawItem N=1 error: %v", err)
	}
	if len(dep.Items) != 0 {
		t.Fatalf("expected depot items count = 0 for N=1, got %d", len(dep.Items))
	}
	currentInv, _ = invRepo.FindByCharacterID(ctx, char.ID)
	if len(currentInv.Items) != 1 || currentInv.Items[0].ID != singleItem.ID || currentInv.Items[0].Quantity != 1 {
		t.Fatalf("expected N=1 withdrawal to keep row ID=%s Quantity=1, got %#v", singleItem.ID, currentInv.Items)
	}
}

func TestWithdrawItem_PropagatesCollectionError(t *testing.T) {
	ctx := context.Background()
	depotRepo := newMemoryDepotRepo()
	charRepo := newMemoryCharRepo()
	invRepo := newMemoryInvRepo()
	catalog := newMemoryItemCatalog()
	colErr := errors.New("depot collection failure")
	collector := &memoryCollectionRecorder{err: colErr}

	char, _ := corecharacter.NewWithOptions("ItemColl", "job-01", "m", nil)
	charRepo.characters[char.ID] = char

	dep, _ := NewDepotWithCapacity(char.ID, 0, 0, 0)
	potion, _ := item.NewInstance("item-001", 3)
	_ = dep.AddItem(potion)
	_ = depotRepo.Save(ctx, dep)

	inv, _ := coreinventory.New(char.ID)
	invRepo.inventories[char.ID] = inv

	service, _ := newDepotTestService(
		depotRepo, charRepo, invRepo,
		&memoryTxProvider{},
		WithItemDefinitionProvider(catalog),
		WithCollectionRecorder(collector),
	)

	_, _, err := service.WithdrawItem(ctx, char.ID, potion.ID)
	if !errors.Is(err, colErr) {
		t.Fatalf("expected collection error %v, got: %v", colErr, err)
	}
}

func TestDepositAndWithdrawItem_EnhancedEquipment(t *testing.T) {
	ctx := context.Background()
	depotRepo := newMemoryDepotRepo()
	charRepo := newMemoryCharRepo()
	invRepo := newMemoryInvRepo()
	catalog := newMemoryItemCatalog()

	char, _ := corecharacter.NewWithOptions("BsCust", "job-01", "m", nil)
	charRepo.characters[char.ID] = char

	inv, _ := coreinventory.New(char.ID)
	sword0, _ := item.NewInstanceWithEnhancement("weapon-01", 1, 0)
	sword7, _ := item.NewInstanceWithEnhancement("weapon-01", 1, 7)
	if err := inv.Add(sword0); err != nil {
		t.Fatal(err)
	}
	invRepo.inventories[char.ID] = inv

	service, _ := newDepotTestService(
		depotRepo, charRepo, invRepo,
		&memoryTxProvider{},
		WithItemDefinitionProvider(catalog),
	)

	// Deposit +0 sword
	dep, err := service.DepositItem(ctx, char.ID, sword0.ID)
	if err != nil {
		t.Fatalf("DepositItem sword0 error: %v", err)
	}
	if len(dep.Items) != 1 || dep.Items[0].EnhancementLevel != 0 {
		t.Fatalf("unexpected depot state after sword0: %+v", dep.Items)
	}

	// Deposit +7 sword
	inv, err = invRepo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.Add(sword7); err != nil {
		t.Fatal(err)
	}
	if err := invRepo.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}
	dep, err = service.DepositItem(ctx, char.ID, sword7.ID)
	if err != nil {
		t.Fatalf("DepositItem sword7 error: %v", err)
	}
	// Verify depot now has 2 distinct slots preserving enhancement levels
	if len(dep.Items) != 2 {
		t.Fatalf("expected 2 distinct slots in depot, got %d", len(dep.Items))
	}
	if dep.Items[0].EnhancementLevel != 0 || dep.Items[0].Quantity != 1 {
		t.Errorf("slot 0 corrupted: %+v", dep.Items[0])
	}
	if dep.Items[1].EnhancementLevel != 7 || dep.Items[1].Quantity != 1 {
		t.Errorf("slot 1 corrupted: %+v", dep.Items[1])
	}

	// Withdraw the +7 sword
	dep, _, err = service.WithdrawItem(ctx, char.ID, sword7.ID)
	if err != nil {
		t.Fatalf("WithdrawItem sword7 error: %v", err)
	}
	if len(dep.Items) != 1 || dep.Items[0].EnhancementLevel != 0 {
		t.Fatalf("expected 1 item with +0 remaining in depot, got %+v", dep.Items)
	}

	// Verify inventory now has the +7 sword restored
	currentInv, _ := invRepo.FindByCharacterID(ctx, char.ID)
	withdrawnInst, found := currentInv.Find(sword7.ID)
	if !found {
		t.Fatalf("expected sword7 in inventory, not found")
	}
	if withdrawnInst.EnhancementLevel != 7 {
		t.Errorf("expected withdrawn sword to have enhancement level 7, got %d", withdrawnInst.EnhancementLevel)
	}
}

func TestSellItemAndBatch(t *testing.T) {
	ctx := context.Background()
	depotRepo := newMemoryDepotRepo()
	charRepo := newMemoryCharRepo()
	invRepo := newMemoryInvRepo()
	catalog := newMemoryItemCatalog()

	char, _ := corecharacter.NewWithOptions("Seller", "job-01", "m", nil)
	char.Money = 100
	charRepo.characters[char.ID] = char

	service, _ := newDepotTestService(depotRepo, charRepo, invRepo, &memoryTxProvider{}, WithItemDefinitionProvider(catalog))

	dep, _ := NewDepotWithCapacity(char.ID, 0, 0, 0)
	sword, _ := item.NewInstance("wea-01", 1)     // Price 1000 -> 50% = 500
	shield, _ := item.NewInstance("arm-01", 1)    // Price 800 -> 50% = 400
	potions, _ := item.NewInstance("item-001", 2) // Price 100 -> 50% = 50 * 2 = 100
	_ = dep.AddItem(sword)
	_ = dep.AddItem(shield)
	_ = dep.AddItem(potions)
	_ = depotRepo.Save(ctx, dep)

	// Single item sell: sword
	sold, earned, err := service.SellItem(ctx, char.ID, sword.ID)
	dep = sold.Depot
	if err != nil {
		t.Fatalf("SellItem error: %v", err)
	}
	if earned != 500 {
		t.Errorf("expected earned 500, got %d", earned)
	}
	updatedChar, _ := charRepo.FindByID(ctx, char.ID)
	if updatedChar.Money != 600 {
		t.Errorf("expected char money 600, got %d", updatedChar.Money)
	}
	if len(dep.Items) != 2 {
		t.Errorf("expected 2 items remaining, got %d", len(dep.Items))
	}

	// Batch sell: shield and potions
	sold, batchEarned, err := service.SellItems(ctx, char.ID, []string{shield.ID, potions.ID})
	dep = sold.Depot
	if err != nil {
		t.Fatalf("SellItems error: %v", err)
	}
	if batchEarned != 500 { // 400 + 100
		t.Errorf("expected batchEarned 500, got %d", batchEarned)
	}
	if !reflect.DeepEqual(sold.Sales, []Sale{{Name: "Iron Shield", Price: 400}, {Name: "Herb", Price: 100}}) {
		t.Errorf("sales = %+v", sold.Sales)
	}
	updatedChar, _ = charRepo.FindByID(ctx, char.ID)
	if updatedChar.Money != 1100 {
		t.Errorf("expected char money 1100, got %d", updatedChar.Money)
	}
	if len(dep.Items) != 0 {
		t.Errorf("expected depot items empty, got %d", len(dep.Items))
	}
}

func TestExpand(t *testing.T) {
	ctx := context.Background()
	depotRepo := newMemoryDepotRepo()
	charRepo := newMemoryCharRepo()
	invRepo := newMemoryInvRepo()

	char, _ := corecharacter.NewWithOptions("Expander", "job-01", "m", nil)
	char.Money = 500000 // 500k G
	charRepo.characters[char.ID] = char

	service, _ := newDepotTestService(depotRepo, charRepo, invRepo, &memoryTxProvider{})

	// First expansion: costs 200k G
	dep, err := service.Expand(ctx, char.ID)
	if err != nil {
		t.Fatalf("Expand error: %v", err)
	}
	if dep.ExDepot != 1 {
		t.Errorf("expected ExDepot 1, got %d", dep.ExDepot)
	}
	if dep.Capacity != 10 { // base 5 + 1*5 = 10
		t.Errorf("expected capacity 10, got %d", dep.Capacity)
	}
	updatedChar, _ := charRepo.FindByID(ctx, char.ID)
	if updatedChar.Money != 300000 {
		t.Errorf("expected money 300000, got %d", updatedChar.Money)
	}

	// Second expansion: costs 200k G
	dep, err = service.Expand(ctx, char.ID)
	if err != nil {
		t.Fatalf("second Expand error: %v", err)
	}
	if dep.ExDepot != 2 || dep.Capacity != 15 {
		t.Errorf("expected ExDepot 2, capacity 15, got %d, %d", dep.ExDepot, dep.Capacity)
	}

	// Third expansion: costs 400k G, but character only has 100k G -> fails
	_, err = service.Expand(ctx, char.ID)
	if !errors.Is(err, ErrInsufficientFunds) {
		t.Errorf("expected ErrInsufficientFunds, got %v", err)
	}
}

func TestSendMoneyAndItem(t *testing.T) {
	ctx := context.Background()
	depotRepo := newMemoryDepotRepo()
	charRepo := newMemoryCharRepo()
	invRepo := newMemoryInvRepo()
	txProv := &memoryTxProvider{}

	sender, _ := corecharacter.NewWithOptions("Sender", "job-01", "m", nil)
	sender.Money = 1000
	charRepo.characters[sender.ID] = sender

	recipient, _ := corecharacter.NewWithOptions("Recip", "job-01", "m", nil)
	recipient.Money = 50
	charRepo.characters[recipient.ID] = recipient

	inv, _ := coreinventory.New(sender.ID)
	sword, _ := item.NewInstance("wea-01", 1)
	_ = inv.Add(sword)
	invRepo.inventories[sender.ID] = inv

	service, _ := newDepotTestService(depotRepo, charRepo, invRepo, txProv, WithRemittanceRepository(depotRepo))

	// Send money
	_, err := service.SendMoney(ctx, sender.ID, recipient.Name, 300)
	if err != nil {
		t.Fatalf("SendMoney error: %v", err)
	}
	upSender, _ := charRepo.FindByID(ctx, sender.ID)
	upRecipient, _ := charRepo.FindByID(ctx, recipient.ID)
	held, _ := service.PendingRemittances(ctx, recipient.ID)
	if upSender.Money != 700 || upRecipient.Money != 50 || len(held) != 1 || held[0].Amount != 300 || held[0].SenderName != "Sender" {
		t.Errorf("sender %d, recipient %d, held %+v", upSender.Money, upRecipient.Money, held)
	}

	// Send item
	_, err = service.SendItem(ctx, sender.ID, recipient.Name, sword.ID)
	if err != nil {
		t.Fatalf("SendItem error: %v", err)
	}

	// Verify item removed from sender inventory
	upInv, _ := invRepo.FindByCharacterID(ctx, sender.ID)
	if len(upInv.Items) != 0 {
		t.Errorf("expected sender inventory empty, got %d", len(upInv.Items))
	}

	// Verify item added to recipient depot
	recDep, _ := depotRepo.FindByCharacterID(ctx, recipient.ID)
	if len(recDep.Items) != 1 || recDep.Items[0].DefinitionID != "wea-01" {
		t.Errorf("expected sword in recipient depot, got %#v", recDep.Items)
	}
}

// depot.cgi:349-353 rejects a full recipient before gold and items alike.
func TestSendToFullRecipientDepotIsRejected(t *testing.T) {
	ctx := context.Background()
	depotRepo := newMemoryDepotRepo()
	charRepo := newMemoryCharRepo()
	invRepo := newMemoryInvRepo()
	sender, _ := corecharacter.NewWithOptions("Sender", "job-01", "m", nil)
	sender.Money = 1000
	charRepo.characters[sender.ID] = sender
	recipient, _ := corecharacter.NewWithOptions("Recip", "job-01", "m", nil)
	charRepo.characters[recipient.ID] = recipient
	inv, _ := coreinventory.New(sender.ID)
	herb := item.Instance{ID: "herb", DefinitionID: "item-001", Quantity: 1}
	_ = inv.Add(herb)
	invRepo.inventories[sender.ID] = inv
	full, _ := NewDepotWithCapacity(recipient.ID, 0, 0, 0)
	for i := 0; i < full.Capacity; i++ {
		full.Items = append(full.Items, item.Instance{ID: "row-" + strconv.Itoa(i), DefinitionID: "item-00" + strconv.Itoa(i+1), Quantity: 1})
	}
	_ = depotRepo.Save(ctx, full)
	service, _ := newDepotTestService(depotRepo, charRepo, invRepo, &memoryTxProvider{}, WithRemittanceRepository(depotRepo))

	if _, err := service.SendMoney(ctx, sender.ID, recipient.Name, 100); !errors.Is(err, ErrRecipientDepotFull) {
		t.Fatalf("gold to full depot: %v", err)
	}
	// item-001 already has a stack, which does not bypass the check.
	if _, err := service.SendItem(ctx, sender.ID, recipient.Name, herb.ID); !errors.Is(err, ErrRecipientDepotFull) {
		t.Fatalf("stackable item to full depot: %v", err)
	}
	upSender, _ := charRepo.FindByID(ctx, sender.ID)
	recDep, _ := depotRepo.FindByCharacterID(ctx, recipient.ID)
	if held, _ := service.PendingRemittances(ctx, recipient.ID); upSender.Money != 1000 || recDep.Quantity("item-001") != 1 || len(held) != 0 {
		t.Fatal("rejected sends must not move assets")
	}
}

func TestDepot_ConsumeOne(t *testing.T) {
	d, err := NewDepotWithCapacity("char-1", 0, 0, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	d.Items = []item.Instance{
		{ID: "inst-1", DefinitionID: "itm-herb", Quantity: 3},
		{ID: "inst-2", DefinitionID: "wea-sword", Quantity: 1},
	}

	// Consume 1 from stacking item (3 -> 2)
	consumed, err := d.ConsumeOne("inst-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if consumed.Quantity != 1 || consumed.DefinitionID != "itm-herb" {
		t.Errorf("expected consumed quantity 1, got %d", consumed.Quantity)
	}
	if d.Items[0].Quantity != 2 {
		t.Errorf("expected remaining quantity 2, got %d", d.Items[0].Quantity)
	}

	// Consume remaining 1 from non-stacking item (removes item)
	consumed, err = d.ConsumeOne("inst-2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if consumed.ID != "inst-2" {
		t.Errorf("expected inst-2, got %s", consumed.ID)
	}
	if len(d.Items) != 1 {
		t.Errorf("expected 1 item left in depot, got %d", len(d.Items))
	}

	// Consume non-existent item
	_, err = d.ConsumeOne("missing")
	if !errors.Is(err, ErrItemNotFound) {
		t.Errorf("expected ErrItemNotFound, got %v", err)
	}
}

func TestDepot_Consume_MultiQuantityAndPurge(t *testing.T) {
	d, _ := NewDepotWithCapacity("char-consume-test", 0, 0, 0)
	d.Items = []item.Instance{
		{ID: "herb-stack", DefinitionID: "item-001", Quantity: 10, EnhancementLevel: 0},
		{ID: "sword-slot", DefinitionID: "wea-01", Quantity: 1, EnhancementLevel: 3},
	}

	// 1. Partial consume (10 -> 6, consumed 4)
	consumed, err := d.Consume("herb-stack", 4)
	if err != nil {
		t.Fatalf("Consume(4) failed: %v", err)
	}
	if consumed.Quantity != 4 || consumed.DefinitionID != "item-001" {
		t.Errorf("expected consumed quantity 4, got %+v", consumed)
	}
	if d.Items[0].Quantity != 6 {
		t.Errorf("expected remaining quantity 6, got %d", d.Items[0].Quantity)
	}

	// 2. Reject invalid quantity <= 0
	if _, err := d.Consume("herb-stack", 0); !errors.Is(err, ErrInvalidQuantity) {
		t.Errorf("expected ErrInvalidQuantity for 0, got %v", err)
	}
	if _, err := d.Consume("herb-stack", -2); !errors.Is(err, ErrInvalidQuantity) {
		t.Errorf("expected ErrInvalidQuantity for negative qty, got %v", err)
	}

	// 3. Reject excess quantity (> 6)
	if _, err := d.Consume("herb-stack", 7); !errors.Is(err, ErrInvalidQuantity) {
		t.Errorf("expected ErrInvalidQuantity for excess quantity, got %v", err)
	}
	if d.Items[0].Quantity != 6 {
		t.Errorf("slot quantity must remain intact after failed consume, got %d", d.Items[0].Quantity)
	}

	// 4. Exact exhaustion (consume remaining 6 -> slot removed)
	consumed, err = d.Consume("herb-stack", 6)
	if err != nil {
		t.Fatalf("Consume(6) failed: %v", err)
	}
	if consumed.Quantity != 6 {
		t.Errorf("expected consumed quantity 6, got %d", consumed.Quantity)
	}
	if len(d.Items) != 1 || d.Items[0].ID != "sword-slot" {
		t.Fatalf("expected only sword-slot left in depot, got %+v", d.Items)
	}

	// 5. Consume missing item
	if _, err := d.Consume("herb-stack", 1); !errors.Is(err, ErrItemNotFound) {
		t.Errorf("expected ErrItemNotFound, got %v", err)
	}

	// 6. PurgeSlot unconditionally removes sword-slot
	purged, err := d.PurgeSlot("sword-slot")
	if err != nil || purged.ID != "sword-slot" {
		t.Fatalf("PurgeSlot failed: err=%v, purged=%+v", err, purged)
	}
	if len(d.Items) != 0 {
		t.Errorf("expected depot to be empty after PurgeSlot, got %d", len(d.Items))
	}

	// 7. PurgeSlot removes whole stacked slot regardless of quantity
	d.Items = []item.Instance{{ID: "bulk-herb", DefinitionID: "item-001", Quantity: 99}}
	removed, err := d.PurgeSlot("bulk-herb")
	if err != nil || removed.Quantity != 99 || len(d.Items) != 0 {
		t.Errorf("PurgeSlot stacked failed: err=%v, removed=%+v, remaining=%d", err, removed, len(d.Items))
	}
}

func TestFindOrCreate(t *testing.T) {
	ctx := context.Background()

	t.Run("creates new depot when not found and sets dynamic capacity", func(t *testing.T) {
		repo := newMemoryDepotRepo()
		char := corecharacter.Character{
			ID:        "char-new",
			JobLevel:  5,
			OverDepot: 1,
		}

		dep, err := FindOrCreate(ctx, repo, char)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if dep.CharacterID != "char-new" {
			t.Errorf("expected CharacterID char-new, got %s", dep.CharacterID)
		}
		expectedCap := CalculateCapacity(5, 0, 1) // 5*5+5 + 0 + 50 = 80
		if dep.Capacity != expectedCap {
			t.Errorf("expected capacity %d, got %d", expectedCap, dep.Capacity)
		}
		if len(dep.Items) != 0 {
			t.Errorf("expected empty items, got %d", len(dep.Items))
		}
	})

	t.Run("loads existing depot and refreshes capacity", func(t *testing.T) {
		repo := newMemoryDepotRepo()
		// Existing depot with initial capacity 5 and 1 expansion
		existing := Depot{
			CharacterID: "char-existing",
			ExDepot:     1,
			Capacity:    5,
			Items: []item.Instance{
				{ID: "item-1", DefinitionID: "herb", Quantity: 1},
			},
		}
		_ = repo.Save(ctx, existing)

		char := corecharacter.Character{
			ID:        "char-existing",
			JobLevel:  20,
			OverDepot: 2,
		}

		dep, err := FindOrCreate(ctx, repo, char)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if dep.CharacterID != "char-existing" {
			t.Errorf("expected CharacterID char-existing, got %s", dep.CharacterID)
		}
		if len(dep.Items) != 1 {
			t.Errorf("expected 1 item, got %d", len(dep.Items))
		}
		// Refreshed: jobLv 20 -> 20*5+5=105, exDepot 1 -> 5, overDepot 2 -> 100 => 210
		expectedCap := CalculateCapacity(20, 1, 2)
		if dep.Capacity != expectedCap {
			t.Errorf("expected refreshed capacity %d, got %d", expectedCap, dep.Capacity)
		}
	})

	t.Run("returns error when repo is nil", func(t *testing.T) {
		char := corecharacter.Character{ID: "char-1"}
		_, err := FindOrCreate(ctx, nil, char)
		if err == nil {
			t.Fatal("expected error for nil repo, got nil")
		}
	})

	t.Run("returns error when character ID is empty", func(t *testing.T) {
		repo := newMemoryDepotRepo()
		char := corecharacter.Character{ID: ""}
		_, err := FindOrCreate(ctx, repo, char)
		if !errors.Is(err, ErrInvalidCharacterID) {
			t.Fatalf("expected ErrInvalidCharacterID, got %v", err)
		}
	})

	t.Run("propagates repository error", func(t *testing.T) {
		repo := &errDepotFinder{err: errors.New("db disconnected")}
		char := corecharacter.Character{ID: "char-err"}
		_, err := FindOrCreate(ctx, repo, char)
		if err == nil || !strings.Contains(err.Error(), "db disconnected") {
			t.Fatalf("expected db disconnected error, got %v", err)
		}
	})
}

type errDepotFinder struct {
	err error
}

func (e *errDepotFinder) FindByCharacterIDForUpdate(_ context.Context, _ string) (Depot, error) {
	return Depot{}, e.err
}

func TestWithdrawItem_RecordsItemID(t *testing.T) {
	ctx := context.Background()
	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatalf("DefaultCatalog failed: %v", err)
	}
	depotRepo := newMemoryDepotRepo()
	charRepo := newMemoryCharRepo()
	invRepo := newMemoryInvRepo()
	collector := &memoryCollectionRecorder{}

	service, err := newDepotTestService(
		depotRepo, charRepo, invRepo,
		&memoryTxProvider{},
		WithItemDefinitionProvider(catalog),
		WithCollectionRecorder(collector),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	for _, tc := range []struct {
		charID string
		itemID string
	}{
		{"char-shield", "item-071"},
		{"char-ring", "item-012"},
		{"char-weapon", "weapon-01"},
		{"char-armor", "armor-01"},
	} {
		char, _ := corecharacter.NewWithOptions(tc.charID, "job-01", "m", nil)
		char.ID = tc.charID
		charRepo.characters[tc.charID] = char
		inv, _ := coreinventory.New(tc.charID)
		invRepo.inventories[tc.charID] = inv
		dep, _ := NewDepotWithCapacity(tc.charID, 0, 0, 0)
		inst, err := item.NewInstance(tc.itemID, 1)
		if err != nil {
			t.Fatalf("NewInstance(%s) failed: %v", tc.itemID, err)
		}
		_ = dep.AddItem(inst)
		_ = depotRepo.Save(ctx, dep)

		if _, _, err := service.WithdrawItem(ctx, tc.charID, inst.ID); err != nil {
			t.Fatalf("WithdrawItem(%s) failed: %v", tc.itemID, err)
		}
		last := collector.calls[len(collector.calls)-1]
		if last != tc.itemID {
			t.Errorf("recorded %s, want %s", last, tc.itemID)
		}
	}
}

func TestWithdrawItem_RegistersAllHeldItems(t *testing.T) {
	ctx := context.Background()
	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatalf("DefaultCatalog failed: %v", err)
	}
	depotRepo := newMemoryDepotRepo()
	charRepo := newMemoryCharRepo()
	invRepo := newMemoryInvRepo()
	collector := &memoryCollectionRecorder{}

	service, err := newDepotTestService(
		depotRepo, charRepo, invRepo,
		&memoryTxProvider{},
		WithItemDefinitionProvider(catalog),
		WithCollectionRecorder(collector),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	char, _ := corecharacter.NewWithOptions("char-held", "job-01", "m", nil)
	char.ID = "char-held"
	charRepo.characters[char.ID] = char

	inv, _ := coreinventory.New(char.ID)
	raffleTool, err := item.NewInstance("item-001", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.Add(raffleTool); err != nil {
		t.Fatal(err)
	}
	invRepo.inventories[char.ID] = inv

	dep, _ := NewDepotWithCapacity(char.ID, 0, 0, 0)
	weaponInst, err := item.NewInstance("weapon-01", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := dep.AddItem(weaponInst); err != nil {
		t.Fatal(err)
	}
	_ = depotRepo.Save(ctx, dep)

	if _, _, err := service.WithdrawItem(ctx, char.ID, weaponInst.ID); err != nil {
		t.Fatalf("WithdrawItem failed: %v", err)
	}
	want := []string{"item-001", "weapon-01"}
	if !slices.Equal(collector.calls, want) {
		t.Fatalf("recorded = %v, want %v", collector.calls, want)
	}
}

func TestWithdrawItem_GoldCollectionRegistersNothing(t *testing.T) {
	ctx := context.Background()
	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatalf("DefaultCatalog failed: %v", err)
	}
	depotRepo := newMemoryDepotRepo()
	charRepo := newMemoryCharRepo()
	invRepo := newMemoryInvRepo()
	collector := &memoryCollectionRecorder{}

	service, err := newDepotTestService(
		depotRepo, charRepo, invRepo,
		&memoryTxProvider{},
		WithItemDefinitionProvider(catalog),
		WithCollectionRecorder(collector),
		WithRemittanceRepository(depotRepo),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	char, _ := corecharacter.NewWithOptions("char-gold", "job-01", "m", nil)
	char.ID = "char-gold"
	charRepo.characters[char.ID] = char

	inv, _ := coreinventory.New(char.ID)
	heldTool, err := item.NewInstance("item-001", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.Add(heldTool); err != nil {
		t.Fatal(err)
	}
	invRepo.inventories[char.ID] = inv
	_ = depotRepo.AddRemittance(ctx, Remittance{
		ID:          "rem-1",
		CharacterID: char.ID,
		Amount:      500,
	})

	_, collected, err := service.WithdrawItem(ctx, char.ID, "")
	if err != nil {
		t.Fatalf("WithdrawItem gold collection failed: %v", err)
	}
	if len(collected) != 1 {
		t.Fatalf("collected = %+v, want 1 remittance", collected)
	}
	if len(collector.calls) != 0 {
		t.Fatalf("gold-only withdrawal must register nothing, got %v", collector.calls)
	}
}
