package database

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/gemstore"
)

// Item IDs are unique across characters, so a save must never touch a row that another one holds.
func TestItemSavesRejectAnotherCharactersItem(t *testing.T) {
	db := OpenTestDB(t)
	ctx := context.Background()
	inventories, err := NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depots, err := NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	gemBoxes, err := NewGemBoxRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, store := range []struct {
		name string
		save func(characterID string, items []item.Instance) error
		load func(characterID string) ([]item.Instance, error)
	}{
		{
			"inventory",
			func(id string, items []item.Instance) error {
				return inventories.Save(ctx, coreinventory.Inventory{CharacterID: id, Items: items})
			},
			func(id string) ([]item.Instance, error) {
				inv, err := inventories.FindByCharacterID(ctx, id)
				return inv.Items, err
			},
		},
		{
			"depot",
			func(id string, items []item.Instance) error {
				return depots.Save(ctx, depot.Depot{CharacterID: id, Capacity: len(items), Items: items})
			},
			func(id string) ([]item.Instance, error) {
				dep, err := depots.FindByCharacterID(ctx, id)
				if err == nil && dep.Capacity != len(dep.Items) { // saved before the items
					err = fmt.Errorf("capacity %d of a rejected save", dep.Capacity)
				}
				return dep.Items, err
			},
		},
		{
			"gem box",
			func(id string, items []item.Instance) error {
				return gemBoxes.Save(ctx, gemstore.GemBox{CharacterID: id, Capacity: 15, Items: items})
			},
			func(id string) ([]item.Instance, error) {
				box, err := gemBoxes.FindByCharacterID(ctx, id)
				return box.Items, err
			},
		},
	} {
		t.Run(store.name, func(t *testing.T) {
			owner, err := CreateTestCharacter(ctx, db, "Item owner")
			if err != nil {
				t.Fatal(err)
			}
			RegisterCharacterCleanup(t, db, owner)
			other, err := CreateTestCharacter(ctx, db, "Item other")
			if err != nil {
				t.Fatal(err)
			}
			RegisterCharacterCleanup(t, db, owner, other)
			held := func(characterID, suffix, definition string) item.Instance {
				return item.Instance{ID: characterID[:30] + suffix, DefinitionID: definition, Quantity: 1}
			}
			owned := []item.Instance{held(owner.ID, "01", "weapon-01"), held(owner.ID, "02", "weapon-03")}
			own := []item.Instance{held(other.ID, "01", "weapon-02"), held(other.ID, "02", "weapon-04")}
			for id, items := range map[string][]item.Instance{owner.ID: owned, other.ID: own} {
				if err := store.save(id, items); err != nil {
					t.Fatal(err)
				}
			}

			foreign := owned[0]
			foreign.DefinitionID = "armor-01"
			// Before it reaches the foreign item, the same save adds an item and drops an own one, and it
			// would move the foreign item from the first place.
			err = store.save(other.ID, []item.Instance{held(other.ID, "03", "weapon-05"), own[0], foreign})
			if err == nil || !strings.Contains(err.Error(), "belongs to another character") {
				t.Errorf("err = %v, want the item rejected", err)
			}
			for id, want := range map[string][]item.Instance{owner.ID: owned, other.ID: own} {
				if got, err := store.load(id); err != nil || !slices.Equal(got, want) {
					t.Errorf("rejected save left %+v, %v; want %+v", got, err, want)
				}
			}
		})
	}
}
