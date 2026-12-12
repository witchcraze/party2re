package collection_test

import (
	"context"
	"testing"

	"github.com/witchcraze/party2re/internal/collection"
	"github.com/witchcraze/party2re/internal/database"
)

func TestCollectionServiceDatabaseIntegration(t *testing.T) {
	db := database.OpenTestDB(t)

	collectionRepo, err := database.NewCollectionRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	svc, err := collection.NewService(collectionRepo, 286, 150)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Create character
	char, err := database.CreateTestCharacter(ctx, db, "FullCollector")
	if err != nil {
		t.Fatal(err)
	}

	// 2. Record monster defeats
	_ = svc.RecordMonsterDefeat(ctx, char.ID, collection.DefeatedMonsterRecord{
		MonsterID:        "mon_dragon",
		MonsterName:      "Red Dragon",
		Habitat:          "Volcano",
		Icon:             "mon/100.gif",
		HP:               200,
		Attack:           150,
		Defense:          100,
		Agility:          80,
		ExperienceReward: 500,
		GoldReward:       300,
	})
	_ = svc.RecordMonsterDefeat(ctx, char.ID, collection.DefeatedMonsterRecord{
		MonsterID:        "mon_phoenix",
		MonsterName:      "Phoenix",
		Habitat:          "Peak",
		Icon:             "mon/101.gif",
		HP:               180,
		Attack:           140,
		Defense:          90,
		Agility:          120,
		ExperienceReward: 600,
		GoldReward:       350,
	})

	// 3. Get Monster Book
	book, progress, err := svc.GetMonsterBook(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetMonsterBook failed: %v", err)
	}
	if len(book) != 2 || progress.DiscoveredCount != 2 {
		t.Errorf("book count = %d, progress = %+v", len(book), progress)
	}

	// 4. Record Items
	_ = svc.RecordItemDiscovered(ctx, char.ID, "wea_excalibur", "Holy Excalibur", "WEAPON")
	_ = svc.RecordItemDiscovered(ctx, char.ID, "arm_aegis", "Aegis Shield", "SHIELD")

	// 5. Get Item Collection
	// Querying "item" category should have 0 items even though weapon and armor were recorded
	itemsOnly, itemProgressOnly, err := svc.GetItemCollection(ctx, char.ID, "item")
	if err != nil {
		t.Fatalf("GetItemCollection (item) failed: %v", err)
	}
	if len(itemsOnly) != 0 || itemProgressOnly.DiscoveredCount != 0 {
		t.Errorf("expected 0 items, got len=%d discovered=%d", len(itemsOnly), itemProgressOnly.DiscoveredCount)
	}

	// Record an item
	_ = svc.RecordItemDiscovered(ctx, char.ID, "itm_potion", "Potion", "ITEM")

	// Now "item" category should have 1 item
	itemsOnly, itemProgressOnly, err = svc.GetItemCollection(ctx, char.ID, "item")
	if err != nil {
		t.Fatalf("GetItemCollection (item after add) failed: %v", err)
	}
	if len(itemsOnly) != 1 || itemProgressOnly.DiscoveredCount != 1 {
		t.Errorf("expected 1 item, got len=%d discovered=%d", len(itemsOnly), itemProgressOnly.DiscoveredCount)
	}

	// Default category ("") should strictly isolate to items, excluding weapons and armors
	items, itemProgress, err := svc.GetItemCollection(ctx, char.ID, "")
	if err != nil {
		t.Fatalf("GetItemCollection (default) failed: %v", err)
	}
	if len(items) != 1 || itemProgress.DiscoveredCount != 1 {
		t.Errorf("items count = %d (want 1), progress = %+v (want discovered 1)", len(items), itemProgress)
	}
}

func TestCollectionServiceDatabaseIntegration_VerifiedIconDeduplication(t *testing.T) {
	db := database.OpenTestDB(t)

	collectionRepo, err := database.NewCollectionRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := collection.NewService(collectionRepo, 2, 10)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	char, err := database.CreateTestCharacter(ctx, db, "IconDedupCollector")
	if err != nil {
		t.Fatal(err)
	}

	// Two encounters sharing verified icon mon/110.gif (monster-110) count as one discovery
	// and preserve the first capture's immutable snapshot.
	if err := svc.RecordMonsterDefeat(ctx, char.ID, collection.DefeatedMonsterRecord{
		MonsterID:        "ordinary-08-monster-143",
		SpeciesID:        "monster-110",
		MonsterName:      "イタズラ妖精",
		Habitat:          "森",
		HP:               140,
		MP:               20,
		Attack:           100,
		Defense:          80,
		Agility:          90,
		ExperienceReward: 50,
		GoldReward:       20,
	}); err != nil {
		t.Fatalf("first capture failed: %v", err)
	}
	if err := svc.RecordMonsterDefeat(ctx, char.ID, collection.DefeatedMonsterRecord{
		MonsterID:        "ex-26-boss-658",
		SpeciesID:        "monster-110",
		MonsterName:      "イタズラ妖精EX",
		Habitat:          "EX森",
		HP:               150,
		MP:               30,
		Attack:           120,
		Defense:          90,
		Agility:          110,
		ExperienceReward: 99,
		GoldReward:       44,
	}); err != nil {
		t.Fatalf("second capture failed: %v", err)
	}

	book, progress, err := svc.GetMonsterBook(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetMonsterBook failed: %v", err)
	}
	if len(book) != 1 || progress.DiscoveredCount != 1 || progress.IsCompleted {
		t.Fatalf("same-icon captures: len=%d progress=%+v, want 1 discovery and incomplete", len(book), progress)
	}
	if book[0].MonsterID != "monster-110" || book[0].DefeatedCount != 2 ||
		book[0].MonsterName != "イタズラ妖精" || book[0].Habitat != "森" || book[0].HP != 140 || book[0].ExperienceReward != 50 {
		t.Fatalf("unexpected persisted entry: %+v", book[0])
	}

	// Distinct supported icon counts separately and completes the 2-entry test book.
	if err := svc.RecordMonsterDefeat(ctx, char.ID, collection.DefeatedMonsterRecord{
		MonsterID:   "ordinary-08-monster-144",
		SpeciesID:   "monster-111",
		MonsterName: "別種妖精",
		Habitat:     "森",
		HP:          160,
	}); err != nil {
		t.Fatalf("distinct capture failed: %v", err)
	}

	book, progress, err = svc.GetMonsterBook(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetMonsterBook after distinct capture failed: %v", err)
	}
	if len(book) != 2 || progress.DiscoveredCount != 2 || !progress.IsCompleted {
		t.Fatalf("distinct-icon capture: len=%d progress=%+v, want 2 discoveries and completed", len(book), progress)
	}
}
