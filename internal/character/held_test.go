package character_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
)

func TestHeld_ProjectsLegacyHandsIndependentlyOfSlots(t *testing.T) {
	bob := corecharacter.Character{ID: "char-2", Name: "Bob", WeaponCustomName: "Bobの剣", ArmorCustomName: "Bobの鎧"}
	held := func(t *testing.T, items ...coreitem.Instance) character.HeldItems {
		t.Helper()
		f := &inspectFakes{equips: map[string]coreequipment.Equipment{}, invs: map[string]coreinventory.Inventory{}}
		equipBob(t, f, items, nil) // nothing equipped: hands do not follow equipment slots
		got, err := character.Inspector{Inventory: inspectInventory{f}, Items: inspectItems{"armor-1": "鉄の鎧", "item-001": "やくそう", "item-140": "盾", "item-150": "指輪"}}.Held(context.Background(), bob)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	hand := func(id, def, name, custom string, qty int) *character.HeldItem {
		return &character.HeldItem{EquippedItemInfo: character.EquippedItemInfo{InstanceID: id, DefinitionID: def, Name: name, CustomName: custom}, Quantity: qty}
	}
	for name, tc := range map[string]struct {
		items []coreitem.Instance
		want  character.HeldItems
	}{
		"empty":      {},
		"armor only": {items: []coreitem.Instance{{ID: "a", DefinitionID: "armor-1", Quantity: 1}}, want: character.HeldItems{Armor: hand("a", "armor-1", "鉄の鎧", "Bobの鎧", 1)}},
		"consumable": {items: []coreitem.Instance{{ID: "i", DefinitionID: "item-001", Quantity: 1}}, want: character.HeldItems{Item: hand("i", "item-001", "やくそう", "", 1)}},
		"accessory":  {items: []coreitem.Instance{{ID: "r", DefinitionID: "item-150", Quantity: 1}}, want: character.HeldItems{Item: hand("r", "item-150", "指輪", "", 1)}},
		"shield":     {items: []coreitem.Instance{{ID: "s", DefinitionID: "item-140", Quantity: 1}}, want: character.HeldItems{Item: hand("s", "item-140", "盾", "", 1)}},
		"all hands": {items: []coreitem.Instance{{ID: "w", DefinitionID: "weapon-99", Quantity: 1}, {ID: "a", DefinitionID: "armor-1", Quantity: 1}, {ID: "i", DefinitionID: "item-001", Quantity: 1}},
			want: character.HeldItems{Weapon: hand("w", "weapon-99", "weapon-99", "Bobの剣", 1), Armor: hand("a", "armor-1", "鉄の鎧", "Bobの鎧", 1), Item: hand("i", "item-001", "やくそう", "", 1)}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := held(t, tc.items...); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestHeld_PreservesReadFailure(t *testing.T) {
	storage := errors.New("storage down")
	f := &inspectFakes{invErr: storage}
	if _, err := newInspector(f).Held(context.Background(), corecharacter.Character{ID: "char-2"}); !errors.Is(err, storage) {
		t.Fatalf("got %v, want storage error", err)
	}
}

// rollRNG returns roll and records each requested bound.
type rollRNG struct {
	random.Generator
	roll   int
	bounds []int
}

func (r *rollRNG) Intn(n int) int {
	r.bounds = append(r.bounds, n)
	return min(r.roll, n-1)
}

func TestNewStatusHeader_AdjustsStoredStatsByCarriedWeaponAndArmor(t *testing.T) {
	hand := func(def string) *character.HeldItem {
		return &character.HeldItem{EquippedItemInfo: character.EquippedItemInfo{DefinitionID: def}}
	}
	stats := corecharacter.Stats{Attack: 30, Defense: 20, Agility: 10}
	for name, tc := range map[string]struct {
		held                   character.HeldItems
		agility                int
		wantAt, wantDf, wantAg int
		wantBounds             []int
	}{
		"empty hands": {wantAt: 30, wantDf: 20, wantAg: 10},
		// 竹の槍 (+4, weight 2) and 皮の鎧 (+12, weight 4).
		"fixed gear":    {held: character.HeldItems{Weapon: hand("weapon-2"), Armor: hand("armor-4")}, wantAt: 34, wantDf: 32, wantAg: 4},
		"agility floor": {held: character.HeldItems{Weapon: hand("weapon-2"), Armor: hand("armor-4")}, agility: 3, wantAt: 34, wantDf: 32, wantAg: 0},
		// いばらのむち attacks for rand(15) with weight 5.
		"variable weapon": {held: character.HeldItems{Weapon: hand("weapon-5")}, wantAt: 37, wantDf: 20, wantAg: 5, wantBounds: []int{15}},
		// ガイアの剣 rolls rand(at*1.2) from the stored attack; the item hand is ignored.
		"stat-scaled weapon": {held: character.HeldItems{Weapon: hand("weapon-33"), Item: hand("item-150")}, wantAt: 37, wantDf: 20, wantAg: 0, wantBounds: []int{36}},
		// 竜神の剣 shows only its table roll; the battle-only level revision (+75 at Lv50) is excluded.
		"revised weapon": {held: character.HeldItems{Weapon: hand("weapon-69")}, wantAt: 37, wantDf: 20, wantAg: 0, wantBounds: []int{36}},
	} {
		t.Run(name, func(t *testing.T) {
			char := corecharacter.Character{Level: 50, Stats: stats}
			if tc.agility != 0 {
				char.Stats.Agility = tc.agility
			}
			rng := &rollRNG{roll: 7}
			got := character.NewStatusHeader(char, tc.held, rng)
			if got.Held != tc.held || got.Attack != tc.wantAt || got.Defense != tc.wantDf || got.Agility != tc.wantAg || !slices.Equal(rng.bounds, tc.wantBounds) {
				t.Fatalf("got %+v bounds %v, want at=%d df=%d ag=%d bounds %v", got, rng.bounds, tc.wantAt, tc.wantDf, tc.wantAg, tc.wantBounds)
			}
		})
	}
}

func TestStatusHeader_ReadsHandsOnceAndPreservesReadFailure(t *testing.T) {
	f := &inspectFakes{equips: map[string]coreequipment.Equipment{}, invs: map[string]coreinventory.Inventory{}}
	bob := corecharacter.Character{ID: "char-2", Stats: corecharacter.Stats{Attack: 30, Defense: 20, Agility: 10}}
	equipBob(t, f, []coreitem.Instance{{ID: "w", DefinitionID: "weapon-2", Quantity: 1}}, nil)
	got, err := character.Inspector{Inventory: inspectInventory{f}, Items: inspectItems{}, RNG: &rollRNG{}}.StatusHeader(context.Background(), bob)
	if err != nil || got.Held.Weapon == nil || got.Attack != 34 || got.Agility != 8 {
		t.Fatalf("got %+v, %v", got, err)
	}
	storage := errors.New("storage down")
	if _, err := newInspector(&inspectFakes{invErr: storage}).StatusHeader(context.Background(), bob); !errors.Is(err, storage) {
		t.Fatalf("got %v, want storage error", err)
	}
}
