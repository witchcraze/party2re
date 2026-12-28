package database

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/store"
)

type StoreRepository struct {
	db *sql.DB
}

func NewStoreRepository(db *sql.DB) (*StoreRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &StoreRepository{db: db}, nil
}

func (r *StoreRepository) GetStoreByCharacterID(ctx context.Context, characterID string) (store.Store, error) {
	return r.queryStore(ctx, `
		SELECT id, character_id, town_id, store_name, house_style, wallpaper, expires_at, created_at, updated_at
		FROM character_stores
		WHERE character_id = ?
	`, characterID)
}

func (r *StoreRepository) GetStoreByID(ctx context.Context, storeID string) (store.Store, error) {
	return r.queryStore(ctx, `
		SELECT s.id, s.character_id, s.town_id, s.store_name, s.house_style, s.wallpaper, s.expires_at, s.created_at, s.updated_at
		FROM character_stores s
		JOIN characters c ON c.id = s.character_id
		JOIN players p ON p.id = c.player_id AND p.banned_at IS NULL
		WHERE s.id = ?
	`, storeID)
}

func (r *StoreRepository) ActiveStoreNameExists(ctx context.Context, storeName string, now time.Time) (bool, error) {
	var exists bool
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1
			FROM character_stores s
			JOIN characters c ON c.id = s.character_id
			JOIN players p ON p.id = c.player_id AND p.banned_at IS NULL
			WHERE s.store_name = ? AND s.expires_at > ?
		)
	`, storeName, now).Scan(&exists)
	return exists, err
}

// LockStoreNamesForUpdate holds the shared name-claim row until the ambient transaction ends.
func (r *StoreRepository) LockStoreNamesForUpdate(ctx context.Context) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO store_name_lock (id) VALUES (1)
		ON DUPLICATE KEY UPDATE id = id
	`)
	return err
}

func (r *StoreRepository) queryStore(ctx context.Context, query string, arg interface{}) (store.Store, error) {
	var s store.Store
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, query, arg).Scan(
		&s.ID,
		&s.CharacterID,
		&s.TownID,
		&s.StoreName,
		&s.HouseStyle,
		&s.Wallpaper,
		&s.ExpiresAt,
		&s.CreatedAt,
		&s.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Store{}, store.ErrStoreNotFound
	}
	if err != nil {
		return store.Store{}, err
	}
	return s, nil
}

// LockTownCapacityForUpdate takes the town's capacity row lock, creating the row if absent.
func (r *StoreRepository) LockTownCapacityForUpdate(ctx context.Context, townID string) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO store_town_capacity_lock (town_id) VALUES (?)
		ON DUPLICATE KEY UPDATE town_id = town_id
	`, townID)
	return err
}

func (r *StoreRepository) CountActiveTownStores(ctx context.Context, townID string, now time.Time) (int, error) {
	var count int
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM character_stores s
		JOIN characters c ON c.id = s.character_id
		JOIN players p ON p.id = c.player_id AND p.banned_at IS NULL
		WHERE s.town_id = ? AND s.expires_at > ?
	`, townID, now).Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (r *StoreRepository) ListActiveStoresInTown(ctx context.Context, townID string, now time.Time) ([]store.TownStore, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT s.id, s.character_id, s.town_id, s.store_name, s.house_style, s.wallpaper, s.expires_at, s.created_at, s.updated_at, c.name
		FROM character_stores s
		JOIN characters c ON c.id = s.character_id
		JOIN players p ON p.id = c.player_id AND p.banned_at IS NULL
		WHERE s.town_id = ? AND s.expires_at > ?
		ORDER BY s.created_at ASC
	`, townID, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var stores []store.TownStore
	for rows.Next() {
		var s store.TownStore
		if err := rows.Scan(
			&s.ID,
			&s.CharacterID,
			&s.TownID,
			&s.StoreName,
			&s.HouseStyle,
			&s.Wallpaper,
			&s.ExpiresAt,
			&s.CreatedAt,
			&s.UpdatedAt,
			&s.OwnerName,
		); err != nil {
			return nil, err
		}
		stores = append(stores, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if stores == nil {
		stores = []store.TownStore{}
	}
	return stores, nil
}

func (r *StoreRepository) SaveStore(ctx context.Context, s store.Store) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO character_stores (
			id, character_id, town_id, store_name, house_style, wallpaper, expires_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			`+keepOwner+`,
			town_id = VALUES(town_id),
			store_name = VALUES(store_name),
			house_style = VALUES(house_style),
			wallpaper = VALUES(wallpaper),
			expires_at = VALUES(expires_at),
			updated_at = VALUES(updated_at)
	`, s.ID, s.CharacterID, s.TownID, s.StoreName, s.HouseStyle, s.Wallpaper, s.ExpiresAt, s.CreatedAt, s.UpdatedAt)
	return itemOwnerError(err)
}

func (r *StoreRepository) DeleteStore(ctx context.Context, storeID string) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		DELETE FROM character_stores WHERE id = ?
	`, storeID)
	return err
}

func (r *StoreRepository) GetSalesByStoreID(ctx context.Context, storeID string) ([]store.Sale, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT id, store_id, character_id, slot_number, item_definition_id, quantity, enhancement_level, sale_type, price, wish_item_definition_id, created_at
		FROM store_sales
		WHERE store_id = ?
		ORDER BY slot_number ASC
	`, storeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sales []store.Sale
	for rows.Next() {
		var s store.Sale
		if err := rows.Scan(
			&s.ID,
			&s.StoreID,
			&s.CharacterID,
			&s.SlotNumber,
			&s.ItemDefinitionID,
			&s.Quantity,
			&s.EnhancementLevel,
			&s.SaleType,
			&s.Price,
			&s.WishItemDefinitionID,
			&s.CreatedAt,
		); err != nil {
			return nil, err
		}
		sales = append(sales, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if sales == nil {
		sales = []store.Sale{}
	}
	return sales, nil
}

func (r *StoreRepository) GetSaleByIDForUpdate(ctx context.Context, saleID string) (store.Sale, error) {
	var s store.Sale
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT id, store_id, character_id, slot_number, item_definition_id, quantity, enhancement_level, sale_type, price, wish_item_definition_id, created_at
		FROM store_sales
		WHERE id = ?
		FOR UPDATE
	`, saleID).Scan(
		&s.ID,
		&s.StoreID,
		&s.CharacterID,
		&s.SlotNumber,
		&s.ItemDefinitionID,
		&s.Quantity,
		&s.EnhancementLevel,
		&s.SaleType,
		&s.Price,
		&s.WishItemDefinitionID,
		&s.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Sale{}, store.ErrListingNotFound
	}
	if err != nil {
		return store.Sale{}, err
	}
	return s, nil
}

func (r *StoreRepository) SaveSale(ctx context.Context, sale store.Sale) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO store_sales (
			id, store_id, character_id, slot_number, item_definition_id, quantity, enhancement_level, sale_type, price, wish_item_definition_id, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			`+keepOwner+`,
			slot_number = VALUES(slot_number),
			item_definition_id = VALUES(item_definition_id),
			quantity = VALUES(quantity),
			enhancement_level = VALUES(enhancement_level),
			sale_type = VALUES(sale_type),
			price = VALUES(price),
			wish_item_definition_id = VALUES(wish_item_definition_id)
	`, sale.ID, sale.StoreID, sale.CharacterID, sale.SlotNumber, sale.ItemDefinitionID, sale.Quantity, sale.EnhancementLevel, sale.SaleType, sale.Price, sale.WishItemDefinitionID, sale.CreatedAt)
	return itemOwnerError(err)
}

func (r *StoreRepository) DeleteSale(ctx context.Context, saleID string) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		DELETE FROM store_sales WHERE id = ?
	`, saleID)
	return err
}

func (r *StoreRepository) GetInteriorsByStoreID(ctx context.Context, storeID string) ([]store.Interior, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT id, store_id, character_id, furniture_id, name, slot_index, created_at
		FROM store_interiors
		WHERE store_id = ?
		ORDER BY slot_index ASC
	`, storeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var interiors []store.Interior
	for rows.Next() {
		var in store.Interior
		if err := rows.Scan(
			&in.ID,
			&in.StoreID,
			&in.CharacterID,
			&in.FurnitureID,
			&in.Name,
			&in.SlotIndex,
			&in.CreatedAt,
		); err != nil {
			return nil, err
		}
		interiors = append(interiors, in)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if interiors == nil {
		interiors = []store.Interior{}
	}
	return interiors, nil
}

func (r *StoreRepository) SaveInterior(ctx context.Context, interior store.Interior) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO store_interiors (
			id, store_id, character_id, furniture_id, name, slot_index, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			`+keepOwner+`,
			name = VALUES(name),
			slot_index = VALUES(slot_index)
	`, interior.ID, interior.StoreID, interior.CharacterID, interior.FurnitureID, interior.Name, interior.SlotIndex, interior.CreatedAt)
	return itemOwnerError(err)
}

func (r *StoreRepository) DeleteInteriorsByStoreID(ctx context.Context, storeID string) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		DELETE FROM store_interiors WHERE store_id = ?
	`, storeID)
	return err
}

func (r *StoreRepository) UpdateInteriorName(ctx context.Context, characterID, interiorID, name string) error {
	exec := ExecutorFromContext(ctx, r.db)
	res, err := exec.ExecContext(ctx, `
		UPDATE store_interiors SET name = ? WHERE id = ? AND character_id = ?
	`, name, interiorID, characterID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	// With clientFoundRows=false, renaming to the current name reports 0 rows affected.
	var exists int
	err = exec.QueryRowContext(ctx, `
		SELECT 1 FROM store_interiors WHERE id = ? AND character_id = ?
	`, interiorID, characterID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrInteriorNotFound
	}
	return err
}

// UpdateHomeWallpaper updates the background wallpaper of the character's home.
func (r *StoreRepository) UpdateHomeWallpaper(ctx context.Context, characterID string, wallpaper string) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO character_homes (character_id, bgimg, updated_at)
		VALUES (?, ?, UTC_TIMESTAMP())
		ON DUPLICATE KEY UPDATE
			bgimg = VALUES(bgimg),
			updated_at = VALUES(updated_at)
	`, characterID, wallpaper)
	return err
}
