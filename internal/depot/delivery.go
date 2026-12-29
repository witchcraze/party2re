package depot

import (
	"context"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
)

// DeliveredTo represents the destination of a delivered reward item.
type DeliveredTo string

const (
	DeliveredToInventory DeliveredTo = "inventory"
	DeliveredToDepot     DeliveredTo = "depot"
)

// InventoryDeliveryRepository defines the minimal persistence operations on inventory needed for delivery.
type InventoryDeliveryRepository interface {
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error)
	Save(ctx context.Context, inventory coreinventory.Inventory) error
}

// DepotDeliveryRepository defines the minimal persistence operations on depot needed for delivery.
type DepotDeliveryRepository interface {
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (Depot, error)
	Save(ctx context.Context, value Depot) error
}

// StoreTreasure puts found treasure into the character's Depot until it is full.
// The rest is lost, even where the Depot holds the same item (_npc_action.cgi:73–75).
// Transaction: the caller's. Lock Order: depot(5).
func StoreTreasure(ctx context.Context, repo DepotDeliveryRepository, char corecharacter.Character, items []item.Instance) (stored, lost []item.Instance, err error) {
	if len(items) == 0 {
		return nil, nil, nil
	}
	dep, err := FindOrCreate(ctx, repo, char)
	if err != nil {
		return nil, nil, err
	}
	for _, inst := range items {
		if dep.IsFull() {
			lost = append(lost, inst)
			continue
		}
		dep.Deliver(inst)
		stored = append(stored, inst)
	}
	if len(stored) > 0 {
		if err := repo.Save(ctx, dep); err != nil {
			return nil, nil, err
		}
	}
	return stored, lost, nil
}

// AcceptsTreasure reports whether a found treasure goes directly to the hand:
// only a legacy kind-3 item, and only while the tool hand is empty
// (_npc_action.cgi:66–72). Weapons, armor and every other case take the
// depot-or-loss path regardless of other empty hands or matching stacks.
func AcceptsTreasure(inv *coreinventory.Inventory, definitionID string) bool {
	if inv == nil {
		return false
	}
	return item.LegacyHandKindByID(definitionID) == 3 && !inv.IsHandOccupied(3)
}
