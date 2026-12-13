package secretshop

import (
	"context"
	"errors"
	"slices"
	"strings"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

// PurchaseResult contains outcome of a secret shop purchase.
type PurchaseResult struct {
	CharacterID         string `json:"character_id"`
	ActorName           string `json:"-"`
	Item                Item   `json:"item"`
	TotalPrice          int    `json:"total_price"`
	RemainingGold       int    `json:"remaining_gold"`
	InventoryInstanceID string `json:"inventory_instance_id"`
	TransferredToDepot  bool   `json:"transferred_to_depot"`
}

// PurchaseItem buys one unit, as legacy ＠かう does (secret.cgi kau): into the
// empty tool hand, otherwise to the Depot.
func (s *Service) PurchaseItem(ctx context.Context, characterID string, itemID string) (*PurchaseResult, error) {
	if strings.TrimSpace(characterID) == "" {
		return nil, ErrCharacterNotFound
	}

	var (
		shopItem           Item
		totalPrice         int
		grantedID          string
		transferredToDepot bool
	)

	res, err := s.economy.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID: characterID,
	}, func(tc *economy.TxContext) error {
		if !CheckEligibility(tc.Character) {
			return ErrAccessDenied
		}

		var ok bool
		shopItem, ok = s.catalog.FindByID(itemID)
		if !ok {
			return ErrItemNotFound
		}

		// Check helper quest exclusion filter if configured
		if s.helperFilter != nil {
			activeHelperItemIDs, err := s.helperFilter.GetActiveHelperItemIDs(tc)
			if err != nil {
				return err
			}
			if slices.Contains(activeHelperItemIDs, shopItem.ItemDefinitionID) {
				return ErrItemUnavailableInHelperQuest
			}
		}

		totalPrice = shopItem.Price
		if tc.Character.Money < totalPrice {
			return ErrInsufficientFunds
		}
		if err := tc.Character.DeductMoney(totalPrice); err != nil {
			return ErrInsufficientFunds
		}

		inv, err := s.inventoryRepo.FindByCharacterIDForUpdate(tc, tc.Character.ID)
		if err != nil {
			return err
		}

		if !inv.IsFull(shopItem.ItemDefinitionID) {
			newInst, err := coreitem.NewInstance(shopItem.ItemDefinitionID, 1)
			if err != nil {
				return err
			}
			if err := inv.Add(newInst); err != nil {
				return err
			}
			if err := s.inventoryRepo.Save(tc, inv); err != nil {
				return err
			}

			if s.collectionRecorder != nil {
				handKind := coreitem.LegacyHandKindByID(shopItem.ItemDefinitionID)
				if s.itemDefProvider != nil {
					if def, err := s.itemDefProvider.FindByID(shopItem.ItemDefinitionID); err == nil {
						handKind = def.LegacyHandKind()
					}
				}
				if err := s.collectionRecorder.RecordItemDiscovered(tc, tc.Character.ID, shopItem.ItemDefinitionID, shopItem.Name, coreitem.LegacyCollectionCategory(handKind)); err != nil {
					return err
				}
			}

			grantedID = newInst.ID
			return nil
		}

		// Tool hand occupied: route to depot
		if s.depotRepo == nil {
			return ErrDepotNotConfigured
		}

		dep, err := depot.FindOrCreate(tc, s.depotRepo, tc.Character)
		if err != nil {
			return err
		}

		inst, err := coreitem.NewInstance(shopItem.ItemDefinitionID, 1)
		if err != nil {
			return err
		}
		dep.Deliver(inst)

		if err := s.depotRepo.Save(tc, dep); err != nil {
			return err
		}

		grantedID = inst.ID
		transferredToDepot = true
		return nil
	})
	if err != nil {
		if errors.Is(err, economy.ErrInsufficientGold) {
			return nil, ErrInsufficientFunds
		}
		if errors.Is(err, economy.ErrCharacterNotFound) || errors.Is(err, economy.ErrInvalidCharacterID) {
			return nil, ErrCharacterNotFound
		}
		return nil, err
	}

	return &PurchaseResult{
		CharacterID:         res.Character.ID,
		ActorName:           res.Character.Name,
		Item:                shopItem,
		TotalPrice:          totalPrice,
		RemainingGold:       res.Character.Money,
		InventoryInstanceID: grantedID,
		TransferredToDepot:  transferredToDepot,
	}, nil
}
