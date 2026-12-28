package blacksmith_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/blacksmith"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestNewServiceRequiresDependencies(t *testing.T) {
	chars, invs, catalog := &mockCharRepo{}, &mockInvRepo{}, setupTestCatalog(t)
	if _, err := blacksmith.NewService(chars, invs, catalog, tradetest.Blacksmith()); err != nil {
		t.Fatal(err)
	}
	for name, build := range map[string]func() (*blacksmith.Service, error){
		"characters": func() (*blacksmith.Service, error) {
			return blacksmith.NewService(nil, invs, catalog, tradetest.Blacksmith())
		},
		"inventories": func() (*blacksmith.Service, error) {
			return blacksmith.NewService(chars, nil, catalog, tradetest.Blacksmith())
		},
		"catalog": func() (*blacksmith.Service, error) {
			return blacksmith.NewService(chars, invs, nil, tradetest.Blacksmith())
		},
		"transactions": func() (*blacksmith.Service, error) {
			return blacksmith.NewService(chars, invs, catalog, tradetest.Blacksmith(), blacksmith.WithTransactionProvider(nil))
		},
		"equipment": func() (*blacksmith.Service, error) {
			return blacksmith.NewService(chars, invs, catalog, tradetest.Blacksmith(), blacksmith.WithEquipmentRepository(nil))
		},
		"storage": func() (*blacksmith.Service, error) {
			return blacksmith.NewService(chars, invs, catalog, tradetest.Blacksmith(), blacksmith.WithStorageRepository(nil))
		},
	} {
		if _, err := build(); !errors.Is(err, blacksmith.ErrMissingDependency) {
			t.Errorf("without %s: err = %v, want %v", name, err, blacksmith.ErrMissingDependency)
		}
	}
}

type mockCharRepo struct {
	chars map[string]corecharacter.Character
}

func (m *mockCharRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *mockCharRepo) Update(ctx context.Context, character corecharacter.Character) error {
	m.chars[character.ID] = character
	return nil
}

type mockInvRepo struct {
	invs map[string]coreinventory.Inventory
}

func (m *mockInvRepo) FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	inv, ok := m.invs[characterID]
	if !ok {
		inv, _ = coreinventory.New(characterID)
		m.invs[characterID] = inv
	}
	return inv, nil
}

func (m *mockInvRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *mockInvRepo) Save(ctx context.Context, inventory coreinventory.Inventory) error {
	m.invs[inventory.CharacterID] = inventory
	return nil
}

type mockEquipRepo struct {
	equips map[string]coreequipment.Equipment
}

func (m *mockEquipRepo) FindByCharacterID(ctx context.Context, characterID string) (coreequipment.Equipment, error) {
	eq, ok := m.equips[characterID]
	if !ok {
		eq, _ = coreequipment.New(characterID)
		m.equips[characterID] = eq
	}
	return eq, nil
}

func (m *mockEquipRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreequipment.Equipment, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *mockEquipRepo) Save(ctx context.Context, equipment coreequipment.Equipment) error {
	m.equips[equipment.CharacterID] = equipment
	return nil
}

type mockStorageRepo struct {
	storage map[string]map[int]blacksmith.Deposit
}

func newMockStorageRepo() *mockStorageRepo {
	return &mockStorageRepo{
		storage: make(map[string]map[int]blacksmith.Deposit),
	}
}

func (m *mockStorageRepo) ListByCharacterID(ctx context.Context, characterID string) ([]blacksmith.Deposit, error) {
	slots, ok := m.storage[characterID]
	if !ok {
		return nil, nil
	}
	var res []blacksmith.Deposit
	for s := 1; s <= 3; s++ {
		if dep, exists := slots[s]; exists {
			res = append(res, dep)
		}
	}
	return res, nil
}

func (m *mockStorageRepo) ListByCharacterIDForUpdate(ctx context.Context, characterID string) ([]blacksmith.Deposit, error) {
	return m.ListByCharacterID(ctx, characterID)
}

func (m *mockStorageRepo) Save(ctx context.Context, deposit blacksmith.Deposit) error {
	slots, ok := m.storage[deposit.CharacterID]
	if !ok {
		slots = make(map[int]blacksmith.Deposit)
		m.storage[deposit.CharacterID] = slots
	}
	slots[deposit.Slot] = deposit
	return nil
}

func (m *mockStorageRepo) Delete(ctx context.Context, characterID string, slot int) error {
	if slots, ok := m.storage[characterID]; ok {
		delete(slots, slot)
	}
	return nil
}

func setupTestCatalog(t *testing.T) *item.Catalog {
	t.Helper()
	sword := item.Definition{ID: "weapon-01", Name: "ひのきの棒", Price: 10, Slot: item.SlotMainHand}
	flameSword := item.Definition{ID: "weapon-36", Name: "炎の剣", Price: 22000, Slot: item.SlotMainHand}
	iceSword := item.Definition{ID: "weapon-50", Name: "吹雪の剣", Price: 24000, Slot: item.SlotMainHand}
	iceBlade := item.Definition{ID: "weapon-51", Name: "氷の刃", Price: 26000, Slot: item.SlotMainHand}
	thunderSword := item.Definition{ID: "weapon-68", Name: "稲妻の剣", Price: 28000, Slot: item.SlotMainHand}
	godspeedSword := item.Definition{ID: "weapon-29", Name: "隼の剣", Price: 21000, Slot: item.SlotMainHand}
	voidAbacus := item.Definition{ID: "weapon-35", Name: "天上の聖剣", Price: 30000, Slot: item.SlotMainHand}
	reasonStaff := item.Definition{ID: "weapon-34", Name: "理力の杖", Price: 17000, Slot: item.SlotMainHand}
	armor := item.Definition{ID: "armor-01", Name: "皮の鎧", Price: 150, Slot: item.SlotBody}

	catalog, err := item.NewCatalog([]item.Definition{
		sword, flameSword, iceSword, iceBlade, thunderSword, godspeedSword, voidAbacus, reasonStaff, armor,
	})
	if err != nil {
		t.Fatalf("setup catalog: %v", err)
	}
	return catalog
}

func TestSealsCatalog(t *testing.T) {
	if len(blacksmith.Seals) != 12 {
		t.Fatalf("expected 12 seals, got %d", len(blacksmith.Seals))
	}

	// 1. Universal seals
	for id := 1; id <= 6; id++ {
		seal, ok := blacksmith.GetSeal(id)
		if !ok {
			t.Errorf("seal %d not found", id)
		}
		if !blacksmith.CanApplySeal("weapon-01", id) {
			t.Errorf("universal seal %d should apply to weapon-01", id)
		}
		if !blacksmith.CanApplySeal("weapon-36", id) {
			t.Errorf("universal seal %d should apply to weapon-36", id)
		}
		if len(seal.ApplicableWeaponIDs) != 0 {
			t.Errorf("universal seal %d should have empty applicable weapon IDs", id)
		}
	}

	// 2. Weapon-specific seals
	cases := []struct {
		sealID      int
		allowedDef  string
		rejectedDef string
	}{
		{7, "weapon-36", "weapon-01"},
		{8, "weapon-50", "weapon-01"},
		{8, "weapon-51", "weapon-01"},
		{9, "weapon-68", "weapon-01"},
		{10, "weapon-29", "weapon-01"},
		{11, "weapon-35", "weapon-01"},
		{12, "weapon-34", "weapon-01"},
	}

	for _, tc := range cases {
		if !blacksmith.CanApplySeal(tc.allowedDef, tc.sealID) {
			t.Errorf("seal %d should apply to %s", tc.sealID, tc.allowedDef)
		}
		if blacksmith.CanApplySeal(tc.rejectedDef, tc.sealID) {
			t.Errorf("seal %d should not apply to %s", tc.sealID, tc.rejectedDef)
		}
	}

	// Invalid seal
	if _, ok := blacksmith.GetSeal(0); ok {
		t.Error("seal 0 should not exist")
	}
	if _, ok := blacksmith.GetSeal(13); ok {
		t.Error("seal 13 should not exist")
	}
	if blacksmith.CanApplySeal("weapon-01", 999) {
		t.Error("nonexistent seal should not be applicable")
	}

	// ListAvailableSeals
	seals01 := blacksmith.ListAvailableSeals("weapon-01")
	if len(seals01) != 6 {
		t.Errorf("expected 6 universal seals for weapon-01, got %d", len(seals01))
	}
	seals36 := blacksmith.ListAvailableSeals("weapon-36")
	if len(seals36) != 7 {
		t.Errorf("expected 7 seals for weapon-36, got %d", len(seals36))
	}
}

func TestValidateCustomName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr error
	}{
		{"empty", "", blacksmith.ErrEmptyName},
		{"perl-false zero", "0", blacksmith.ErrEmptyName},
		{"zero prefix valid", "00", nil},
		{"half-width space", "Holy Sword", blacksmith.ErrNameWhitespace},
		{"leading space not trimmed", " 剣", blacksmith.ErrNameWhitespace},
		{"trailing full-width space", "剣　", blacksmith.ErrNameWhitespace},
		{"vertical tab", "剣\v", blacksmith.ErrNameWhitespace},
		{"full-width space", "聖なる　剣", blacksmith.ErrNameWhitespace},
		{"tab character", "Sword\tX", blacksmith.ErrNameWhitespace},
		{"nbsp", "Sword\u00A0X", blacksmith.ErrNameWhitespace},
		{"em space", "Sword\u2003X", blacksmith.ErrNameWhitespace},
		{"cr lf stripped to valid", "炎\r\nの剣", nil},
		{"decode_pt mark stripped to valid", "Ka\u0301剣", nil},
		{"only cr lf empty", "\r\n", blacksmith.ErrEmptyName},
		{"control char", "Sword\x00", blacksmith.ErrNameForbiddenChar},
		{"zero-width char", "Sword\u200B", blacksmith.ErrNameForbiddenChar},
		{"bidi override", "Sword\u202E", blacksmith.ErrNameForbiddenChar},
		{"zalgo marks", "Sw\u20D0\u20D1\u20D2ord", blacksmith.ErrNameForbiddenChar},
		{"comma forbidden", "Sword,One", blacksmith.ErrNameForbiddenChar},
		{"semicolon forbidden", "Sword;One", blacksmith.ErrNameForbiddenChar},
		{"quote forbidden", "Sword\"One", blacksmith.ErrNameForbiddenChar},
		{"single quote forbidden", "Sword'One", blacksmith.ErrNameForbiddenChar},
		{"ampersand forbidden", "Sword&Shield", blacksmith.ErrNameForbiddenChar},
		{"less than forbidden", "Sword<1>", blacksmith.ErrNameForbiddenChar},
		{"greater than forbidden", "Sword>1<", blacksmith.ErrNameForbiddenChar},
		{"half-width at allowed", "a@b", nil},
		{"full-width at forbidden", "Sword＠User", blacksmith.ErrNameAtSymbol},
		{"21 runes too long", strings.Repeat("剣", 21), blacksmith.ErrNameTooLong},
		{"20 runes valid", strings.Repeat("剣", 20), nil},
		{"valid Japanese", "真・聖王の魔剣", nil},
		{"valid English", "ExcaliburMarkII", nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := blacksmith.ValidateCustomName(tc.input)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ValidateCustomName(%q) error = %v, want %v", tc.input, err, tc.wantErr)
			}
		})
	}
}

func TestCharacterCrystalOperations(t *testing.T) {
	char, _ := corecharacter.NewWithOptions("CrysTest", "job-01", "m", nil)
	if char.Crystal != 0 {
		t.Fatalf("expected initial crystal 0, got %d", char.Crystal)
	}

	// Add crystal
	if err := char.AddCrystal(500); err != nil {
		t.Fatal(err)
	}
	if char.Crystal != 500 {
		t.Errorf("got crystal %d, want 500", char.Crystal)
	}

	// Add capped
	if err := char.AddCrystal(1_000_000); err != nil {
		t.Fatal(err)
	}
	if char.Crystal != corecharacter.MaxCrystal {
		t.Errorf("got capped crystal %d, want %d", char.Crystal, corecharacter.MaxCrystal)
	}

	// Deduct
	char.Crystal = 100
	if err := char.DeductCrystal(50); err != nil {
		t.Fatal(err)
	}
	if char.Crystal != 50 {
		t.Errorf("got crystal %d, want 50", char.Crystal)
	}

	// Deduct insufficient
	if err := char.DeductCrystal(100); !errors.Is(err, corecharacter.ErrInsufficientCrystals) {
		t.Errorf("expected ErrInsufficientCrystals, got %v", err)
	}
}

func TestApplySeal(t *testing.T) {
	catalog := setupTestCatalog(t)
	char, _ := corecharacter.NewWithOptions("SealHero", "job-01", "m", nil)
	char.Crystal = 1000

	charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{char.ID: char}}
	invRepo := &mockInvRepo{invs: make(map[string]coreinventory.Inventory)}
	equipRepo := &mockEquipRepo{equips: make(map[string]coreequipment.Equipment)}
	storageRepo := newMockStorageRepo()

	svc, err := blacksmith.NewService(
		charRepo,
		invRepo,
		catalog, tradetest.Blacksmith(),
		blacksmith.WithEquipmentRepository(equipRepo),
		blacksmith.WithStorageRepository(storageRepo),
		blacksmith.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Error when no weapon equipped
	_, err = svc.ApplySeal(ctx, char.ID, 1)
	if !errors.Is(err, blacksmith.ErrNoWeaponEquipped) {
		t.Errorf("expected ErrNoWeaponEquipped, got %v", err)
	}

	// Equip weapon-01
	inv, _ := invRepo.FindByCharacterID(ctx, char.ID)
	weaInst, _ := item.NewInstance("weapon-01", 1)
	_ = inv.Add(weaInst)
	_ = invRepo.Save(ctx, inv)

	equip, _ := equipRepo.FindByCharacterID(ctx, char.ID)
	def, _ := catalog.FindByID("weapon-01")
	_, _ = equip.Equip(&inv, def, weaInst.ID)
	_ = equipRepo.Save(ctx, equip)

	// 2. Error when seal not applicable to weapon-01 (seal 7: flame sword only)
	_, err = svc.ApplySeal(ctx, char.ID, 7)
	if !errors.Is(err, blacksmith.ErrSealNotApplicable) {
		t.Errorf("expected ErrSealNotApplicable, got %v", err)
	}

	// 3. Error when insufficient crystals (seal 3 costs 5000, char has 1000)
	_, err = svc.ApplySeal(ctx, char.ID, 3)
	if !errors.Is(err, blacksmith.ErrInsufficientCrystals) {
		t.Errorf("expected ErrInsufficientCrystals, got %v", err)
	}

	// 4. Success applying seal 2 (fang: costs 500 crystal)
	seal, err := svc.ApplySeal(ctx, char.ID, 2)
	if err != nil {
		t.Fatalf("ApplySeal failed: %v", err)
	}
	if seal.ID != 2 || seal.Name != "牙" {
		t.Errorf("unexpected seal: %+v", seal)
	}

	updatedChar, _ := charRepo.FindByID(ctx, char.ID)
	if updatedChar.Crystal != 500 {
		t.Errorf("char crystal = %d, want 500", updatedChar.Crystal)
	}
	if updatedChar.WeaponSeal != 2 {
		t.Errorf("char weapon seal = %d, want 2", updatedChar.WeaponSeal)
	}

	// 5. Overwrite seal with seal 1 (claw: costs 50 crystal)
	seal1, err := svc.ApplySeal(ctx, char.ID, 1)
	if err != nil {
		t.Fatalf("ApplySeal overwrite failed: %v", err)
	}
	if seal1.ID != 1 {
		t.Errorf("unexpected seal: %+v", seal1)
	}
	updatedChar2, _ := charRepo.FindByID(ctx, char.ID)
	if updatedChar2.Crystal != 450 {
		t.Errorf("char crystal = %d, want 450", updatedChar2.Crystal)
	}
	if updatedChar2.WeaponSeal != 1 {
		t.Errorf("char weapon seal = %d, want 1", updatedChar2.WeaponSeal)
	}
}

func TestNameEquipment(t *testing.T) {
	catalog := setupTestCatalog(t)
	char, _ := corecharacter.NewWithOptions("NameHero", "job-01", "m", nil)

	charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{char.ID: char}}
	invRepo := &mockInvRepo{invs: make(map[string]coreinventory.Inventory)}
	equipRepo := &mockEquipRepo{equips: make(map[string]coreequipment.Equipment)}
	storageRepo := newMockStorageRepo()

	svc, err := blacksmith.NewService(
		charRepo,
		invRepo,
		catalog, tradetest.Blacksmith(),
		blacksmith.WithEquipmentRepository(equipRepo),
		blacksmith.WithStorageRepository(storageRepo),
		blacksmith.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Error when not equipped
	err = svc.NameEquipment(ctx, char.ID, "weapon", "Excalibur")
	if !errors.Is(err, blacksmith.ErrNoWeaponEquipped) {
		t.Errorf("expected ErrNoWeaponEquipped, got %v", err)
	}
	err = svc.NameEquipment(ctx, char.ID, "armor", "DragonMail")
	if !errors.Is(err, blacksmith.ErrNoArmorEquipped) {
		t.Errorf("expected ErrNoArmorEquipped, got %v", err)
	}

	// Equip weapon and armor
	inv, _ := invRepo.FindByCharacterID(ctx, char.ID)
	wInst, _ := item.NewInstance("weapon-01", 1)
	aInst, _ := item.NewInstance("armor-01", 1)
	_ = inv.Add(wInst)
	_ = inv.Add(aInst)
	_ = invRepo.Save(ctx, inv)

	equip, _ := equipRepo.FindByCharacterID(ctx, char.ID)
	wDef, _ := catalog.FindByID("weapon-01")
	aDef, _ := catalog.FindByID("armor-01")
	_, _ = equip.Equip(&inv, wDef, wInst.ID)
	_, _ = equip.Equip(&inv, aDef, aInst.ID)
	_ = equipRepo.Save(ctx, equip)

	// 2. Error on forbidden char
	err = svc.NameEquipment(ctx, char.ID, "weapon", "Excali＠bur")
	if !errors.Is(err, blacksmith.ErrNameAtSymbol) {
		t.Errorf("expected ErrNameAtSymbol, got %v", err)
	}

	// 3. Error on invalid target
	for _, target := range []string{"shield", "wea", "武器", "arm", "防具", "WEAPON", " armor "} {
		if err := svc.NameEquipment(ctx, char.ID, target, "Aegis"); !errors.Is(err, blacksmith.ErrInvalidTarget) {
			t.Errorf("target %q: got %v, want ErrInvalidTarget", target, err)
		}
	}

	// 4. Success naming weapon
	if err := svc.NameEquipment(ctx, char.ID, "weapon", "聖剣エクスカリバー"); err != nil {
		t.Fatalf("NameEquipment weapon failed: %v", err)
	}
	c1, _ := charRepo.FindByID(ctx, char.ID)
	if c1.WeaponCustomName != "聖剣エクスカリバー" {
		t.Errorf("weapon name = %q, want 聖剣エクスカリバー", c1.WeaponCustomName)
	}

	// 5. Success naming armor
	if err := svc.NameEquipment(ctx, char.ID, "armor", "竜鱗の鎧"); err != nil {
		t.Fatalf("NameEquipment armor failed: %v", err)
	}
	c2, _ := charRepo.FindByID(ctx, char.ID)
	if c2.ArmorCustomName != "竜鱗の鎧" {
		t.Errorf("armor name = %q, want 竜鱗の鎧", c2.ArmorCustomName)
	}

	// 6. Empty name is the legacy prompt, not a reset
	if err := svc.NameEquipment(ctx, char.ID, "weapon", ""); !errors.Is(err, blacksmith.ErrEmptyName) {
		t.Fatalf("empty name: got %v, want ErrEmptyName", err)
	}
	c3, _ := charRepo.FindByID(ctx, char.ID)
	if c3.WeaponCustomName != "聖剣エクスカリバー" {
		t.Errorf("weapon name changed by empty input: %q", c3.WeaponCustomName)
	}

	// 7. Direct Go caller strips CR/LF and decode_pt marks and rejects unsafe characters
	if err := svc.NameEquipment(ctx, char.ID, "weapon", "聖\r\nKa\u0301剣"); err != nil {
		t.Fatalf("NameEquipment stripped failed: %v", err)
	}
	c4, _ := charRepo.FindByID(ctx, char.ID)
	if c4.WeaponCustomName != "聖Ka剣" {
		t.Errorf("weapon name = %q, want 聖Ka剣", c4.WeaponCustomName)
	}
	if err := svc.NameEquipment(ctx, char.ID, "armor", "竜\r\nKa\u0301鎧"); err != nil {
		t.Fatalf("NameEquipment armor stripped failed: %v", err)
	}
	c5, _ := charRepo.FindByID(ctx, char.ID)
	if c5.ArmorCustomName != "竜Ka鎧" {
		t.Errorf("armor name = %q, want 竜Ka鎧", c5.ArmorCustomName)
	}
	for _, bad := range []string{"聖\u00A0剣", "聖\u2003剣", "聖\x00剣", "聖\u200B剣", "聖\u202E剣", "聖\u20D0\u20D1\u20D2剣"} {
		if err := svc.NameEquipment(ctx, char.ID, "weapon", bad); err == nil {
			t.Errorf("NameEquipment(%q) succeeded, want error", bad)
		}
	}
}

func TestStorageDepositAndWithdraw(t *testing.T) {
	catalog := setupTestCatalog(t)
	char, _ := corecharacter.NewWithOptions("StrgHero", "job-01", "m", nil)
	char.Crystal = 2000

	charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{char.ID: char}}
	invRepo := &mockInvRepo{invs: make(map[string]coreinventory.Inventory)}
	equipRepo := &mockEquipRepo{equips: make(map[string]coreequipment.Equipment)}
	storageRepo := newMockStorageRepo()

	svc, err := blacksmith.NewService(
		charRepo,
		invRepo,
		catalog, tradetest.Blacksmith(),
		blacksmith.WithEquipmentRepository(equipRepo),
		blacksmith.WithStorageRepository(storageRepo),
		blacksmith.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Error depositing when nothing equipped
	_, err = svc.DepositWeapon(ctx, char.ID)
	if !errors.Is(err, blacksmith.ErrNoWeaponEquipped) {
		t.Errorf("expected ErrNoWeaponEquipped, got %v", err)
	}

	// Equip weapon-01 and apply seal 2 (fang) + name
	inv, _ := invRepo.FindByCharacterID(ctx, char.ID)
	w1Inst, _ := item.NewInstance("weapon-01", 1)
	_ = inv.Add(w1Inst)
	_ = invRepo.Save(ctx, inv)

	equip, _ := equipRepo.FindByCharacterID(ctx, char.ID)
	w1Def, _ := catalog.FindByID("weapon-01")
	_, _ = equip.Equip(&inv, w1Def, w1Inst.ID)
	_ = equipRepo.Save(ctx, equip)

	_, _ = svc.ApplySeal(ctx, char.ID, 2)
	_ = svc.NameEquipment(ctx, char.ID, "weapon", "CustomClub")

	// 2. Deposit weapon-01
	dep1, err := svc.DepositWeapon(ctx, char.ID)
	if err != nil {
		t.Fatalf("DepositWeapon failed: %v", err)
	}
	if dep1.Slot != 1 || dep1.ItemDefinitionID != "weapon-01" || dep1.SealID != 2 || dep1.CustomName != "CustomClub" || dep1.Name != "CustomClub" {
		t.Errorf("unexpected dep1: %+v", dep1)
	}

	// Verify unequipped, removed from inventory, and seal/name reset on character
	cState, _ := charRepo.FindByID(ctx, char.ID)
	if cState.WeaponSeal != 0 || cState.WeaponCustomName != "" {
		t.Errorf("character seal/name should be reset, got seal=%d, name=%q", cState.WeaponSeal, cState.WeaponCustomName)
	}
	eState, _ := equipRepo.FindByCharacterID(ctx, char.ID)
	if _, equipped := eState.Equipped(item.SlotMainHand); equipped {
		t.Error("weapon should not be equipped after deposit")
	}
	iState, _ := invRepo.FindByCharacterID(ctx, char.ID)
	if _, found := iState.Find(w1Inst.ID); found {
		t.Error("weapon instance should be consumed from inventory after deposit")
	}

	// 3. Equip weapon-36 and deposit into slot 2
	w2Inst, _ := item.NewInstance("weapon-36", 1)
	_ = iState.Add(w2Inst)
	_ = invRepo.Save(ctx, iState)
	w2Def, _ := catalog.FindByID("weapon-36")
	_, _ = eState.Equip(&iState, w2Def, w2Inst.ID)
	_ = equipRepo.Save(ctx, eState)

	dep2, err := svc.DepositWeapon(ctx, char.ID)
	if err != nil {
		t.Fatalf("DepositWeapon 2 failed: %v", err)
	}
	if dep2.Slot != 2 || dep2.ItemDefinitionID != "weapon-36" || dep2.Name != w2Def.Name {
		t.Errorf("unexpected dep2: %+v", dep2)
	}

	// 4. Test duplicate name collision guard
	// Try depositing another weapon with custom name "CustomClub" (same as dep1)
	iState, _ = invRepo.FindByCharacterID(ctx, char.ID)
	w3Inst, _ := item.NewInstance("weapon-50", 1)
	if err := iState.Add(w3Inst); err != nil {
		t.Fatal(err)
	}
	_ = invRepo.Save(ctx, iState)
	w3Def, _ := catalog.FindByID("weapon-50")
	_, _ = eState.Equip(&iState, w3Def, w3Inst.ID)
	_ = equipRepo.Save(ctx, eState)
	_ = svc.NameEquipment(ctx, char.ID, "weapon", "CustomClub")

	_, err = svc.DepositWeapon(ctx, char.ID)
	if !errors.Is(err, blacksmith.ErrDuplicateStoredName) {
		t.Errorf("expected ErrDuplicateStoredName, got %v", err)
	}

	// Rename and deposit successfully into slot 3
	_ = svc.NameEquipment(ctx, char.ID, "weapon", "IceSwordCustom")
	dep3, err := svc.DepositWeapon(ctx, char.ID)
	if err != nil {
		t.Fatalf("DepositWeapon 3 failed: %v", err)
	}
	if dep3.Slot != 3 {
		t.Errorf("expected slot 3, got %d", dep3.Slot)
	}

	// 5. Test storage full (3 items already stored)
	iState, _ = invRepo.FindByCharacterID(ctx, char.ID)
	w4Inst, _ := item.NewInstance("weapon-68", 1)
	if err := iState.Add(w4Inst); err != nil {
		t.Fatal(err)
	}
	_ = invRepo.Save(ctx, iState)
	w4Def, _ := catalog.FindByID("weapon-68")
	_, _ = eState.Equip(&iState, w4Def, w4Inst.ID)
	_ = equipRepo.Save(ctx, eState)

	_, err = svc.DepositWeapon(ctx, char.ID)
	if !errors.Is(err, blacksmith.ErrStorageFull) {
		t.Errorf("expected ErrStorageFull, got %v", err)
	}

	// 6. Test withdrawing when weapon already equipped
	name, err := svc.WithdrawWeapon(ctx, char.ID, 1)
	if !errors.Is(err, blacksmith.ErrWeaponSlotOccupied) || name != "CustomClub" {
		t.Errorf("occupied withdrawal = %q, %v, want CustomClub and ErrWeaponSlotOccupied", name, err)
	}

	// Clear the weapon hand before withdrawal.
	_, _ = eState.Unequip(item.SlotMainHand)
	_ = equipRepo.Save(ctx, eState)
	if err := iState.ConsumeOne(w4Inst.ID); err != nil {
		t.Fatal(err)
	}
	if err := invRepo.Save(ctx, iState); err != nil {
		t.Fatal(err)
	}

	// 7. Withdraw slot 1 successfully
	if name, err := svc.WithdrawWeapon(ctx, char.ID, 1); err != nil || name != "CustomClub" {
		t.Fatalf("WithdrawWeapon slot 1 = %q, %v, want CustomClub", name, err)
	}
	if name, err := svc.WithdrawWeapon(ctx, char.ID, 1); !errors.Is(err, blacksmith.ErrDepositNotFound) || name != "" {
		t.Errorf("occupied withdrawal from empty storage slot = %q, %v, want empty name and ErrDepositNotFound", name, err)
	}
	if name, err := svc.WithdrawWeapon(ctx, char.ID, 2); !errors.Is(err, blacksmith.ErrWeaponSlotOccupied) || name != w2Def.Name {
		t.Errorf("occupied withdrawal of unnamed weapon = %q, %v, want %q and ErrWeaponSlotOccupied", name, err, w2Def.Name)
	}

	// Verify weapon equipped, seal restored, name restored
	cAfterWithdraw, _ := charRepo.FindByID(ctx, char.ID)
	if cAfterWithdraw.WeaponSeal != 2 || cAfterWithdraw.WeaponCustomName != "CustomClub" {
		t.Errorf("restored seal = %d, name = %q (want seal=2, name=CustomClub)",
			cAfterWithdraw.WeaponSeal, cAfterWithdraw.WeaponCustomName)
	}
	eAfterWithdraw, _ := equipRepo.FindByCharacterID(ctx, char.ID)
	instAfter, ok := eAfterWithdraw.Equipped(item.SlotMainHand)
	if !ok {
		t.Fatal("weapon should be equipped after withdraw")
	}
	iAfterWithdraw, _ := invRepo.FindByCharacterID(ctx, char.ID)
	itemAfter, found := iAfterWithdraw.Find(instAfter)
	if !found || itemAfter.DefinitionID != "weapon-01" {
		t.Errorf("unexpected item after withdraw: %+v", itemAfter)
	}

	// 8. Slot 1 should no longer be in storage
	deposits, err := svc.ListDeposits(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(deposits) != 2 {
		t.Fatalf("expected 2 deposits remaining, got %d", len(deposits))
	}
	for _, d := range deposits {
		if d.Slot == 1 {
			t.Errorf("slot 1 should have been deleted from storage")
		}
	}
}

type trackingCharRepo struct {
	mockCharRepo
	order *[]string
}

func (t *trackingCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	*t.order = append(*t.order, "character")
	return t.mockCharRepo.FindByIDForUpdate(ctx, id)
}

type trackingEquipRepo struct {
	mockEquipRepo
	order *[]string
}

func (t *trackingEquipRepo) FindByCharacterIDForUpdate(ctx context.Context, id string) (coreequipment.Equipment, error) {
	*t.order = append(*t.order, "equipment")
	return t.mockEquipRepo.FindByCharacterIDForUpdate(ctx, id)
}

type trackingInvRepo struct {
	mockInvRepo
	order *[]string
}

func (t *trackingInvRepo) FindByCharacterIDForUpdate(ctx context.Context, id string) (coreinventory.Inventory, error) {
	*t.order = append(*t.order, "inventory")
	return t.mockInvRepo.FindByCharacterIDForUpdate(ctx, id)
}

type trackingStorageRepo struct {
	mockStorageRepo
	order *[]string
}

func (t *trackingStorageRepo) ListByCharacterIDForUpdate(ctx context.Context, id string) ([]blacksmith.Deposit, error) {
	*t.order = append(*t.order, "storage")
	return t.mockStorageRepo.ListByCharacterIDForUpdate(ctx, id)
}

func TestBlacksmith_LockOrderingHierarchy(t *testing.T) {
	ctx := context.Background()

	setupService := func() (*blacksmith.Service, *[]string, string) {
		order := &[]string{}
		charID := "char-lock-test"

		cRepo := &trackingCharRepo{
			mockCharRepo: mockCharRepo{chars: map[string]corecharacter.Character{
				charID: {ID: charID, Name: "Tester", Crystal: 1000},
			}},
			order: order,
		}

		inv, _ := coreinventory.New(charID)
		wInst := item.Instance{ID: "w-inst-1", DefinitionID: "weapon-01", Quantity: 1}
		_ = inv.Add(wInst)
		iRepo := &trackingInvRepo{
			mockInvRepo: mockInvRepo{invs: map[string]coreinventory.Inventory{charID: inv}},
			order:       order,
		}

		eq, _ := coreequipment.New(charID)
		eq.Slots[item.SlotMainHand] = "w-inst-1"
		eRepo := &trackingEquipRepo{
			mockEquipRepo: mockEquipRepo{equips: map[string]coreequipment.Equipment{charID: eq}},
			order:         order,
		}

		sRepo := &trackingStorageRepo{
			mockStorageRepo: *newMockStorageRepo(),
			order:           order,
		}

		catalog := setupTestCatalog(t)

		svc, err := blacksmith.NewService(
			cRepo,
			iRepo,
			catalog, tradetest.Blacksmith(),
			blacksmith.WithEquipmentRepository(eRepo),
			blacksmith.WithStorageRepository(sRepo),
			blacksmith.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatalf("failed to create blacksmith service: %v", err)
		}
		return svc, order, charID
	}

	t.Run("ApplySeal lock order: Rank 2 (Character) -> Rank 3 (Equipment, Inventory)", func(t *testing.T) {
		svc, order, charID := setupService()
		_, err := svc.ApplySeal(ctx, charID, 1)
		if err != nil {
			t.Fatalf("ApplySeal failed: %v", err)
		}
		expected := []string{"character", "equipment", "inventory"}
		if len(*order) != len(expected) {
			t.Fatalf("lock order length mismatch: got %v, want %v", *order, expected)
		}
		for i := range expected {
			if (*order)[i] != expected[i] {
				t.Errorf("step %d: got %s, want %s", i, (*order)[i], expected[i])
			}
		}
	})

	t.Run("DepositWeapon lock order: Rank 2 (Character) -> Rank 3 (Equipment, Inventory) -> Rank 8 (Storage)", func(t *testing.T) {
		svc, order, charID := setupService()
		_, err := svc.DepositWeapon(ctx, charID)
		if err != nil {
			t.Fatalf("DepositWeapon failed: %v", err)
		}
		expected := []string{"character", "equipment", "inventory", "storage"}
		if len(*order) != len(expected) {
			t.Fatalf("lock order length mismatch: got %v, want %v", *order, expected)
		}
		for i := range expected {
			if (*order)[i] != expected[i] {
				t.Errorf("step %d: got %s, want %s", i, (*order)[i], expected[i])
			}
		}
	})

	t.Run("WithdrawWeapon lock order: Rank 2 (Character) -> Rank 3 (Equipment, Inventory) -> Rank 8 (Storage)", func(t *testing.T) {
		svc, order, charID := setupService()
		// First deposit so there is a stored weapon
		_, err := svc.DepositWeapon(ctx, charID)
		if err != nil {
			t.Fatalf("DepositWeapon failed: %v", err)
		}
		*order = (*order)[:0] // reset order log

		_, err = svc.WithdrawWeapon(ctx, charID, 1)
		if err != nil {
			t.Fatalf("WithdrawWeapon failed: %v", err)
		}
		expected := []string{"character", "equipment", "inventory", "storage"}
		if len(*order) != len(expected) {
			t.Fatalf("lock order length mismatch: got %v, want %v", *order, expected)
		}
		for i := range expected {
			if (*order)[i] != expected[i] {
				t.Errorf("step %d: got %s, want %s", i, (*order)[i], expected[i])
			}
		}
	})
}
