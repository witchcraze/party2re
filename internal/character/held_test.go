package character_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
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
