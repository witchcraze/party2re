package runhost

import (
	"context"

	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/depot"
)

// The empty asset stores let in-memory combat run its asset session. They are
// exported for the external test package.
type (
	EmptyInventories struct{}
	EmptyDepots      struct{}
	EmptyEquipment   struct{}
)

func (EmptyInventories) FindByCharacterID(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.New(id)
}
func (s EmptyInventories) FindByCharacterIDForUpdate(ctx context.Context, id string) (coreinventory.Inventory, error) {
	return s.FindByCharacterID(ctx, id)
}
func (EmptyInventories) Save(context.Context, coreinventory.Inventory) error { return nil }

func (EmptyDepots) FindByCharacterID(context.Context, string) (depot.Depot, error) {
	return depot.Depot{}, depot.ErrNotFound
}
func (s EmptyDepots) FindByCharacterIDForUpdate(ctx context.Context, id string) (depot.Depot, error) {
	return s.FindByCharacterID(ctx, id)
}
func (EmptyDepots) Save(context.Context, depot.Depot) error { return nil }

func (EmptyEquipment) FindByCharacterIDForUpdate(_ context.Context, id string) (coreequipment.Equipment, error) {
	return coreequipment.New(id)
}
func (EmptyEquipment) Save(context.Context, coreequipment.Equipment) error { return nil }
