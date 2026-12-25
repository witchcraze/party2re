package plantation

import (
	"slices"
	"testing"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
)

// Expected seed rows come from party2/lib/plantation.cgi:17-25.
func TestSeedCatalog(t *testing.T) {
	want := []Seed{
		{ID: "red", Name: "赤の種", Price: 50, HighBase: 16, HighRand: 5, LowBase: 2, LowRand: 2, HighRate: 25},
		{ID: "blue", Name: "青の種", Price: 50, HighBase: 18, HighRand: 5, LowBase: 2, LowRand: 2, HighRate: 15},
		{ID: "yellow", Name: "黄の種", Price: 80, HighBase: 16, HighRand: 2, LowBase: 1, LowRand: 3, HighRate: 33},
		{ID: "green", Name: "緑の種", Price: 80, HighBase: 18, HighRand: 3, LowBase: 1, LowRand: 3, HighRate: 33},
		{ID: "silver", Name: "銀の種", Price: 500, HighBase: 18, HighRand: 5, LowBase: 1, LowRand: 0, HighRate: 20},
		{ID: "gold", Name: "金の種", Price: 500, HighBase: 21, HighRand: 2, LowBase: 1, LowRand: 0, HighRate: 18},
	}
	got := AllSeeds()
	if !slices.Equal(got, want) {
		t.Fatalf("seeds = %+v, want %+v", got, want)
	}
	got[0].Price = 1
	for _, s := range want {
		if byID, ok := FindSeedByID(s.ID); !ok || byID != s {
			t.Errorf("FindSeedByID(%q) = %+v (%v), want %+v", s.ID, byID, ok, s)
		}
		if _, ok := FindSeedByID(s.Name); ok {
			t.Errorf("FindSeedByID(%q) accepted a name", s.Name)
		}
		for _, input := range []string{" " + s.ID + " ", "　" + s.Name + " "} {
			if got, ok := resolveSeed(input); !ok || got != s {
				t.Errorf("resolveSeed(%q) = %+v (%v), want %+v", input, got, ok, s)
			}
		}
	}
	if _, ok := resolveSeed("unknown"); ok {
		t.Errorf("resolveSeed(unknown) = true, want false")
	}
}

// Expected fertilizer rows come from party2/lib/plantation.cgi:27-44 with clean-room item names.
func TestFertilizerCatalog(t *testing.T) {
	wantNone := Fertilizer{ID: "none", Name: "なし", Price: 0, ProbBonus: 0, WitherRate: 10, YieldBonus: 0, IsItem: false}
	if gotNone := GetDefaultFertilizer(); gotNone != wantNone {
		t.Fatalf("GetDefaultFertilizer() = %+v, want %+v", gotNone, wantNone)
	}
	want := []Fertilizer{
		{ID: "rice_bran", Name: "こめぬか", Price: 150, ProbBonus: 5, WitherRate: 8, YieldBonus: 0, IsItem: false},
		{ID: "oil_cake", Name: "あぶらかす", Price: 150, ProbBonus: 3, WitherRate: 2, YieldBonus: 0, IsItem: false},
		{ID: "bone_meal", Name: "骨粉", Price: 200, ProbBonus: 10, WitherRate: 10, YieldBonus: 1, IsItem: false},
		{ID: "lime", Name: "石灰", Price: 200, ProbBonus: 20, WitherRate: 25, YieldBonus: 1, IsItem: false},
		{ID: "chemical", Name: "化学肥料", Price: 500, ProbBonus: 30, WitherRate: 35, YieldBonus: 2, IsItem: false},
		{ID: "yggdrasil_dew", Name: "霊樹のしずく", Price: 0, ItemID: "item-005", ProbBonus: 30, WitherRate: 10, YieldBonus: 5, IsItem: true},
		{ID: "gysahl_greens", Name: "走鳥の野菜", Price: 0, ItemID: "item-037", ProbBonus: 35, WitherRate: 20, YieldBonus: 7, IsItem: true},
		{ID: "kupo_nut", Name: "幻獣の実", Price: 0, ItemID: "item-038", ProbBonus: 50, WitherRate: 8, YieldBonus: 3, IsItem: true},
		{ID: "gambler_heart", Name: "ギャンブルハート", Price: 0, ItemID: "item-039", ProbBonus: 50, WitherRate: 40, YieldBonus: 10, IsItem: true},
		{ID: "magic_powder", Name: "魔法の粉", Price: 0, ItemID: "item-081", ProbBonus: 28, WitherRate: 0, YieldBonus: 2, IsItem: true},
		{ID: "padekia_root", Name: "薬草の根っこ", Price: 0, ItemID: "item-010", ProbBonus: 10, WitherRate: 25, YieldBonus: 5, IsItem: true},
		{ID: "full_moon_herb", Name: "満月草", Price: 0, ItemID: "item-008", ProbBonus: 15, WitherRate: 8, YieldBonus: 2, IsItem: true},
		{ID: "horse_dung", Name: "馬のフン", Price: 0, ItemID: "item-130", ProbBonus: 25, WitherRate: 5, YieldBonus: 3, IsItem: true},
		{ID: "superb", Name: "極上肥料", Price: 0, ItemID: "item-182", ProbBonus: 60, WitherRate: 3, YieldBonus: 4, IsItem: true},
	}
	got := AllFertilizers()
	if !slices.Equal(got, want) {
		t.Fatalf("fertilizers = %+v, want %+v", got, want)
	}
	got[0].Price = 1
	for _, f := range want {
		if byID, ok := FindFertilizerByID(f.ID); !ok || byID != f {
			t.Errorf("FindFertilizerByID(%q) = %+v (%v), want %+v", f.ID, byID, ok, f)
		}
		if _, ok := FindFertilizerByID(f.Name); ok {
			t.Errorf("FindFertilizerByID(%q) accepted a name", f.Name)
		}
		for _, input := range []string{" " + f.ID + " ", "　" + f.Name + " "} {
			if got, ok := resolveFertilizer(input); !ok || got != f {
				t.Errorf("resolveFertilizer(%q) = %+v (%v), want %+v", input, got, ok, f)
			}
		}
	}
	for _, rejected := range []string{"none", "なし", "unknown"} {
		if _, ok := resolveFertilizer(rejected); ok {
			t.Errorf("resolveFertilizer(%q) = true, want false", rejected)
		}
	}
}

func TestLoadSeedsRejectsInvalidCatalogs(t *testing.T) {
	items, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"empty":                  `[]`,
		"unknown field":          `[{"id": "red", "name": "赤の種", "price": 50, "high_base": 16, "high_rand": 5, "low_base": 2, "low_rand": 2, "high_rate": 25, "extra": 1}]`,
		"trailing content":       `[{"id": "red", "name": "赤の種", "price": 50, "high_base": 16, "high_rand": 5, "low_base": 2, "low_rand": 2, "high_rate": 25}] []`,
		"missing id":             `[{"name": "赤の種", "price": 50, "high_base": 16, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": 25}]`,
		"padded id":              `[{"id": " red ", "name": "赤の種", "price": 50, "high_base": 16, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": 25}]`,
		"duplicate id":           `[{"id": "red", "name": "赤の種", "price": 50, "high_base": 16, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": 25}, {"id": "red", "name": "青の種", "price": 50, "high_base": 16, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": 25}]`,
		"missing name":           `[{"id": "red", "price": 50, "high_base": 16, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": 25}]`,
		"duplicate name":         `[{"id": "red", "name": "赤の種", "price": 50, "high_base": 16, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": 25}, {"id": "blue", "name": "赤の種", "price": 50, "high_base": 16, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": 25}]`,
		"zero price":             `[{"id": "red", "name": "赤の種", "price": 0, "high_base": 16, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": 25}]`,
		"negative price":         `[{"id": "red", "name": "赤の種", "price": -1, "high_base": 16, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": 25}]`,
		"zero high_base":         `[{"id": "red", "name": "赤の種", "price": 50, "high_base": 0, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": 25}]`,
		"negative high_rand":     `[{"id": "red", "name": "赤の種", "price": 50, "high_base": 16, "high_rand": -1, "low_base": 2, "low_rand": 1, "high_rate": 25}]`,
		"zero low_base":          `[{"id": "red", "name": "赤の種", "price": 50, "high_base": 16, "high_rand": 1, "low_base": 0, "low_rand": 1, "high_rate": 25}]`,
		"negative low_rand":      `[{"id": "red", "name": "赤の種", "price": 50, "high_base": 16, "high_rand": 1, "low_base": 2, "low_rand": -1, "high_rate": 25}]`,
		"negative high_rate":     `[{"id": "red", "name": "赤の種", "price": 50, "high_base": 16, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": -1}]`,
		"high_rate over 100":     `[{"id": "red", "name": "赤の種", "price": 50, "high_base": 16, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": 101}]`,
		"unresolvable high item": `[{"id": "red", "name": "赤の種", "price": 50, "high_base": 999, "high_rand": 1, "low_base": 2, "low_rand": 1, "high_rate": 25}]`,
		"unresolvable low item":  `[{"id": "red", "name": "赤の種", "price": 50, "high_base": 16, "high_rand": 1, "low_base": 999, "low_rand": 1, "high_rate": 25}]`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := loadSeeds([]byte(data), items); err == nil {
				t.Errorf("%s: invalid seed catalog accepted", name)
			}
		})
	}
	valid := `[{"id": "a", "name": "種A", "price": 1, "high_base": 16, "high_rand": 0, "low_base": 1, "low_rand": 0, "high_rate": 0}, {"id": "b", "name": "種B", "price": 1, "high_base": 16, "high_rand": 1, "low_base": 1, "low_rand": 1, "high_rate": 100}]`
	if _, err := loadSeeds([]byte(valid), items); err != nil {
		t.Errorf("valid boundary seed catalog rejected: %v", err)
	}
}

func TestLoadFertilizersRejectsInvalidCatalogs(t *testing.T) {
	items, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	noneRow := `{"id": "none", "name": "なし", "price": 0, "prob_bonus": 0, "wither_rate": 10, "yield_bonus": 0, "is_item": false}`
	for name, data := range map[string]string{
		"empty":                  `[]`,
		"unknown field":          `[` + noneRow[:len(noneRow)-1] + `, "extra": 1}]`,
		"trailing content":       `[` + noneRow + `] []`,
		"missing none default":   `[{"id": "rice_bran", "name": "こめぬか", "price": 150, "prob_bonus": 5, "wither_rate": 8, "yield_bonus": 0, "is_item": false}]`,
		"none with price":        `[{"id": "none", "name": "なし", "price": 10, "prob_bonus": 0, "wither_rate": 10, "yield_bonus": 0, "is_item": false}]`,
		"none as item":           `[{"id": "none", "item_id": "item-005", "prob_bonus": 0, "wither_rate": 10, "yield_bonus": 0, "is_item": true}]`,
		"missing id":             `[` + noneRow + `, {"name": "こめぬか", "price": 150, "prob_bonus": 5, "wither_rate": 8, "yield_bonus": 0, "is_item": false}]`,
		"duplicate id":           `[` + noneRow + `, {"id": "a", "name": "甲", "price": 10, "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": false}, {"id": "a", "name": "乙", "price": 10, "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": false}]`,
		"duplicate name":         `[` + noneRow + `, {"id": "a", "name": "甲", "price": 10, "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": false}, {"id": "b", "name": "甲", "price": 10, "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": false}]`,
		"non-item zero price":    `[` + noneRow + `, {"id": "a", "name": "甲", "price": 0, "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": false}]`,
		"non-item missing name":  `[` + noneRow + `, {"id": "a", "price": 10, "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": false}]`,
		"non-item with item_id":  `[` + noneRow + `, {"id": "a", "name": "甲", "price": 10, "item_id": "item-005", "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": false}]`,
		"item missing item_id":   `[` + noneRow + `, {"id": "a", "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": true}]`,
		"item unknown item_id":   `[` + noneRow + `, {"id": "a", "item_id": "item-9999", "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": true}]`,
		"item duplicate item_id": `[` + noneRow + `, {"id": "a", "item_id": "item-005", "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": true}, {"id": "b", "item_id": "item-005", "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": true}]`,
		"item non-zero price":    `[` + noneRow + `, {"id": "a", "item_id": "item-005", "price": 10, "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": true}]`,
		"item explicit name":     `[` + noneRow + `, {"id": "a", "name": "霊樹のしずく", "item_id": "item-005", "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": true}]`,
		"prob_bonus negative":    `[` + noneRow + `, {"id": "a", "name": "甲", "price": 10, "prob_bonus": -1, "wither_rate": 0, "yield_bonus": 0, "is_item": false}]`,
		"prob_bonus over 100":    `[` + noneRow + `, {"id": "a", "name": "甲", "price": 10, "prob_bonus": 101, "wither_rate": 0, "yield_bonus": 0, "is_item": false}]`,
		"wither_rate negative":   `[` + noneRow + `, {"id": "a", "name": "甲", "price": 10, "prob_bonus": 0, "wither_rate": -1, "yield_bonus": 0, "is_item": false}]`,
		"wither_rate over 100":   `[` + noneRow + `, {"id": "a", "name": "甲", "price": 10, "prob_bonus": 0, "wither_rate": 101, "yield_bonus": 0, "is_item": false}]`,
		"yield_bonus negative":   `[` + noneRow + `, {"id": "a", "name": "甲", "price": 10, "prob_bonus": 0, "wither_rate": 0, "yield_bonus": -1, "is_item": false}]`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := loadFertilizers([]byte(data), items); err == nil {
				t.Errorf("%s: invalid fertilizer catalog accepted", name)
			}
		})
	}
	valid := `[` + noneRow + `, {"id": "a", "name": "甲", "price": 1, "prob_bonus": 100, "wither_rate": 100, "yield_bonus": 0, "is_item": false}, {"id": "b", "item_id": "item-005", "prob_bonus": 0, "wither_rate": 0, "yield_bonus": 0, "is_item": true}]`
	if _, _, err := loadFertilizers([]byte(valid), items); err != nil {
		t.Errorf("valid boundary fertilizer catalog rejected: %v", err)
	}
}
