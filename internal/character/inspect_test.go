package character_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
)

type inspectFakes struct {
	chars   map[string]corecharacter.Character
	invs    map[string]coreinventory.Inventory
	charErr error
	invErr  error
}

func (f *inspectFakes) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	if f.charErr != nil {
		return corecharacter.Character{}, f.charErr
	}
	if c, ok := f.chars[id]; ok {
		return c, nil
	}
	return corecharacter.Character{}, corecharacter.ErrNotFound
}

func (f *inspectFakes) FindByName(_ context.Context, name string) (corecharacter.Character, error) {
	for _, c := range f.chars {
		if c.Name == name {
			return c, nil
		}
	}
	return corecharacter.Character{}, corecharacter.ErrNotFound
}

type inspectInventory struct{ *inspectFakes }

func (f inspectInventory) FindByCharacterID(_ context.Context, id string) (coreinventory.Inventory, error) {
	if f.invErr != nil {
		return coreinventory.Inventory{}, f.invErr
	}
	if i, ok := f.invs[id]; ok {
		return i, nil
	}
	return coreinventory.New(id)
}

type inspectItems map[string]string

func (m inspectItems) FindByID(id string) (coreitem.Definition, error) {
	if name, ok := m[id]; ok {
		return coreitem.Definition{ID: id, Name: name}, nil
	}
	return coreitem.Definition{}, errors.New("not found")
}

func newInspector(f *inspectFakes) character.Inspector {
	return character.Inspector{Characters: f, Players: character.StubPlayers{}, Inventory: inspectInventory{f},
		Items: inspectItems{"weapon-1": "鋼の剣", "armor-1": "鉄の鎧", "item-001": "やくそう"}}
}

func carryBob(t *testing.T, f *inspectFakes, items []coreitem.Instance) {
	t.Helper()
	inv, _ := coreinventory.New("char-2")
	for _, it := range items {
		if err := inv.Add(it); err != nil {
			t.Fatal(err)
		}
	}
	f.invs["char-2"] = inv
}

func TestInspect(t *testing.T) {
	ctx := context.Background()
	f := &inspectFakes{chars: map[string]corecharacter.Character{
		"char-1": {ID: "char-1", Name: "Alice", Money: 1},
		"char-2": {ID: "char-2", Name: "Bob", Gender: "m", Level: 25, JobID: "warrior", SP: 4, OldJobID: "mage", OldSP: 2,
			Tired: 30, Money: 12345, Stats: corecharacter.Stats{MaxHP: 90, MaxMP: 20, Attack: 11, Defense: 12, Agility: 13},
			WeaponCustomName: "Bobの剣", ArmorCustomName: "Bobの鎧"},
	}, invs: map[string]coreinventory.Inventory{}}
	armor := coreitem.Instance{ID: "armor-bob", DefinitionID: "armor-1", Quantity: 1, EnhancementLevel: 2}
	sword := coreitem.Instance{ID: "sword-bob", DefinitionID: "weapon-1", Quantity: 1, EnhancementLevel: 5}
	carryBob(t, f, []coreitem.Instance{armor})
	svc := newInspector(f)

	// Armor is shown without a weapon, unlike legacy's "if $p{wea}" copy defect.
	res, err := svc.Inspect(ctx, "char-1", "char-2", "")
	if err != nil {
		t.Fatal(err)
	}
	want := character.InspectResult{
		CharacterID: "char-2", Name: "Bob", Gender: "m", Level: 25, JobID: "warrior", SP: 4, OldJobID: "mage", OldSP: 2,
		Tired: 30, MaxHP: 90, MaxMP: 20, Attack: 11, Defense: 12, Agility: 13,
		Armor: &character.EquippedItemInfo{InstanceID: "armor-bob", DefinitionID: "armor-1", Name: "鉄の鎧", CustomName: "Bobの鎧", EnhancementLevel: 2},
	}
	if !reflect.DeepEqual(res, want) {
		t.Fatalf("got %+v, want %+v", res, want)
	}

	carryBob(t, f, []coreitem.Instance{armor, sword})
	res, err = svc.Inspect(ctx, "char-1", "", "Bob")
	if err != nil || res.CharacterID != "char-2" ||
		res.Weapon == nil || res.Weapon.Name != "鋼の剣" || res.Weapon.CustomName != "Bobの剣" || res.Weapon.EnhancementLevel != 5 ||
		res.Armor == nil || res.Armor.Name != "鉄の鎧" || res.Armor.CustomName != "Bobの鎧" || res.Armor.EnhancementLevel != 2 {
		t.Fatalf("by name: %+v %v", res, err)
	}

	// Omitted or missing targets fall back to the inspector (legacy shiraberu).
	for _, target := range [][2]string{{"", ""}, {"nonexistent", ""}, {"", "NonExistent"}, {"char-1", ""}} {
		res, err := svc.Inspect(ctx, "char-1", target[0], target[1])
		if err != nil || res.CharacterID != "char-1" || !res.Self {
			t.Fatalf("%v: %+v %v", target, res, err)
		}
	}
}

func TestInspect_ShowsTheHeldToolIndependentlyOfSlots(t *testing.T) {
	tool := func(id string, quantity int) coreitem.Instance {
		return coreitem.Instance{ID: "held-" + id, DefinitionID: id, Quantity: quantity}
	}
	for name, tc := range map[string]struct {
		items []coreitem.Instance
		want  string
	}{
		"empty hand":  {items: []coreitem.Instance{{ID: "sword-bob", DefinitionID: "weapon-1", Quantity: 1}}},
		"consumable":  {items: []coreitem.Instance{tool("item-001", 1)}, want: "item-001"},
		"shield":      {items: []coreitem.Instance{tool("item-161", 1)}, want: "item-161"},
		"accessory":   {items: []coreitem.Instance{tool("item-012", 1)}, want: "item-012"},
		"two tools":   {items: []coreitem.Instance{tool("item-001", 1), tool("item-012", 1)}},
		"stacked row": {items: []coreitem.Instance{tool("item-001", 2)}},
	} {
		t.Run(name, func(t *testing.T) {
			f := &inspectFakes{chars: map[string]corecharacter.Character{"char-2": {ID: "char-2", Name: "Bob"}},
				invs: map[string]coreinventory.Inventory{}}
			// Set directly: writers refuse the ambiguous rows that older data may hold.
			f.invs["char-2"] = coreinventory.Inventory{CharacterID: "char-2", Items: tc.items}
			res, err := newInspector(f).Inspect(context.Background(), "char-1", "char-2", "")
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			if res.Accessory != nil {
				got = res.Accessory.DefinitionID
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %q", res.Accessory, tc.want)
			}
		})
	}
}

func TestInspect_PreservesReadFailures(t *testing.T) {
	storage := errors.New("storage down")
	for name, inject := range map[string]func(*inspectFakes){
		"character": func(f *inspectFakes) { f.charErr = storage },
		"inventory": func(f *inspectFakes) { f.invErr = storage },
	} {
		t.Run(name, func(t *testing.T) {
			f := &inspectFakes{chars: map[string]corecharacter.Character{"char-2": {ID: "char-2", Name: "Bob"}}}
			inject(f)
			if _, err := newInspector(f).Inspect(context.Background(), "char-1", "char-2", ""); !errors.Is(err, storage) {
				t.Fatalf("got %v, want storage error", err)
			}
		})
	}
}

func TestInspect_AccessoryFallbackName(t *testing.T) {
	f := &inspectFakes{chars: map[string]corecharacter.Character{"char-2": {ID: "char-2", Name: "Bob"}},
		invs: map[string]coreinventory.Inventory{}}
	carryBob(t, f, []coreitem.Instance{{ID: "acc-1", DefinitionID: "unknown-ring", Quantity: 1}})
	res, err := newInspector(f).Inspect(context.Background(), "char-1", "char-2", "")
	if err != nil || res.Accessory == nil || res.Accessory.Name != "unknown-ring" {
		t.Fatalf("got %+v %v", res.Accessory, err)
	}
}

func TestNewInspectorRequiresDependencies(t *testing.T) {
	full := newInspector(&inspectFakes{})
	full.RNG = &rollRNG{}
	if _, err := character.NewInspector(full); err != nil {
		t.Fatal(err)
	}
	for name, drop := range map[string]func(*character.Inspector){
		"characters": func(s *character.Inspector) { s.Characters = nil },
		"players":    func(s *character.Inspector) { s.Players = nil },
		"inventory":  func(s *character.Inspector) { s.Inventory = nil },
		"items":      func(s *character.Inspector) { s.Items = nil },
		"rng":        func(s *character.Inspector) { s.RNG = nil },
	} {
		missing := full
		drop(&missing)
		if _, err := character.NewInspector(missing); !errors.Is(err, character.ErrMissingDependency) {
			t.Errorf("without %s: err = %v", name, err)
		}
	}
}
