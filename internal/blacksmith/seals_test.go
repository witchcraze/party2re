package blacksmith

import (
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/core/item"
)

func TestDefaultSealsCatalogIntegrity(t *testing.T) {
	items, err := item.DefaultCatalog()
	if err != nil {
		t.Fatalf("default item catalog: %v", err)
	}
	loaded, err := loadSealCatalog(defaultSealsData, items)
	if err != nil {
		t.Fatalf("loadSealCatalog(defaultSealsData): %v", err)
	}
	if len(loaded) != 12 {
		t.Fatalf("seal count = %d, want 12", len(loaded))
	}
	seal1, ok := GetSeal(1)
	if !ok {
		t.Fatal("seal 1 not found")
	}
	if seal1.CrystalCost != 50 || seal1.AttackBonus != 10 || seal1.WeightBonus != 0 {
		t.Fatalf("seal 1 = %+v, want cost=50 attack=10 weight=0", seal1)
	}
	if !strings.Contains(seal1.Description, "攻撃力+10") {
		t.Fatalf("seal 1 description %q missing +10 attack bonus", seal1.Description)
	}
	if !CanApplySeal("weapon-01", 1) || !CanApplySeal("weapon-36", 1) {
		t.Fatal("seal 1 should apply to all weapons")
	}
	if !CanApplySeal("weapon-36", 7) || CanApplySeal("weapon-01", 7) {
		t.Fatal("seal 7 weapon restriction mismatch")
	}
	for _, s := range loaded {
		for _, wid := range s.ApplicableWeaponIDs {
			def, err := items.FindByID(wid)
			if err != nil {
				t.Errorf("seal %d references unknown weapon %q: %v", s.ID, wid, err)
			} else if def.Slot != item.SlotMainHand {
				t.Errorf("seal %d references non-weapon %q (slot %s)", s.ID, wid, def.Slot)
			}
		}
	}
}

func TestLoadSealCatalogValidation(t *testing.T) {
	items, err := item.DefaultCatalog()
	if err != nil {
		t.Fatalf("default item catalog: %v", err)
	}
	cases := []struct {
		name string
		raw  string
	}{
		{"malformed JSON", `{not json`},
		{"unknown field", `[{"id":1,"name":"爪","crystal_cost":50,"description":"攻撃力+10","extra":true}]`},
		{"trailing content", `[{"id":1,"name":"爪","crystal_cost":50,"description":"攻撃力+10"}]{}`},
		{"empty array", `[]`},
		{"non-sequential ID", `[{"id":2,"name":"爪","crystal_cost":50,"description":"攻撃力+10"}]`},
		{"duplicate ID", `[{"id":1,"name":"爪","crystal_cost":50,"description":"攻撃力+10"},{"id":1,"name":"牙","crystal_cost":500,"description":"攻撃力+30"}]`},
		{"blank name", `[{"id":1,"name":"","crystal_cost":50,"description":"攻撃力+10"}]`},
		{"padded name", `[{"id":1,"name":" 爪","crystal_cost":50,"description":"攻撃力+10"}]`},
		{"duplicate name", `[{"id":1,"name":"爪","crystal_cost":50,"description":"攻撃力+10"},{"id":2,"name":"爪","crystal_cost":500,"description":"攻撃力+30"}]`},
		{"zero crystal cost", `[{"id":1,"name":"爪","crystal_cost":0,"description":"攻撃力+10"}]`},
		{"negative crystal cost", `[{"id":1,"name":"爪","crystal_cost":-1,"description":"攻撃力+10"}]`},
		{"blank description", `[{"id":1,"name":"爪","crystal_cost":50,"description":""}]`},
		{"padded description", `[{"id":1,"name":"爪","crystal_cost":50,"description":"攻撃力+10 "}]`},
		{"blank weapon ID", `[{"id":1,"name":"炎","crystal_cost":100,"description":"テスト","applicable_weapon_ids":[""]}]`},
		{"padded weapon ID", `[{"id":1,"name":"炎","crystal_cost":100,"description":"テスト","applicable_weapon_ids":[" weapon-36"]}]`},
		{"duplicate weapon ID", `[{"id":1,"name":"炎","crystal_cost":100,"description":"テスト","applicable_weapon_ids":["weapon-36","weapon-36"]}]`},
		{"unknown weapon ID", `[{"id":1,"name":"炎","crystal_cost":100,"description":"テスト","applicable_weapon_ids":["weapon-999"]}]`},
		{"armor ID instead of weapon", `[{"id":1,"name":"炎","crystal_cost":100,"description":"テスト","applicable_weapon_ids":["armor-01"]}]`},
		{"consumable ID instead of weapon", `[{"id":1,"name":"炎","crystal_cost":100,"description":"テスト","applicable_weapon_ids":["item-001"]}]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := loadSealCatalog([]byte(tc.raw), items); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
