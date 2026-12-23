package casino

import (
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/core/item"
)

// Expected rows come from party2/lib/casino.cgi:41-65.
func TestPrizeCatalog(t *testing.T) {
	want := []Prize{
		{100, "item-004", "賢者の石", 3},
		{300, "item-012", "祈りの指輪", 3},
		{700, "item-006", "霊樹の葉", 3},
		{2000, "item-032", "物真似の心", 3},
		{4000, "item-038", "幻獣の実", 3},
		{5000, "item-039", "ギャンブルハート", 3},
		{8000, "armor-34", "危ない水着", 2},
		{30000, "weapon-31", "必殺のピアス", 1},
		{70000, "weapon-40", "流銀の剣", 1},
		{80000, "weapon-38", "茨の霊鞭", 1},
		{180000, "item-106", "金の鶏", 3},
		{200000, "item-105", "幸せのくつ", 3},
		{1000000, "item-231", "宇宙の壁紙", 3},
		{1000001, "item-232", "蟻地獄の壁紙", 3},
		{1000002, "item-233", "炎の壁紙", 3},
		{1000003, "item-234", "墓場の壁紙", 3},
		{1000004, "item-235", "図書館の壁紙", 3},
		{1000005, "item-236", "要塞の壁紙", 3},
	}
	got := GetPrizes()
	if !slices.Equal(got, want) {
		t.Fatalf("prizes %+v, want %+v", got, want)
	}
	got[0].CostCoins = 1
	if p, err := GetPrizeByCost(100); err != nil || p != want[0] {
		t.Errorf("100 coins: got %+v (err: %v), want %+v", p, err, want[0])
	}
	if _, err := GetPrizeByCost(9999999); !errors.Is(err, ErrPrizeNotFound) {
		t.Errorf("unknown cost: got %v, want ErrPrizeNotFound", err)
	}
}

func TestLoadPrizesRejectsInvalidCatalogs(t *testing.T) {
	items, err := item.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"empty":            `[]`,
		"unknown field":    `[{"cost_coins": 100, "item_id": "item-004", "item_name": "x"}]`,
		"trailing content": `[{"cost_coins": 100, "item_id": "item-004"}] []`,
		"missing cost":     `[{"item_id": "item-004"}]`,
		"negative cost":    `[{"cost_coins": -1, "item_id": "item-004"}]`,
		"duplicate cost":   `[{"cost_coins": 100, "item_id": "item-004"}, {"cost_coins": 100, "item_id": "item-012"}]`,
		"missing item":     `[{"cost_coins": 100}]`,
		"unknown item":     `[{"cost_coins": 100, "item_id": "item-9999"}]`,
	} {
		if _, err := loadPrizes([]byte(data), items); err == nil {
			t.Errorf("%s: invalid catalog accepted", name)
		}
	}
	if _, err := loadPrizes([]byte(`[{"cost_coins": 100, "item_id": "item-004"}]`), items); err != nil {
		t.Errorf("valid catalog rejected: %v", err)
	}
}
