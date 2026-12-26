package eventplaza

import (
	"context"
	"errors"
	"fmt"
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
	// Registered names the held items this purchase newly entered in the item collection.
	Registered []string
}

// PurchaseBazaarItem sells one item from the tier selected by this request's Visit,
// or from the current plaza row count when called without a prior Visit context.
func (s *Service) PurchaseBazaarItem(ctx context.Context, characterID, itemID string) (BazaarPurchaseResult, error) {
	tier, ok := visitTier(ctx)
	if !ok {
		var err error
		tier, err = s.currentTier(ctx)
		if err != nil {
			return BazaarPurchaseResult{}, err
		}
	}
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
	var registered []string

	res, err := s.economy.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID:   characterID,
		Cost:          economy.ResourceCost{Gold: targetItem.Price},
		LockInventory: true,
	}, func(tc *economy.TxContext) error {
		if !tc.Inventory.IsFull(targetItem.ItemID) {
			newInst, err := coreitem.NewInstance(targetItem.ItemID, 1)
			if err != nil {
				return err
			}
			if err := tc.Inventory.Add(newInst); err != nil {
				return fmt.Errorf("%w: %v", economy.ErrInventoryFull, err)
			}

			if s.recorder != nil {
				if registered, err = s.recorder.RecordHeldItems(tc, tc.Character.ID, tc.Inventory); err != nil {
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
		Registered:         registered,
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
