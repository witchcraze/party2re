package database_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/collection"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
)

func TestCorrectItemKindCollectionCategoriesMigration(t *testing.T) {
	db := database.CreateTestDatabase(
		t,
		"players",
		"characters",
		"character_depots",
		"character_item_collection",
		"character_collection_completions",
		"schema_migrations",
	)
	ctx := context.Background()

	catalog, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatalf("DefaultCatalog failed: %v", err)
	}
	var kind3Gear []coreitem.Definition
	for _, def := range catalog.Definitions() {
		if def.LegacyHandKind() == 3 && def.Category() != "item" {
			kind3Gear = append(kind3Gear, def)
		}
	}
	if len(kind3Gear) != 41 {
		t.Fatalf("expected 41 catalog kind-3 shields/accessories, got %d", len(kind3Gear))
	}

	charRepair, err := database.CreateTestCharacter(ctx, db, "RepairC")
	if err != nil {
		t.Fatal(err)
	}
	charClean, err := database.CreateTestCharacter(ctx, db, "CleanC")
	if err != nil {
		t.Fatal(err)
	}
	charCompletion, err := database.CreateTestCharacter(ctx, db, "CompC")
	if err != nil {
		t.Fatal(err)
	}

	legacyTS := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	seedRow := func(charID, itemID, itemName, category string, ts time.Time) {
		t.Helper()
		if _, err := db.ExecContext(ctx, `
			INSERT INTO character_item_collection (character_id, item_id, item_name, category, discovered_at)
			VALUES (?, ?, ?, ?, ?)
		`, charID, itemID, itemName, category, ts); err != nil {
			t.Fatalf("seed (%s, %s, %s): %v", charID, itemID, category, err)
		}
	}

	// Seed every catalog kind-3 shield/accessory misclassified as armor (including uppercase ARMOR).
	for i, def := range kind3Gear {
		cat := "armor"
		if i%2 == 1 {
			cat = "ARMOR"
		}
		seedRow(charRepair.ID, def.ID, def.Name, cat, legacyTS)
	}
	// Seed legitimate weapon, body armor, consumable, and unknown identifiers on charRepair.
	seedRow(charRepair.ID, "weapon-01", "ひのきの棒", "weapon", legacyTS)
	seedRow(charRepair.ID, "armor-01", "布の服", "armor", legacyTS)
	seedRow(charRepair.ID, "item-001", "薬草", "item", legacyTS)
	seedRow(charRepair.ID, "unknown-shield", "Unknown Shield", "armor", legacyTS)
	seedRow(charRepair.ID, "arm_shield", "Iron Shield", "ARMOR", legacyTS)
	seedRow(charRepair.ID, "item-999", "Unknown Catalog ID", "armor", legacyTS)

	// Clean contrast character already stored with correct categories.
	seedRow(charClean.ID, "weapon-01", "ひのきの棒", "weapon", legacyTS)
	seedRow(charClean.ID, "armor-01", "布の服", "armor", legacyTS)
	seedRow(charClean.ID, "item-012", "祈りの指輪", "item", legacyTS)

	// Completion character: 140 basic items + misclassified item-012 + existing completions.
	for i := 1; i <= 141; i++ {
		itemID := fmt.Sprintf("item-%03d", i)
		cat := "item"
		name := "Item " + itemID
		if itemID == "item-012" {
			cat = "armor"
			name = "祈りの指輪"
		}
		seedRow(charCompletion.ID, itemID, name, cat, legacyTS)
	}
	for _, kind := range []string{"item", "armor"} {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO character_collection_completions (character_id, kind, completed_at)
			VALUES (?, ?, ?)
		`, charCompletion.ID, kind, legacyTS); err != nil {
			t.Fatalf("seed completion %s: %v", kind, err)
		}
	}

	data, err := os.ReadFile(filepath.Join("..", "..", "migrations", "154_correct_item_kind_collection_categories.sql"))
	if err != nil {
		t.Fatal(err)
	}
	apply := func() int64 {
		t.Helper()
		var updated int64
		for _, stmt := range strings.Split(string(data), ";") {
			trimmed := strings.TrimSpace(stmt)
			if trimmed == "" {
				continue
			}
			res, err := db.ExecContext(ctx, trimmed)
			if err != nil {
				t.Fatalf("exec %q: %v", trimmed, err)
			}
			if strings.Contains(strings.ToUpper(trimmed), "UPDATE ") {
				n, err := res.RowsAffected()
				if err != nil {
					t.Fatalf("rows affected: %v", err)
				}
				updated += n
			}
		}
		return updated
	}

	if got := apply(); got != int64(len(kind3Gear)+1) {
		t.Fatalf("first migration pass updated %d rows, want %d", got, len(kind3Gear)+1)
	}
	// Reapplying must change nothing.
	if got := apply(); got != 0 {
		t.Fatalf("second migration pass updated %d rows, want 0", got)
	}

	repo, err := database.NewCollectionRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	var legendCalls, memoryCalls int
	svc, err := collection.NewService(
		repo,
		collection.DefaultTotalMonsters,
		collection.DefaultTotalItems, socialtest.Collection(),
		collection.WithMemoryRecorder(func(context.Context, string, corecharacter.MemoryKind, string) error {
			memoryCalls++
			return nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetLegendInductor(collectionLegendInductorFunc(func(context.Context, string, string) error {
		legendCalls++
		return nil
	}))

	// Verify charRepair item, armor, and weapon collections and timestamps.
	repairItems, _, err := svc.GetItemCollection(ctx, charRepair.ID, "item")
	if err != nil {
		t.Fatal(err)
	}
	if len(repairItems) != len(kind3Gear)+1 {
		t.Fatalf("charRepair item entries = %d, want %d", len(repairItems), len(kind3Gear)+1)
	}
	itemByID := make(map[string]collection.ItemCollectionEntry, len(repairItems))
	for _, entry := range repairItems {
		itemByID[entry.ItemID] = entry
		if entry.Category != "item" {
			t.Errorf("repaired %s category = %q, want item", entry.ItemID, entry.Category)
		}
		if !entry.DiscoveredAt.UTC().Equal(legacyTS) {
			t.Errorf("repaired %s discovered_at = %v, want %v", entry.ItemID, entry.DiscoveredAt.UTC(), legacyTS)
		}
	}
	for _, def := range kind3Gear {
		entry, ok := itemByID[def.ID]
		if !ok {
			t.Errorf("missing repaired catalog item %s in item collection", def.ID)
			continue
		}
		if entry.ItemName != def.Name {
			t.Errorf("repaired %s name = %q, want %q", def.ID, entry.ItemName, def.Name)
		}
	}

	repairArmors, err := repo.GetItemCollection(ctx, charRepair.ID, "armor")
	if err != nil {
		t.Fatal(err)
	}
	if len(repairArmors) != 4 {
		t.Fatalf("charRepair armor entries = %d, want 4 (armor-01 + 3 unknown IDs): %+v", len(repairArmors), repairArmors)
	}
	armorIDs := make(map[string]string, len(repairArmors))
	for _, entry := range repairArmors {
		armorIDs[entry.ItemID] = entry.Category
	}
	for id, wantCat := range map[string]string{
		"armor-01":       "armor",
		"unknown-shield": "armor",
		"arm_shield":     "ARMOR",
		"item-999":       "armor",
	} {
		if gotCat, ok := armorIDs[id]; !ok || gotCat != wantCat {
			t.Errorf("armor entry %s = (%v, %q), want (true, %q)", id, ok, gotCat, wantCat)
		}
	}

	repairWeapons, _, err := svc.GetWeaponCollection(ctx, charRepair.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(repairWeapons) != 1 || repairWeapons[0].ItemID != "weapon-01" || repairWeapons[0].Category != "weapon" {
		t.Fatalf("charRepair weapon entries = %+v, want weapon-01", repairWeapons)
	}

	// Verify clean contrast character stayed unchanged.
	cleanWeapons, _, err := svc.GetWeaponCollection(ctx, charClean.ID)
	if err != nil || len(cleanWeapons) != 1 || cleanWeapons[0].ItemID != "weapon-01" {
		t.Fatalf("charClean weapon entries = %+v, err=%v", cleanWeapons, err)
	}
	cleanArmors, _, err := svc.GetArmorCollection(ctx, charClean.ID)
	if err != nil || len(cleanArmors) != 1 || cleanArmors[0].ItemID != "armor-01" {
		t.Fatalf("charClean armor entries = %+v, err=%v", cleanArmors, err)
	}
	cleanItems, _, err := svc.GetItemCollection(ctx, charClean.ID, "item")
	if err != nil || len(cleanItems) != 1 || cleanItems[0].ItemID != "item-012" || !cleanItems[0].DiscoveredAt.UTC().Equal(legacyTS) {
		t.Fatalf("charClean item entries = %+v, err=%v", cleanItems, err)
	}

	// Verify charCompletion progress and that completion records are preserved without replay/duplication.
	compArmors, compArmorProg, err := svc.GetArmorCollection(ctx, charCompletion.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(compArmors) != 0 || compArmorProg.DiscoveredCount != 0 {
		t.Fatalf("charCompletion armors = (%d, %+v), want 0", len(compArmors), compArmorProg)
	}
	compItems, compItemProg, err := svc.GetItemCollection(ctx, charCompletion.ID, "item")
	if err != nil {
		t.Fatal(err)
	}
	if len(compItems) != 141 || compItemProg.DiscoveredCount != 141 || !compItemProg.IsCompleted || compItemProg.CompletionPercentage != 100.0 {
		t.Fatalf("charCompletion items = (%d, %+v), want 141 completed", len(compItems), compItemProg)
	}

	if _, err := svc.RecordHeldItems(ctx, charCompletion.ID, coreinventory.Inventory{
		Items: []coreitem.Instance{{DefinitionID: "item-012", Quantity: 1}},
	}); err != nil {
		t.Fatalf("rediscover item-012 failed: %v", err)
	}
	if _, err := svc.RecordHeldItems(ctx, charCompletion.ID, coreinventory.Inventory{
		Items: []coreitem.Instance{{DefinitionID: "item-142", Quantity: 1}},
	}); err != nil {
		t.Fatalf("discover item-142 failed: %v", err)
	}
	if legendCalls != 0 || memoryCalls != 0 {
		t.Fatalf("expected 0 duplicate completion events, got legend=%d memory=%d", legendCalls, memoryCalls)
	}

	var compRows int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM character_collection_completions WHERE character_id = ?
	`, charCompletion.ID).Scan(&compRows); err != nil || compRows != 2 {
		t.Fatalf("completion rows = %d, err=%v, want 2", compRows, err)
	}
	var migCount int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM schema_migrations WHERE version = '154_correct_item_kind_collection_categories'
	`).Scan(&migCount); err != nil || migCount != 1 {
		t.Fatalf("schema_migrations count = %d, err=%v, want 1", migCount, err)
	}
}

type collectionLegendInductorFunc func(ctx context.Context, category, characterID string) error

func (f collectionLegendInductorFunc) RecordLegend(ctx context.Context, category, characterID string) error {
	return f(ctx, category, characterID)
}
