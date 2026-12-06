package database

import (
	"context"
	"database/sql"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
)

// DeliverRewardItems delivers reward items for a character in the database using the specified policy.
func DeliverRewardItems( //lint:ignore production-deadcode tracked in #3415
	ctx context.Context,
	db *sql.DB,
	char corecharacter.Character,
	items []coreitem.Instance,
	policy depot.DeliveryPolicy,
) ([]depot.DeliveryResult, error) {
	if len(items) == 0 {
		return nil, nil
	}
	invRepo := &InventoryRepository{db: db}
	depotRepo := &DepotRepository{db: db}
	return depot.DeliverRewardItems(ctx, invRepo, depotRepo, char, items, policy)
}
