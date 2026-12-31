package database

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/store"
)

func TestStoreRepositoryNilDB(t *testing.T) {
	if _, err := NewStoreRepository(nil); err == nil {
		t.Fatal("NewStoreRepository(nil) expected error, got nil")
	}
}

func TestStoreRepositorySaveAndFind(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	storeRepo, err := NewStoreRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	char, err := CreateTestCharacter(ctx, db, "Store DB Test")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, char)

	now := time.Now().UTC().Truncate(time.Microsecond)
	expiresAt := now.Add(90 * 24 * time.Hour)

	st := store.Store{
		ID:          "st_" + char.ID,
		CharacterID: char.ID,
		TownID:      "town1",
		StoreName:   "テスト店舗",
		HouseStyle:  "001",
		Wallpaper:   "bg_none",
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := storeRepo.SaveStore(ctx, st); err != nil {
		t.Fatalf("SaveStore() error = %v", err)
	}
	t.Cleanup(func() {
		if err := storeRepo.DeleteStore(context.Background(), st.ID); err != nil {
			t.Errorf("cleanup DeleteStore %s: %v", st.ID, err)
		}
	})

	// Find by character ID
	found, err := storeRepo.GetStoreByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetStoreByCharacterID() error = %v", err)
	}
	if found.StoreName != "テスト店舗" || found.TownID != "town1" {
		t.Fatalf("GetStoreByCharacterID() mismatch: %+v", found)
	}

	// Count active town stores
	count, err := storeRepo.CountActiveTownStores(ctx, "town1", now)
	if err != nil {
		t.Fatalf("CountActiveTownStores() error = %v", err)
	}
	if count < 1 {
		t.Fatalf("expected count >= 1, got %d", count)
	}

	// List active stores
	list, err := storeRepo.ListActiveStoresInTown(ctx, "town1", now)
	if err != nil {
		t.Fatalf("ListActiveStoresInTown() error = %v", err)
	}
	foundInList := false
	for _, row := range list {
		if row.ID == st.ID {
			if row.OwnerName != char.Name {
				t.Fatalf("ListActiveStoresInTown() owner_name = %q, want %q", row.OwnerName, char.Name)
			}
			foundInList = true
			break
		}
	}
	if !foundInList {
		t.Fatalf("expected active store %s in town list", st.ID)
	}

	// Test Sale CRUD
	sale := store.Sale{
		ID:               "sale_" + char.ID,
		StoreID:          st.ID,
		CharacterID:      char.ID,
		SlotNumber:       1,
		ItemDefinitionID: "wpn_001",
		Quantity:         1,
		EnhancementLevel: 0,
		SaleType:         store.SaleTypeGold,
		Price:            1000,
		CreatedAt:        now,
	}
	if err := storeRepo.SaveSale(ctx, sale); err != nil {
		t.Fatalf("SaveSale() error = %v", err)
	}
	t.Cleanup(func() {
		if err := storeRepo.DeleteSale(context.Background(), sale.ID); err != nil {
			t.Errorf("cleanup DeleteSale %s: %v", sale.ID, err)
		}
	})

	sales, err := storeRepo.GetSalesByStoreID(ctx, st.ID)
	if err != nil {
		t.Fatalf("GetSalesByStoreID() error = %v", err)
	}
	if len(sales) != 1 || sales[0].Price != 1000 {
		t.Fatalf("GetSalesByStoreID() mismatch: %+v", sales)
	}

	sale.SaleType, sale.Price = store.SaleTypeBarter, 0
	sale.WishItemDefinitionID = "item-001"
	if err := storeRepo.SaveSale(ctx, sale); err != nil {
		t.Fatal(err)
	}
	sales, err = storeRepo.GetSalesByStoreID(ctx, st.ID)
	if err != nil || len(sales) != 1 || sales[0].WishItemDefinitionID != sale.WishItemDefinitionID {
		t.Fatalf("barter wish after SaveSale: %+v, %v", sales, err)
	}

	// Test Interior CRUD
	interior := store.Interior{
		ID:          "int_" + char.ID,
		StoreID:     st.ID,
		CharacterID: char.ID,
		FurnitureID: "001",
		Name:        "机",
		SlotIndex:   0,
		CreatedAt:   now,
	}
	if err := storeRepo.SaveInterior(ctx, interior); err != nil {
		t.Fatalf("SaveInterior() error = %v", err)
	}
	t.Cleanup(func() {
		if err := storeRepo.DeleteInteriorsByStoreID(context.Background(), st.ID); err != nil {
			t.Errorf("cleanup DeleteInteriorsByStoreID %s: %v", st.ID, err)
		}
	})

	interiors, err := storeRepo.GetInteriorsByStoreID(ctx, st.ID)
	if err != nil {
		t.Fatalf("GetInteriorsByStoreID() error = %v", err)
	}
	if len(interiors) != 1 || interiors[0].Name != "机" {
		t.Fatalf("GetInteriorsByStoreID() mismatch: %+v", interiors)
	}

	if err := storeRepo.UpdateInteriorName(ctx, char.ID, interior.ID, "かっこいい机"); err != nil {
		t.Fatalf("UpdateInteriorName() error = %v", err)
	}

	// Test UpdateHomeWallpaper
	if err := storeRepo.UpdateHomeWallpaper(ctx, char.ID, "bg_goods"); err != nil {
		t.Fatalf("UpdateHomeWallpaper() error = %v", err)
	}
}

func TestStoreRepositoryListActiveStoresInTownReturnsOwnerNames(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	storeRepo, err := NewStoreRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	firstOwner, err := CreateTestCharacter(ctx, db, "OwnerA")
	if err != nil {
		t.Fatal(err)
	}
	secondOwner, err := CreateTestCharacter(ctx, db, "OwnerB")
	if err != nil {
		t.Fatal(err)
	}
	expiredOwner, err := CreateTestCharacter(ctx, db, "OwnerExp")
	if err != nil {
		t.Fatal(err)
	}
	otherTownOwner, err := CreateTestCharacter(ctx, db, "OwnerOth")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	townID := fmt.Sprintf("town_r_%d", time.Now().UnixNano()%100000000)
	otherTownID := townID + "_o"
	missingCharID := "missing_" + id.New()[:16]

	fixtures := []store.Store{
		{ID: "st_" + firstOwner.ID, CharacterID: firstOwner.ID, TownID: townID, StoreName: "第一店舗", HouseStyle: "001", Wallpaper: "bg_none", ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now},
		{ID: "st_" + secondOwner.ID, CharacterID: secondOwner.ID, TownID: townID, StoreName: "第二店舗", HouseStyle: "002", Wallpaper: "bg_none", ExpiresAt: now.Add(2 * time.Hour), CreatedAt: now.Add(time.Second), UpdatedAt: now},
		{ID: "st_" + expiredOwner.ID, CharacterID: expiredOwner.ID, TownID: townID, StoreName: "期限切れ店", HouseStyle: "001", Wallpaper: "bg_none", ExpiresAt: now.Add(-time.Second), CreatedAt: now, UpdatedAt: now},
		{ID: "st_" + otherTownOwner.ID, CharacterID: otherTownOwner.ID, TownID: otherTownID, StoreName: "他町の店", HouseStyle: "001", Wallpaper: "bg_none", ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now},
		{ID: "st_" + missingCharID, CharacterID: missingCharID, TownID: townID, StoreName: "孤児店舗", HouseStyle: "001", Wallpaper: "bg_none", ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now},
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, st := range fixtures {
			if err := storeRepo.DeleteStore(cleanupCtx, st.ID); err != nil {
				t.Errorf("cleanup DeleteStore %s: %v", st.ID, err)
			}
		}
		for _, c := range []struct{ id, playerID string }{
			{firstOwner.ID, firstOwner.PlayerID},
			{secondOwner.ID, secondOwner.PlayerID},
			{expiredOwner.ID, expiredOwner.PlayerID},
			{otherTownOwner.ID, otherTownOwner.PlayerID},
		} {
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM character_depots WHERE character_id = ?", c.id); err != nil {
				t.Errorf("cleanup character_depots %s: %v", c.id, err)
			}
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM characters WHERE id = ?", c.id); err != nil {
				t.Errorf("cleanup character %s: %v", c.id, err)
			}
			if c.playerID != "" {
				if _, err := db.ExecContext(cleanupCtx, "DELETE FROM players WHERE id = ?", c.playerID); err != nil {
					t.Errorf("cleanup player %s: %v", c.playerID, err)
				}
			}
		}
	})

	for _, st := range fixtures {
		if err := storeRepo.SaveStore(ctx, st); err != nil {
			t.Fatalf("SaveStore(%s) error = %v", st.ID, err)
		}
	}

	got, err := storeRepo.ListActiveStoresInTown(ctx, townID, now)
	if err != nil {
		t.Fatalf("ListActiveStoresInTown() error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2: %+v", len(got), got)
	}
	if got[0].ID != fixtures[0].ID || got[0].OwnerName != firstOwner.Name || got[0].StoreName != "第一店舗" {
		t.Errorf("got[0] = %+v, want id=%s owner=%q", got[0], fixtures[0].ID, firstOwner.Name)
	}
	if got[1].ID != fixtures[1].ID || got[1].OwnerName != secondOwner.Name || got[1].StoreName != "第二店舗" {
		t.Errorf("got[1] = %+v, want id=%s owner=%q", got[1], fixtures[1].ID, secondOwner.Name)
	}
}

func TestStoreCharacterIDCollationMigration(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "migrations", "186_align_store_character_id_collation.sql"))
	if err != nil {
		t.Fatal(err)
	}
	// DELIMITER is a CLI directive; execute the same statements through the driver.
	script := strings.NewReplacer("DELIMITER //", "", "DELIMITER ;", "").Replace(string(source))

	db := CreateTestDatabase(t)
	ctx := t.Context()
	for _, query := range []string{
		"CREATE TABLE schema_migrations (version VARCHAR(255) PRIMARY KEY)",
		"CREATE TABLE characters (id CHAR(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci NOT NULL PRIMARY KEY, name VARCHAR(32) NOT NULL)",
		"CREATE TABLE character_stores (id VARCHAR(64) NOT NULL PRIMARY KEY, character_id VARCHAR(64) NOT NULL UNIQUE) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"CREATE TABLE store_sales (id VARCHAR(64) NOT NULL PRIMARY KEY, character_id VARCHAR(64) NOT NULL, INDEX idx_store_sales_character (character_id)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"CREATE TABLE store_interiors (id VARCHAR(64) NOT NULL PRIMARY KEY, character_id VARCHAR(64) NOT NULL, INDEX idx_store_interiors_character (character_id)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"INSERT INTO characters (id, name) VALUES ('char01', 'Owner')",
		"INSERT INTO character_stores (id, character_id) VALUES ('st01', 'char01')",
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}

	for range 2 {
		for _, stmt := range strings.Split(script, "//") {
			if query := strings.TrimSpace(stmt); query != "" {
				if _, err := db.ExecContext(ctx, query); err != nil {
					t.Fatalf("apply migration 186: %v", err)
				}
			}
		}
	}

	for _, table := range []string{"character_stores", "store_sales", "store_interiors"} {
		var colType, charset, collation, nullable string
		err := db.QueryRowContext(ctx, `
			SELECT COLUMN_TYPE, CHARACTER_SET_NAME, COLLATION_NAME, IS_NULLABLE
			FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = 'character_id'
		`, table).Scan(&colType, &charset, &collation, &nullable)
		if err != nil {
			t.Fatalf("inspect %s.character_id: %v", table, err)
		}
		if colType != "char(32)" || charset != "utf8mb4" || collation != "utf8mb4_general_ci" || nullable != "NO" {
			t.Fatalf("%s.character_id = (%s, %s, %s, nullable=%s), want (char(32), utf8mb4, utf8mb4_general_ci, nullable=NO)",
				table, colType, charset, collation, nullable)
		}
	}

	var ownerName string
	if err := db.QueryRowContext(ctx, `
		SELECT c.name FROM character_stores s JOIN characters c ON c.id = s.character_id WHERE s.id = 'st01'
	`).Scan(&ownerName); err != nil || ownerName != "Owner" {
		t.Fatalf("plain join after migration = %q, %v; want Owner", ownerName, err)
	}

	var applied int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM schema_migrations WHERE version = '186_align_store_character_id_collation'
	`).Scan(&applied); err != nil || applied != 1 {
		t.Fatalf("schema_migrations count = %d, %v; want 1", applied, err)
	}
}

func TestStoreNameCollationMigration(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "migrations", "187_store_name_exact_collation.sql"))
	if err != nil {
		t.Fatal(err)
	}

	db := CreateTestDatabase(t)
	ctx := t.Context()
	for _, query := range []string{
		"CREATE TABLE schema_migrations (version VARCHAR(255) PRIMARY KEY)",
		"CREATE TABLE character_stores (id VARCHAR(64) NOT NULL PRIMARY KEY, character_id VARCHAR(64) NOT NULL UNIQUE, store_name VARCHAR(64) NOT NULL, INDEX idx_character_stores_store_name (store_name)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"INSERT INTO character_stores (id, character_id, store_name) VALUES ('st01', 'char01', 'ぱん屋'), ('st02', 'char02', 'ABC')",
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}

	for range 2 {
		for _, stmt := range strings.Split(string(source), ";") {
			if query := strings.TrimSpace(stmt); query != "" {
				if _, err := db.ExecContext(ctx, query); err != nil {
					t.Fatalf("apply migration 187: %v", err)
				}
			}
		}
	}

	var colType, charset, collation, nullable string
	if err := db.QueryRowContext(ctx, `
		SELECT COLUMN_TYPE, CHARACTER_SET_NAME, COLLATION_NAME, IS_NULLABLE
		FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'character_stores' AND COLUMN_NAME = 'store_name'
	`).Scan(&colType, &charset, &collation, &nullable); err != nil {
		t.Fatalf("inspect character_stores.store_name: %v", err)
	}
	if colType != "varchar(64)" || charset != "utf8mb4" || collation != "utf8mb4_nopad_bin" || nullable != "NO" {
		t.Fatalf("character_stores.store_name = (%s, %s, %s, nullable=%s), want (varchar(64), utf8mb4, utf8mb4_nopad_bin, nullable=NO)",
			colType, charset, collation, nullable)
	}

	var idxCount int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'character_stores' AND INDEX_NAME = 'idx_character_stores_store_name'
	`).Scan(&idxCount); err != nil || idxCount != 1 {
		t.Fatalf("idx_character_stores_store_name count = %d, %v; want 1", idxCount, err)
	}

	for id, want := range map[string]string{"st01": "ぱん屋", "st02": "ABC"} {
		var got string
		if err := db.QueryRowContext(ctx, `SELECT store_name FROM character_stores WHERE id = ?`, id).Scan(&got); err != nil || got != want {
			t.Fatalf("store %s name = %q, %v; want %q", id, got, err, want)
		}
	}

	var applied int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM schema_migrations WHERE version = '187_store_name_exact_collation'
	`).Scan(&applied); err != nil || applied != 1 {
		t.Fatalf("schema_migrations count = %d, %v; want 1", applied, err)
	}
}

func TestStoreRepositoryExcludeSoftBannedOwners(t *testing.T) {
	db := OpenTestDB(t)
	ctx := context.Background()

	storeRepo, err := NewStoreRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	activeOwner, err := CreateTestCharacter(ctx, db, "ActiveSt")
	if err != nil {
		t.Fatal(err)
	}
	bannedOwner, err := CreateTestCharacter(ctx, db, "BannedSt")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	townID := fmt.Sprintf("town_ban_%d", time.Now().UnixNano()%100000000)
	suffix := id.New()[:8]
	activeStoreName := "有効店_" + suffix
	bannedStoreName := "凍結店_" + suffix

	activeStore := store.Store{
		ID:          "st_" + activeOwner.ID,
		CharacterID: activeOwner.ID,
		TownID:      townID,
		StoreName:   activeStoreName,
		HouseStyle:  "001",
		Wallpaper:   "bg_none",
		ExpiresAt:   now.Add(time.Hour),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	bannedStore := store.Store{
		ID:          "st_" + bannedOwner.ID,
		CharacterID: bannedOwner.ID,
		TownID:      townID,
		StoreName:   bannedStoreName,
		HouseStyle:  "002",
		Wallpaper:   "bg_none",
		ExpiresAt:   now.Add(time.Hour),
		CreatedAt:   now.Add(time.Second),
		UpdatedAt:   now,
	}

	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, storeID := range []string{activeStore.ID, bannedStore.ID} {
			if err := storeRepo.DeleteStore(cleanupCtx, storeID); err != nil {
				t.Errorf("cleanup DeleteStore %s: %v", storeID, err)
			}
		}
		for _, c := range []struct{ id, playerID string }{
			{activeOwner.ID, activeOwner.PlayerID},
			{bannedOwner.ID, bannedOwner.PlayerID},
		} {
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM character_depots WHERE character_id = ?", c.id); err != nil {
				t.Errorf("cleanup character_depots %s: %v", c.id, err)
			}
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM characters WHERE id = ?", c.id); err != nil {
				t.Errorf("cleanup character %s: %v", c.id, err)
			}
			if c.playerID != "" {
				if _, err := db.ExecContext(cleanupCtx, "DELETE FROM players WHERE id = ?", c.playerID); err != nil {
					t.Errorf("cleanup player %s: %v", c.playerID, err)
				}
			}
		}
	})

	for _, st := range []store.Store{activeStore, bannedStore} {
		if err := storeRepo.SaveStore(ctx, st); err != nil {
			t.Fatalf("SaveStore(%s): %v", st.ID, err)
		}
	}

	if _, err := db.ExecContext(ctx, "UPDATE players SET banned_at = ? WHERE id = ?", now, bannedOwner.PlayerID); err != nil {
		t.Fatalf("soft-ban player: %v", err)
	}

	// GetStoreByID: active succeeds, banned returns ErrStoreNotFound
	gotActive, err := storeRepo.GetStoreByID(ctx, activeStore.ID)
	if err != nil {
		t.Fatalf("GetStoreByID(active) error = %v", err)
	}
	if gotActive.ID != activeStore.ID || gotActive.StoreName != activeStoreName {
		t.Fatalf("GetStoreByID(active) = %+v, want id=%s name=%q", gotActive, activeStore.ID, activeStoreName)
	}
	if _, err := storeRepo.GetStoreByID(ctx, bannedStore.ID); !errors.Is(err, store.ErrStoreNotFound) {
		t.Fatalf("GetStoreByID(banned) error = %v, want %v", err, store.ErrStoreNotFound)
	}

	// CountActiveTownStores: counts only active owner's store
	count, err := storeRepo.CountActiveTownStores(ctx, townID, now)
	if err != nil || count != 1 {
		t.Fatalf("CountActiveTownStores = (%d, %v), want (1, nil)", count, err)
	}

	// ListActiveStoresInTown: returns only active owner's store
	list, err := storeRepo.ListActiveStoresInTown(ctx, townID, now)
	if err != nil {
		t.Fatalf("ListActiveStoresInTown() error = %v", err)
	}
	if len(list) != 1 || list[0].ID != activeStore.ID || list[0].OwnerName != activeOwner.Name {
		t.Fatalf("ListActiveStoresInTown() = %+v, want only active store %s (%s)", list, activeStore.ID, activeOwner.Name)
	}

	// ActiveStoreNameExists: true for active store name, false for banned-only store name
	exists, err := storeRepo.ActiveStoreNameExists(ctx, activeStoreName, now)
	if err != nil || !exists {
		t.Fatalf("ActiveStoreNameExists(active) = (%v, %v), want (true, nil)", exists, err)
	}
	exists, err = storeRepo.ActiveStoreNameExists(ctx, bannedStoreName, now)
	if err != nil || exists {
		t.Fatalf("ActiveStoreNameExists(banned) = (%v, %v), want (false, nil)", exists, err)
	}
}
