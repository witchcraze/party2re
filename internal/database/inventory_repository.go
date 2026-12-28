package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
)

type InventoryRepository struct {
	db *sql.DB
}

func NewInventoryRepository(db *sql.DB) (*InventoryRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &InventoryRepository{db: db}, nil
}

// keepOwner makes an upsert of an owned item fail, instead of changing the row, when its ID belongs
// to another character: character_id cannot be null.
const keepOwner = "character_id = IF(character_id = VALUES(character_id), character_id, NULL)"

func itemOwnerError(err error) error {
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "character_id") && strings.Contains(err.Error(), "cannot be null") {
		return fmt.Errorf("an item belongs to another character: %w", err)
	}
	return err
}

func (r *InventoryRepository) Save(ctx context.Context, value coreinventory.Inventory) error {
	return RunInTx(ctx, r.db, func(txCtx context.Context) error {
		executor := ExecutorFromContext(txCtx, r.db)
		if len(value.Items) == 0 {
			_, err := executor.ExecContext(txCtx, "DELETE inventory_items FROM inventory_items FORCE INDEX (idx_inventory_items_character) WHERE character_id = ?", value.CharacterID)
			return err
		}

		currentIDs := make([]any, 0, len(value.Items)+1)
		currentIDs = append(currentIDs, value.CharacterID)
		placeholders := make([]string, len(value.Items))
		for idx, instance := range value.Items {
			currentIDs = append(currentIDs, instance.ID)
			placeholders[idx] = "?"
			if _, err := executor.ExecContext(txCtx, `
				INSERT INTO inventory_items (id, character_id, definition_id, quantity, enhancement_level)
				VALUES (?, ?, ?, ?, ?)
				ON DUPLICATE KEY UPDATE
					`+keepOwner+`,
					definition_id = VALUES(definition_id),
					quantity = VALUES(quantity),
					enhancement_level = VALUES(enhancement_level)
			`, instance.ID, value.CharacterID, instance.DefinitionID, instance.Quantity, instance.EnhancementLevel); err != nil {
				return itemOwnerError(err)
			}
		}

		query := fmt.Sprintf("DELETE inventory_items FROM inventory_items FORCE INDEX (idx_inventory_items_character) WHERE character_id = ? AND id NOT IN (%s)", strings.Join(placeholders, ","))
		if _, err := executor.ExecContext(txCtx, query, currentIDs...); err != nil {
			return err
		}
		return nil
	})
}

func (r *InventoryRepository) FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	return r.findByCharacterIDWithQuery(ctx, characterID, `
		SELECT id, definition_id, quantity, enhancement_level
		FROM inventory_items
		WHERE character_id = ?
		ORDER BY id
	`)
}

func (r *InventoryRepository) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	// Full scans on sparse tables can lock another character's items.
	return r.findByCharacterIDWithQuery(ctx, characterID, `
		SELECT id, definition_id, quantity, enhancement_level
		FROM inventory_items FORCE INDEX (idx_inventory_items_character)
		WHERE character_id = ?
		ORDER BY id FOR UPDATE
	`)
}

func (r *InventoryRepository) findByCharacterIDWithQuery(ctx context.Context, characterID string, query string) (coreinventory.Inventory, error) {
	value, err := coreinventory.New(characterID)
	if err != nil {
		return coreinventory.Inventory{}, err
	}
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, query, characterID)
	if err != nil {
		return coreinventory.Inventory{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var instance item.Instance
		if err := rows.Scan(&instance.ID, &instance.DefinitionID, &instance.Quantity, &instance.EnhancementLevel); err != nil {
			return coreinventory.Inventory{}, err
		}
		if instance.ID == "" || instance.DefinitionID == "" || instance.Quantity <= 0 {
			return coreinventory.Inventory{}, coreinventory.ErrInvalidInventory
		}
		// Load rows as stored so callers can detect and handle an old ambiguous hand.
		value.Items = append(value.Items, instance)
	}
	if err := rows.Err(); err != nil {
		return coreinventory.Inventory{}, err
	}
	return value, nil
}
