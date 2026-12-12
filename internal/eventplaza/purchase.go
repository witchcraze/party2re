package eventplaza

import (
	"context"
	"errors"
	"slices"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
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

	var result BazaarPurchaseResult

	operation := func(txCtx context.Context) error {
		char, err := s.characterRepo.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			if errors.Is(err, corecharacter.ErrNotFound) {
				return ErrCharacterNotFound
			}
			return err
		}

		if char.Money < targetItem.Price {
			return ErrInsufficientGold
		}

		inv, err := s.inventoryRepo.FindByCharacterIDForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}

		if !inv.IsFull(targetItem.ItemID) {
			res, err := s.economy.Exchange(txCtx, economy.ExchangeRequest{
				CharacterID:       characterID,
				DeductGold:        targetItem.Price,
				GrantDefinitionID: targetItem.ItemID,
				GrantQuantity:     1,
			})
			if err != nil {
				return purchaseExchangeError(err)
			}

			if s.recorder != nil {
				handKind := coreitem.LegacyHandKindByID(targetItem.ItemID)
				if s.itemDefProvider != nil {
					if def, err := s.itemDefProvider.FindByID(targetItem.ItemID); err == nil {
						handKind = def.LegacyHandKind()
					}
				}
				if err := s.recorder.RecordItemDiscovered(txCtx, characterID, targetItem.ItemID, targetItem.Name, coreitem.LegacyCollectionCategory(handKind)); err != nil {
					return err
				}
			}

			result = BazaarPurchaseResult{Item: targetItem, RemainingGold: res.Character.Money}
			return nil
		}

		if s.depotRepo == nil {
			return ErrDepotNotConfigured
		}

		dep, err := s.depotRepo.FindByCharacterIDForUpdate(txCtx, characterID)
		if err != nil {
			if !errors.Is(err, depot.ErrNotFound) {
				return err
			}
			dep, err = depot.NewDepotWithCapacity(characterID, char.JobLevel, 0, char.OverDepot)
			if err != nil {
				return err
			}
		}
		dep.RefreshCapacity(char.JobLevel, char.OverDepot)

		inst, err := coreitem.NewInstance(targetItem.ItemID, 1)
		if err != nil {
			return err
		}

		dep.Deliver(inst)

		res, err := s.economy.Exchange(txCtx, economy.ExchangeRequest{
			CharacterID: characterID,
			DeductGold:  targetItem.Price,
		})
		if err != nil {
			return purchaseExchangeError(err)
		}

		if err := s.depotRepo.Save(txCtx, dep); err != nil {
			return err
		}

		result = BazaarPurchaseResult{Item: targetItem, RemainingGold: res.Character.Money, TransferredToDepot: true}
		return nil
	}

	if s.txProvider != nil {
		if err := s.txProvider.RunInTx(ctx, operation); err != nil {
			return BazaarPurchaseResult{}, err
		}
	} else {
		if err := operation(ctx); err != nil {
			return BazaarPurchaseResult{}, err
		}
	}

	return result, nil
}

func purchaseExchangeError(err error) error {
	switch {
	case errors.Is(err, economy.ErrInsufficientGold):
		return ErrInsufficientGold
	case errors.Is(err, economy.ErrCharacterNotFound):
		return ErrCharacterNotFound
	}
	return err
}
