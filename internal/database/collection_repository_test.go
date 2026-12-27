package database_test

import (
	"context"
	"testing"

	"github.com/witchcraze/party2re/internal/collection"
	"github.com/witchcraze/party2re/internal/database"
)

func TestCollectionRepository_Integration(t *testing.T) {
	db := database.OpenTestDB(t)

	repo, err := database.NewCollectionRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Create character
	char, err := database.CreateTestCharacter(ctx, db, "CollectorTester")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, char)

	// 2. Record monster defeats
	initialRec := collection.DefeatedMonsterRecord{
		MonsterID:        "mon_goblin",
		MonsterName:      "Goblin",
		Habitat:          "Forest",
		Icon:             "mon_005",
		Strong:           120,
		HP:               50,
		MP:               10,
		Attack:           30,
		Defense:          20,
		Agility:          15,
		ExperienceReward: 25,
		GoldReward:       15,
	}
	if added, err := repo.RecordMonsterDefeat(ctx, char.ID, initialRec); err != nil || !added {
		t.Fatalf("RecordMonsterDefeat 1 = %t, %v; want a new entry", added, err)
	}

	// Second encounter with different stats/icon - must NOT overwrite initial encounter stats
	secondRec := collection.DefeatedMonsterRecord{
		MonsterID:        "mon_goblin",
		MonsterName:      "Goblin+",
		Habitat:          "Deep Forest",
		Icon:             "mon_999",
		Strong:           999,
		HP:               500,
		MP:               100,
		Attack:           300,
		Defense:          200,
		Agility:          150,
		ExperienceReward: 250,
		GoldReward:       150,
	}
	if added, err := repo.RecordMonsterDefeat(ctx, char.ID, secondRec); err != nil || added {
		t.Fatalf("RecordMonsterDefeat 2 = %t, %v; want a known entry", added, err)
	}

	// 3. Get monster book
	monsters, err := repo.GetMonsterBook(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetMonsterBook failed: %v", err)
	}
	if len(monsters) != 1 || monsters[0].DefeatedCount != 2 || monsters[0].MonsterName != "Goblin" {
		t.Errorf("monsters: %+v", monsters)
	}
	m0 := monsters[0]
	if m0.Icon != "mon_005" || m0.Habitat != "Forest" || m0.Strong != 120 || m0.HP != 50 || m0.MP != 10 ||
		m0.Attack != 30 || m0.Defense != 20 || m0.Agility != 15 || m0.ExperienceReward != 25 || m0.GoldReward != 15 {
		t.Errorf("expected initial encounter stats preserved, got %+v", m0)
	}

	bookCount, err := repo.GetMonsterBookCount(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetMonsterBookCount failed: %v", err)
	}
	if bookCount != 1 {
		t.Errorf("expected bookCount 1, got %d", bookCount)
	}

	// 4. Record item discovery
	if added, err := repo.RecordItemDiscovered(ctx, char.ID, "wea_dagger", "Bronze Dagger", "WEAPON"); err != nil || !added {
		t.Fatalf("RecordItemDiscovered = %t, %v; want a new entry", added, err)
	}
	if added, err := repo.RecordItemDiscovered(ctx, char.ID, "wea_dagger", "Bronze Dagger", "WEAPON"); err != nil || added {
		t.Fatalf("RecordItemDiscovered duplicate = %t, %v; want a known entry", added, err)
	}

	// 5. Get item collection
	items, err := repo.GetItemCollection(ctx, char.ID, "WEAPON")
	if err != nil {
		t.Fatalf("GetItemCollection failed: %v", err)
	}
	if len(items) != 1 || items[0].ItemID != "wea_dagger" {
		t.Errorf("items: %+v", items)
	}

	// Record armor and item entries across categories.
	if _, err := repo.RecordItemDiscovered(ctx, char.ID, "arm_shield", "Iron Shield", "ARMOR"); err != nil {
		t.Fatalf("RecordItemDiscovered armor failed: %v", err)
	}
	if _, err := repo.RecordItemDiscovered(ctx, char.ID, "itm_herb", "Medicinal Herb", "ITEM"); err != nil {
		t.Fatalf("RecordItemDiscovered item failed: %v", err)
	}

	// Items above No. 141 stay viewable in GetItemCollection.
	if _, err := repo.RecordItemDiscovered(ctx, char.ID, "item-141", "Basic 141", "ITEM"); err != nil {
		t.Fatalf("RecordItemDiscovered item-141 failed: %v", err)
	}
	if _, err := repo.RecordItemDiscovered(ctx, char.ID, "item-142", "Extra 142", "ITEM"); err != nil {
		t.Fatalf("RecordItemDiscovered item-142 failed: %v", err)
	}
	allItemEntries, err := repo.GetItemCollection(ctx, char.ID, "ITEM")
	if err != nil {
		t.Fatalf("GetItemCollection failed: %v", err)
	}
	// Public entries list must preserve all items including item-142
	if len(allItemEntries) != 3 {
		t.Errorf("total item entries in list = %d, want 3", len(allItemEntries))
	}

	// 6. Test MarkCompleted and IsCompleted
	isComp, err := repo.IsCompleted(ctx, char.ID, "monster_book")
	if err != nil {
		t.Fatalf("IsCompleted check failed: %v", err)
	}
	if isComp {
		t.Errorf("expected IsCompleted=false initially")
	}

	newly, err := repo.MarkCompleted(ctx, char.ID, "monster_book")
	if err != nil {
		t.Fatalf("MarkCompleted failed: %v", err)
	}
	if !newly {
		t.Errorf("expected newly=true on initial completion")
	}

	isComp, err = repo.IsCompleted(ctx, char.ID, "monster_book")
	if err != nil {
		t.Fatalf("IsCompleted check after mark failed: %v", err)
	}
	if !isComp {
		t.Errorf("expected IsCompleted=true after mark")
	}

	// Idempotent second MarkCompleted
	newlySecond, err := repo.MarkCompleted(ctx, char.ID, "monster_book")
	if err != nil {
		t.Fatalf("second MarkCompleted failed: %v", err)
	}
	if newlySecond {
		t.Errorf("expected newly=false on duplicate completion")
	}
}
