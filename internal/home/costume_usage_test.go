package home

import (
	"context"
	"fmt"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
)

type mockCostumeApplier struct {
	icons []string
}

func (m *mockCostumeApplier) ApplyCostume(_ context.Context, _, icon string) (func(context.Context) error, error) {
	m.icons = append(m.icons, icon)
	return func(context.Context) error { return nil }, nil
}

// Appearances of legacy items 44–56 and 138–140 (_data.cgi:800–919,1543–1570).
func TestUseHomeItem_CostumeConsumption(t *testing.T) {
	t.Parallel()
	catalog, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct{ itemID, male, female string }{
		{"item-044", "chr_001", "chr_001"},
		{"item-045", "chr_005", "chr_005"},
		{"item-046", "chr_012", "chr_007"},
		{"item-047", "chr_004", "chr_004"},
		{"item-048", "chr_014", "chr_014"},
		{"item-049", "chr_021", "chr_021"},
		{"item-050", "chr_023", "chr_023"},
		{"item-051", "chr_003", "chr_003"},
		{"item-052", "chr_015", "chr_015"},
		{"item-053", "chr_013", "chr_013"},
		{"item-054", "chr_011", "chr_011"},
		{"item-055", "chr_016", "chr_017"},
		{"item-056", "chr_002", "chr_018"},
		{"item-138", "chr_027", "chr_027"},
		{"item-139", "chr_025", "chr_025"},
		{"item-140", "chr_034", "chr_028"},
	}
	for _, tt := range tests {
		for gender, want := range map[string]string{"m": tt.male, "f": tt.female} {
			t.Run(tt.itemID+"/"+gender, func(t *testing.T) {
				t.Parallel()
				chars := map[string]corecharacter.Character{"char-1": {ID: "char-1", Gender: corecharacter.Gender(gender)}}
				reader := &mockCharReader{chars: chars}
				inst, err := coreitem.NewInstance(tt.itemID, 1)
				if err != nil {
					t.Fatal(err)
				}
				inv, err := coreinventory.New("char-1")
				if err != nil {
					t.Fatal(err)
				}
				if err := inv.Add(inst); err != nil {
					t.Fatal(err)
				}
				invs := map[string]coreinventory.Inventory{"char-1": inv}
				applier := &mockCostumeApplier{}
				svc, err := newHomeTestService(
					&mockHomeRepo{homes: make(map[string]CharacterHome)},
					reader,
					WithCharacterUpdater(&mockCharUpdater{chars: chars}),
					WithEconomy(&mockTransactionRunner{chars: chars, invs: invs}),
					WithInventoryManager(&mockInventoryManager{invs: invs}),
					WithItemCatalog(catalog),
				)
				if err != nil {
					t.Fatal(err)
				}
				svc.SetCostumeApplier(applier)

				res, err := svc.UseHomeItem(context.Background(), "char-1", inst.ID)
				if err != nil {
					t.Fatal(err)
				}
				if !res.Consumed || len(applier.icons) != 1 {
					t.Fatalf("consumed=%v icons=%v", res.Consumed, applier.icons)
				}
				if effect, icon := outcomeOf(res).Effect, applier.icons[0]; effect != HomeItemEffectCostume || icon != want {
					t.Errorf("effect=%q icon=%q, want icon %q", effect, icon, want)
				}
			})
		}
	}
}

// Every number of legacy items 43 and 141 is drawn alike; those the original
// has no picture for show one fixed look (_data.cgi:789–796,1572–1577).
func TestDrawnAppearances(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		itemID, prefix, otherwise string
		numbers, undrawn          int
		effect                    HomeItemEffect
		looks                     map[int]string // by the drawn number
	}{
		{"item-043", "mon", "chr_038", 108, 43, HomeItemEffectMonsterForm,
			map[int]string{1: "mon_001", 4: "mon_004", 5: "chr_038", 38: "mon_038", 99: "chr_038", 104: "chr_038", 108: "mon_108"}},
		{"item-141", "chr", "chr_098", 40, 2, HomeItemEffectTransformScroll,
			map[int]string{1: "chr_001", 38: "chr_038", 39: "chr_098", 40: "chr_098"}},
	} {
		otherwise := 0
		for no := 1; no <= tt.numbers; no++ {
			applier := &mockCostumeApplier{}
			rng := &boundRNG{value: no - 1}
			svc := &Service{rng: rng, costumeApplier: applier}
			got, err := svc.applyCostumeConsumable(context.Background(), &corecharacter.Character{ID: "char-1"}, coreitem.Definition{ID: tt.itemID})
			if err != nil || got.Effect != tt.effect || rng.bound != tt.numbers {
				t.Fatalf("%s %d: effect=%q drawn from %d, err=%v", tt.itemID, no, got.Effect, rng.bound, err)
			}
			icon := applier.icons[0]
			if want, ok := tt.looks[no]; ok && icon != want {
				t.Errorf("%s %d looks like %s, want %s", tt.itemID, no, icon, want)
			}
			if icon == tt.otherwise && icon != fmt.Sprintf("%s_%03d", tt.prefix, no) {
				otherwise++
			} else if icon != fmt.Sprintf("%s_%03d", tt.prefix, no) {
				t.Errorf("%s %d looks like %s", tt.itemID, no, icon)
			}
		}
		if otherwise != tt.undrawn {
			t.Errorf("%s: %d numbers show the fixed look, want %d", tt.itemID, otherwise, tt.undrawn)
		}
	}
}

// boundRNG returns value and records the bound it was asked for.
type boundRNG struct{ value, bound int }

func (r *boundRNG) Intn(n int) int { r.bound = n; return r.value }
func (*boundRNG) Float64() float64 { return 0 }
