package eventplaza

import (
	"context"
	"errors"
	"fmt"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

// BazaarPurchaseResult represents the result of buying goods from the traveling merchant.
type BazaarPurchaseResult struct {
	CharacterID         string     `json:"character_id"`
	Item                BazaarItem `json:"item"`
	TotalPrice          int        `json:"total_price"`
	RemainingGold       int        `json:"remaining_gold"`
	InventoryInstanceID string     `json:"inventory_instance_id"`
	TransferredToDepot  bool       `json:"transferred_to_depot"`
}

// PurchaseBazaarItem records the request's visit, then sells one item from the tier selected before that refresh.
func (s *Service) PurchaseBazaarItem(
	ctx context.Context,
	characterID string,
	itemID string,
) (BazaarPurchaseResult, error) {
	participants, err := s.visit(ctx, characterID)
	if err != nil {
		return BazaarPurchaseResult{}, err
	}

	currentTier, _, _ := CalculateMerchantTier(participants.Stored)
	if currentTier <= 0 {
		return BazaarPurchaseResult{}, ErrMerchantNotPresent
	}

	var targetItem *BazaarItem
	for i := range s.bazaarCatalog {
		if s.bazaarCatalog[i].ID == itemID || s.bazaarCatalog[i].ItemDefinitionID == itemID {
			targetItem = &s.bazaarCatalog[i]
			break
		}
	}
	if targetItem == nil {
		return BazaarPurchaseResult{}, ErrItemNotFound
	}

	if targetItem.TierRequired != currentTier {
		return BazaarPurchaseResult{}, ErrItemTierLocked
	}

	if s.helper != nil {
		activeHelperIDs, err := s.helper.GetActiveHelperItemIDs(ctx, s.clock.Now())
		if err != nil {
			return BazaarPurchaseResult{}, fmt.Errorf("failed to get active helper items: %w", err)
		}
		for _, helperID := range activeHelperIDs {
			if helperID == targetItem.ItemDefinitionID {
				return BazaarPurchaseResult{}, ErrItemUnavailable
			}
		}
	}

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

		if !inv.IsFull(targetItem.ItemDefinitionID) {
			res, err := s.economy.Exchange(txCtx, economy.ExchangeRequest{
				CharacterID:       characterID,
				DeductGold:        targetItem.Price,
				GrantDefinitionID: targetItem.ItemDefinitionID,
				GrantQuantity:     1,
			})
			if err != nil {
				return purchaseExchangeError(err)
			}

			if s.recorder != nil {
				handKind := coreitem.LegacyHandKindByID(targetItem.ItemDefinitionID)
				if s.itemDefProvider != nil {
					if def, err := s.itemDefProvider.FindByID(targetItem.ItemDefinitionID); err == nil {
						handKind = def.LegacyHandKind()
					}
				}
				if err := s.recorder.RecordItemDiscovered(txCtx, characterID, targetItem.ItemDefinitionID, targetItem.Name, coreitem.LegacyCollectionCategory(handKind)); err != nil {
					return err
				}
			}

			result = BazaarPurchaseResult{
				CharacterID:         characterID,
				Item:                *targetItem,
				TotalPrice:          targetItem.Price,
				RemainingGold:       res.Character.Money,
				InventoryInstanceID: res.GrantedItem.ID,
			}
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

		inst, err := coreitem.NewInstance(targetItem.ItemDefinitionID, 1)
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

		result = BazaarPurchaseResult{
			CharacterID:         characterID,
			Item:                *targetItem,
			TotalPrice:          targetItem.Price,
			RemainingGold:       res.Character.Money,
			InventoryInstanceID: inst.ID,
			TransferredToDepot:  true,
		}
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
