package database

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/contest"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/store"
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

func TestStoreAndPhotoWritesRejectAnotherCharactersRow(t *testing.T) {
	db := OpenTestDB(t)
	ctx := context.Background()

	storeRepo, err := NewStoreRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	contestRepo, err := NewContestRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	owner, err := CreateTestCharacter(ctx, db, "Row owner")
	if err != nil {
		t.Fatal(err)
	}
	other, err := CreateTestCharacter(ctx, db, "Row other")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, owner, other)

	now := time.Now().UTC().Truncate(time.Microsecond)
	st := store.Store{
		ID:          "st_" + owner.ID,
		CharacterID: owner.ID,
		TownID:      "town1",
		StoreName:   "Owner Shop",
		HouseStyle:  "001",
		Wallpaper:   "bg_none",
		ExpiresAt:   now.Add(24 * time.Hour),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := storeRepo.SaveStore(ctx, st); err != nil {
		t.Fatalf("SaveStore(owner): %v", err)
	}
	t.Cleanup(func() {
		if err := storeRepo.DeleteStore(context.Background(), st.ID); err != nil {
			t.Errorf("cleanup DeleteStore %s: %v", st.ID, err)
		}
	})

	t.Run("SaveStore", func(t *testing.T) {
		foreign := st
		foreign.CharacterID = other.ID
		foreign.StoreName = "Hijacked Shop"
		err := storeRepo.SaveStore(ctx, foreign)
		if err == nil || !strings.Contains(err.Error(), "belongs to another character") {
			t.Fatalf("SaveStore(foreign) err = %v, want owner mismatch error", err)
		}
		got, err := storeRepo.GetStoreByCharacterID(ctx, owner.ID)
		if err != nil {
			t.Fatalf("GetStoreByCharacterID(owner): %v", err)
		}
		if got.StoreName != st.StoreName || got.CharacterID != owner.ID {
			t.Fatalf("owner store mutated to %+v, want name=%q owner=%s", got, st.StoreName, owner.ID)
		}
	})

	t.Run("SaveSale", func(t *testing.T) {
		sale := store.Sale{
			ID:               "sale_" + owner.ID,
			StoreID:          st.ID,
			CharacterID:      owner.ID,
			SlotNumber:       1,
			ItemDefinitionID: "wpn_001",
			Quantity:         1,
			SaleType:         store.SaleTypeGold,
			Price:            1000,
			CreatedAt:        now,
		}
		if err := storeRepo.SaveSale(ctx, sale); err != nil {
			t.Fatalf("SaveSale(owner): %v", err)
		}
		t.Cleanup(func() {
			if err := storeRepo.DeleteSale(context.Background(), sale.ID); err != nil {
				t.Errorf("cleanup DeleteSale %s: %v", sale.ID, err)
			}
		})

		foreign := sale
		foreign.CharacterID = other.ID
		foreign.Price = 1
		err := storeRepo.SaveSale(ctx, foreign)
		if err == nil || !strings.Contains(err.Error(), "belongs to another character") {
			t.Fatalf("SaveSale(foreign) err = %v, want owner mismatch error", err)
		}
		sales, err := storeRepo.GetSalesByStoreID(ctx, st.ID)
		if err != nil {
			t.Fatalf("GetSalesByStoreID: %v", err)
		}
		if len(sales) != 1 || sales[0].Price != 1000 || sales[0].CharacterID != owner.ID {
			t.Fatalf("owner sale mutated to %+v, want price=1000 owner=%s", sales, owner.ID)
		}
	})

	t.Run("SaveInterior and UpdateInteriorName", func(t *testing.T) {
		interior := store.Interior{
			ID:          "int_" + owner.ID,
			StoreID:     st.ID,
			CharacterID: owner.ID,
			FurnitureID: "001",
			Name:        "元の机",
			SlotIndex:   0,
			CreatedAt:   now,
		}
		if err := storeRepo.SaveInterior(ctx, interior); err != nil {
			t.Fatalf("SaveInterior(owner): %v", err)
		}
		t.Cleanup(func() {
			if err := storeRepo.DeleteInteriorsByStoreID(context.Background(), st.ID); err != nil {
				t.Errorf("cleanup DeleteInteriorsByStoreID %s: %v", st.ID, err)
			}
		})

		foreign := interior
		foreign.CharacterID = other.ID
		foreign.Name = "乗っ取り机"
		err := storeRepo.SaveInterior(ctx, foreign)
		if err == nil || !strings.Contains(err.Error(), "belongs to another character") {
			t.Fatalf("SaveInterior(foreign) err = %v, want owner mismatch error", err)
		}

		if err := storeRepo.UpdateInteriorName(ctx, other.ID, interior.ID, "乗っ取り机"); !errors.Is(err, store.ErrInteriorNotFound) {
			t.Fatalf("UpdateInteriorName(other) err = %v, want %v", err, store.ErrInteriorNotFound)
		}

		// Owner renaming to the same name still succeeds under clientFoundRows=false.
		if err := storeRepo.UpdateInteriorName(ctx, owner.ID, interior.ID, interior.Name); err != nil {
			t.Fatalf("UpdateInteriorName(owner, same name) err = %v, want nil", err)
		}

		interiors, err := storeRepo.GetInteriorsByStoreID(ctx, st.ID)
		if err != nil {
			t.Fatalf("GetInteriorsByStoreID: %v", err)
		}
		if len(interiors) != 1 || interiors[0].Name != "元の机" || interiors[0].CharacterID != owner.ID {
			t.Fatalf("owner interior mutated to %+v, want name=%q owner=%s", interiors, "元の机", owner.ID)
		}
	})

	t.Run("SavePhoto", func(t *testing.T) {
		photo := contest.Photo{
			ID:          id.New(),
			CharacterID: owner.ID,
			Capture: contest.ScreenshotCapture{
				Title: "Owner Photo",
			},
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := contestRepo.SavePhoto(ctx, photo); err != nil {
			t.Fatalf("SavePhoto(owner): %v", err)
		}
		t.Cleanup(func() {
			if err := contestRepo.DeletePhoto(context.Background(), photo.ID); err != nil {
				t.Errorf("cleanup DeletePhoto %s: %v", photo.ID, err)
			}
		})

		foreign := photo
		foreign.CharacterID = other.ID
		foreign.Capture.Title = "Hijacked Photo"
		err := contestRepo.SavePhoto(ctx, foreign)
		if err == nil || !strings.Contains(err.Error(), "belongs to another character") {
			t.Fatalf("SavePhoto(foreign) err = %v, want owner mismatch error", err)
		}

		got, err := contestRepo.FindPhotoByID(ctx, photo.ID)
		if err != nil {
			t.Fatalf("FindPhotoByID: %v", err)
		}
		if got.Capture.Title != "Owner Photo" || got.CharacterID != owner.ID {
			t.Fatalf("owner photo mutated to %+v, want title=%q owner=%s", got, "Owner Photo", owner.ID)
		}
	})

	t.Run("SaveEntry", func(t *testing.T) {
		entry := contest.ContestEntry{
			ID:            id.New(),
			Round:         1_000_000_000 + rand.IntN(1_000_000_000), // apart from the rounds other tests hold
			CharacterID:   owner.ID,
			CharacterName: owner.Name,
			Title:         "Owner Entry",
			PhotoID:       id.New(),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := contestRepo.SaveEntry(ctx, entry); err != nil {
			t.Fatalf("SaveEntry(owner): %v", err)
		}
		entry.Votes = 3
		if err := contestRepo.SaveEntry(ctx, entry); err != nil {
			t.Fatalf("SaveEntry(owner, again): %v", err)
		}

		sameID, sameTitle := entry, entry
		sameID.Title = "Hijacked Entry"
		sameTitle.ID = id.New()
		for name, foreign := range map[string]contest.ContestEntry{"id": sameID, "round and title": sameTitle} {
			foreign.CharacterID, foreign.CharacterName, foreign.Votes = other.ID, other.Name, 99
			err := contestRepo.SaveEntry(ctx, foreign)
			if err == nil || !strings.Contains(err.Error(), "belongs to another character") {
				t.Errorf("SaveEntry(foreign, same %s) err = %v, want owner mismatch error", name, err)
			}
			got, err := contestRepo.ListEntriesByRound(ctx, entry.Round)
			if err != nil {
				t.Fatalf("ListEntriesByRound: %v", err)
			}
			if len(got) != 1 || got[0].ID != entry.ID || got[0].CharacterID != owner.ID || got[0].CharacterName != owner.Name || got[0].Title != entry.Title || got[0].Votes != 3 {
				t.Errorf("same %s left %+v, want only %+v", name, got, entry)
			}
		}
	})

	t.Run("SaveFutureMemory", func(t *testing.T) {
		memories, err := NewFutureMemoryRepository(db)
		if err != nil {
			t.Fatal(err)
		}
		memory := corecharacter.FutureMemory{ID: id.New(), CharacterID: owner.ID, JobID: "job-1", OldJobID: "job-2", Level: 10, CreatedAt: now}
		if err := memories.Save(ctx, memory); err != nil {
			t.Fatalf("Save(owner): %v", err)
		}
		memory.Level = 11
		if err := memories.Save(ctx, memory); err != nil {
			t.Fatalf("Save(owner, again): %v", err)
		}

		foreign := memory
		foreign.CharacterID, foreign.Level = other.ID, 99
		if err := memories.Save(ctx, foreign); err == nil || !strings.Contains(err.Error(), "belongs to another character") {
			t.Errorf("Save(foreign) err = %v, want owner mismatch error", err)
		}
		got, err := memories.FindByCharacterID(ctx, owner.ID)
		if err != nil {
			t.Fatalf("FindByCharacterID: %v", err)
		}
		if len(got) != 1 || got[0].ID != memory.ID || got[0].Level != 11 || got[0].JobID != memory.JobID {
			t.Errorf("owner memories = %+v, want only %+v", got, memory)
		}
	})
}
