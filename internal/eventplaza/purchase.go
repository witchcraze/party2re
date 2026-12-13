package eventplaza

import (
	"context"
	"errors"
	"slices"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

// BazaarPurchaseResult is a purchase from the traveling merchant.
type BazaarPurchaseResult struct {
	Item               BazaarItem
	RemainingGold      int
	TransferredToDepot bool
}

// PurchaseBazaarItem sells one item from the tier the request's Visit selected.
func (s *Service) PurchaseBazaarItem(ctx context.Context, characterID, itemID string, tier int) (BazaarPurchaseResult, error) {
	if tier == 0 {
		return BazaarPurchaseResult{}, ErrMerchantNotPresent
	}
	goods, err := s.goods(ctx, tier)
	if err != nil {
		return BazaarPurchaseResult{}, err
	}
	index := slices.IndexFunc(goods, func(item BazaarItem) bool { return item.ItemID == itemID })
	if index < 0 {
		return BazaarPurchaseResult{}, ErrItemUnavailable
	}
	targetItem := goods[index]

	var transferredToDepot bool

	res, err := s.economy.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID:   characterID,
		Cost:          economy.ResourceCost{Gold: targetItem.Price},
		LockInventory: true,
	}, func(tc *economy.TxContext) error {
		if !tc.Inventory.IsFull(targetItem.ItemID) {
			tc.AddGrant(economy.ResourceGrant{
				ItemDefinitionID: targetItem.ItemID,
				ItemQuantity:     1,
			})

			if s.recorder != nil {
				handKind := coreitem.LegacyHandKindByID(targetItem.ItemID)
				if s.itemDefProvider != nil {
					if def, err := s.itemDefProvider.FindByID(targetItem.ItemID); err == nil {
						handKind = def.LegacyHandKind()
					}
				}
				if err := s.recorder.RecordItemDiscovered(tc, tc.Character.ID, targetItem.ItemID, targetItem.Name, coreitem.LegacyCollectionCategory(handKind)); err != nil {
					return err
				}
			}
			return nil
		}

		if s.depotRepo == nil {
			return ErrDepotNotConfigured
		}

		dep, err := depot.FindOrCreate(tc, s.depotRepo, tc.Character)
		if err != nil {
			return err
		}

		inst, err := coreitem.NewInstance(targetItem.ItemID, 1)
		if err != nil {
			return err
		}

		dep.Deliver(inst)

		if err := s.depotRepo.Save(tc, dep); err != nil {
			return err
		}

		transferredToDepot = true
		return nil
	})
	if err != nil {
		return BazaarPurchaseResult{}, purchaseTransactionError(err)
	}

	return BazaarPurchaseResult{
		Item:               targetItem,
		RemainingGold:      res.Character.Money,
		TransferredToDepot: transferredToDepot,
	}, nil
}

func purchaseTransactionError(err error) error {
	switch {
	case errors.Is(err, economy.ErrInsufficientGold):
		return ErrInsufficientGold
	case errors.Is(err, economy.ErrCharacterNotFound), errors.Is(err, economy.ErrInvalidCharacterID):
		return ErrCharacterNotFound
	}
	return err
}
