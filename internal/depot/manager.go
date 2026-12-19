package depot

import (
	"context"

	"github.com/witchcraze/party2re/internal/core/item"
)

// Manager updates an existing depot inside the caller's transaction.
type Manager struct{ Repository }

func (m Manager) Consume(ctx context.Context, characterID, itemInstanceID string, quantity int) error {
	dp, err := m.Repository.FindByCharacterIDForUpdate(ctx, characterID)
	if err != nil {
		return err
	}
	if _, err := dp.Consume(itemInstanceID, quantity); err != nil {
		return err
	}
	return m.Repository.Save(ctx, dp)
}

func (m Manager) ConsumeOne(ctx context.Context, characterID, itemInstanceID string) error {
	return m.Consume(ctx, characterID, itemInstanceID, 1)
}

func (m Manager) AppendDeliveries(ctx context.Context, characterID string, items []item.Instance) error {
	dp, err := m.Repository.FindByCharacterIDForUpdate(ctx, characterID)
	if err != nil {
		return err
	}
	for _, inst := range items {
		dp.AppendDelivery(inst)
	}
	return m.Repository.Save(ctx, dp)
}
