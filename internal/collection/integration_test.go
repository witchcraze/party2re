package collection_test

import (
	"context"
	"testing"

	"github.com/witchcraze/party2re/internal/collection"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
)

func TestCollectionServiceDatabaseIntegration(t *testing.T) {
	db := database.OpenTestDB(t)

	collectionRepo, err := database.NewCollectionRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	svc, err := collection.NewService(collectionRepo, 286, 150, socialtest.Collection())
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Create character
	char, err := database.CreateTestCharacter(ctx, db, "FullCollector")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, char)

	// 2. Record monster defeats
	_, _, _ = svc.RecordMonsterDefeat(ctx, char.ID, collection.DefeatedMonsterRecord{
		MonsterID:        "mon_dragon",
		MonsterName:      "Red Dragon",
		Habitat:          "Volcano",
		Icon:             "mon_100",
		HP:               200,
		Attack:           150,
		Defense:          100,
		Agility:          80,
		ExperienceReward: 500,
		GoldReward:       300,
	})
	_, _, _ = svc.RecordMonsterDefeat(ctx, char.ID, collection.DefeatedMonsterRecord{
		MonsterID:        "mon_phoenix",
		MonsterName:      "Phoenix",
		Habitat:          "Peak",
		Icon:             "mon_101",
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

	for _, id := range []string{"weapon-01", "armor-01"} {
		if err := recordDiscoveredItem(ctx, svc, char.ID, id); err != nil {
			t.Fatal(err)
		}
	}

	itemsOnly, itemProgressOnly, err := svc.GetItemCollection(ctx, char.ID, "item")
	if err != nil {
		t.Fatalf("GetItemCollection (item) failed: %v", err)
	}
	if len(itemsOnly) != 0 || itemProgressOnly.DiscoveredCount != 0 {
		t.Errorf("expected 0 items, got len=%d discovered=%d", len(itemsOnly), itemProgressOnly.DiscoveredCount)
	}

	if err := recordDiscoveredItem(ctx, svc, char.ID, "item-001"); err != nil {
		t.Fatal(err)
	}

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
	svc, err := collection.NewService(collectionRepo, 2, 10, socialtest.Collection())
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	char, err := database.CreateTestCharacter(ctx, db, "IconDedupCollector")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, char)

	// Two encounters of species monster-110 count as one discovery
	// and preserve the first capture's immutable snapshot.
	if _, _, err := svc.RecordMonsterDefeat(ctx, char.ID, collection.DefeatedMonsterRecord{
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
	if _, _, err := svc.RecordMonsterDefeat(ctx, char.ID, collection.DefeatedMonsterRecord{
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
	if _, _, err := svc.RecordMonsterDefeat(ctx, char.ID, collection.DefeatedMonsterRecord{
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

type countingLegendInductor struct {
	calls int
}

func (c *countingLegendInductor) RecordLegend(_ context.Context, _, _ string) error {
	c.calls++
	return nil
}

func TestCollectionServiceDatabaseIntegration_IconChangeAndPreGACoexistence(t *testing.T) {
	db := database.OpenTestDB(t)

	collectionRepo, err := database.NewCollectionRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	legend := &countingLegendInductor{}
	memories := 0
	news := 0
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := collection.NewService(
		collectionRepo,
		2,
		10, socialtest.Collection(),
		collection.WithCharacterRepository(charRepo),
		collection.WithMemoryRecorder(func(context.Context, string, corecharacter.MemoryKind, string) error {
			memories++
			return nil
		}),
		collection.WithNewsPublisher(func(context.Context, string, string) error {
			news++
			return nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetLegendInductor(legend)

	ctx := context.Background()

	// 1. Pre-hatch (mon_710) and post-hatch (mon_712) Dark Dragon count as 2 separate discoveries.
	hatchChar, err := database.CreateTestCharacter(ctx, db, "DragonHunter")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, hatchChar)
	if _, _, err := svc.RecordMonsterDefeat(ctx, hatchChar.ID, collection.DefeatedMonsterRecord{
		MonsterID:   "king2-boss-0",
		SpeciesID:   "monster-710",
		MonsterName: "暗黒竜",
		Icon:        "mon_710",
		HP:          5000,
	}); err != nil {
		t.Fatalf("pre-hatch capture failed: %v", err)
	}
	if _, _, err := svc.RecordMonsterDefeat(ctx, hatchChar.ID, collection.DefeatedMonsterRecord{
		MonsterID:   "king2-boss-0",
		SpeciesID:   "monster-712",
		MonsterName: "暗黒竜",
		Icon:        "mon_712",
		HP:          5000,
		Attack:      600,
	}); err != nil {
		t.Fatalf("post-hatch capture failed: %v", err)
	}
	book, progress, err := svc.GetMonsterBook(ctx, hatchChar.ID)
	if err != nil {
		t.Fatalf("GetMonsterBook failed: %v", err)
	}
	if len(book) != 2 || progress.DiscoveredCount != 2 || !progress.IsCompleted {
		t.Fatalf("hatch book: len=%d progress=%+v, want 2 discoveries and completed", len(book), progress)
	}
	gotHatch := map[string]bool{book[0].MonsterID: true, book[1].MonsterID: true}
	if !gotHatch["monster-710"] || !gotHatch["monster-712"] {
		t.Fatalf("hatch monster IDs = [%q, %q], want monster-710 and monster-712", book[0].MonsterID, book[1].MonsterID)
	}

	// 2. Pre-GA coexistence: existing encounter-keyed row and previously issued completion award remain intact,
	// and new species-keyed captures do not duplicate completion awards.
	legacyChar, err := database.CreateTestCharacter(ctx, db, "PreGACollector")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, legacyChar)
	if _, err := collectionRepo.RecordMonsterDefeat(ctx, legacyChar.ID, collection.DefeatedMonsterRecord{
		MonsterID:   "ordinary-08-monster-143",
		MonsterName: "イタズラ妖精",
		Habitat:     "森",
		HP:          140,
	}); err != nil {
		t.Fatalf("seed pre-GA row failed: %v", err)
	}
	if _, err := collectionRepo.MarkCompleted(ctx, legacyChar.ID, "monster_book"); err != nil {
		t.Fatalf("seed completion failed: %v", err)
	}
	legendCallsBefore, memoriesBefore, newsBefore := legend.calls, memories, news

	if _, _, err := svc.RecordMonsterDefeat(ctx, legacyChar.ID, collection.DefeatedMonsterRecord{
		MonsterID:   "ex-26-boss-658",
		SpeciesID:   "monster-110",
		MonsterName: "イタズラ妖精",
		Habitat:     "EX森",
		HP:          150,
	}); err != nil {
		t.Fatalf("new species capture failed: %v", err)
	}

	legacyBook, _, err := svc.GetMonsterBook(ctx, legacyChar.ID)
	if err != nil {
		t.Fatalf("GetMonsterBook failed: %v", err)
	}
	if len(legacyBook) != 2 {
		t.Fatalf("pre-GA coexistence book len = %d, want 2 (pre-GA row preserved alongside new species row)", len(legacyBook))
	}
	gotLegacy := map[string]bool{legacyBook[0].MonsterID: true, legacyBook[1].MonsterID: true}
	if !gotLegacy["ordinary-08-monster-143"] || !gotLegacy["monster-110"] {
		t.Fatalf("pre-GA coexistence IDs = [%q, %q], want ordinary-08-monster-143 and monster-110", legacyBook[0].MonsterID, legacyBook[1].MonsterID)
	}
	if legend.calls != legendCallsBefore || memories != memoriesBefore || news != newsBefore {
		t.Fatalf("completion awards re-issued: legend=%d->%d memories=%d->%d news=%d->%d",
			legendCallsBefore, legend.calls, memoriesBefore, memories, newsBefore, news)
	}
}
