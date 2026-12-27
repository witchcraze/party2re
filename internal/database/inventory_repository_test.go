package database

import (
	"context"
	"testing"

	"github.com/witchcraze/party2re/internal/core/item"
)

func TestInventoryRepositoryPersistsAndLoadsInventory(t *testing.T) {
	db := OpenTestDB(t)

	character, err := CreateTestCharacter(context.Background(), db, "Inventory Test")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, character)

	instance, err := item.NewInstance("potion", 1)
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := CreateTestInventoryWithItems(context.Background(), db, character.ID, []item.Instance{instance})
	if err != nil {
		t.Fatal(err)
	}

	repository, err := NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	got, err := repository.FindByCharacterID(context.Background(), character.ID)
	if err != nil {
		t.Fatalf("FindByCharacterID() error = %v", err)
	}
	if got.CharacterID != inventory.CharacterID || got.Quantity(instance.DefinitionID) != instance.Quantity {
		t.Fatalf("FindByCharacterID() = %#v, want %#v", got, inventory)
	}
}
