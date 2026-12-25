package gemstore

import (
	"context"
	"errors"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/economy"
)

func mapEconomyError(err error) error {
	if errors.Is(err, economy.ErrInsufficientGold) {
		return ErrInsufficientFunds
	}
	if errors.Is(err, economy.ErrCharacterNotFound) {
		return corecharacter.ErrNotFound
	}
	if errors.Is(err, economy.ErrInvalidCharacterID) {
		return ErrInvalidCharacterID
	}
	return err
}

// BuyGem purchases a gem from the gem store and places it into the character's dedicated Gem Box.
// Transaction: ExecuteTransaction
// Lock Order: characters(2) -> character_gem_boxes(8)
func (s *Service) BuyGem(ctx context.Context, characterID, gemID string) (BuyResult, error) {
	characterID = strings.TrimSpace(characterID)
	gemID = strings.TrimSpace(gemID)
	if characterID == "" {
		return BuyResult{}, ErrInvalidCharacterID
	}
	if gemID == "" {
		return BuyResult{}, ErrInvalidGemID
	}

	gem, ok := s.catalog.FindGemByID(gemID)
	if !ok {
		gem, ok = s.catalog.FindGemByName(gemID)
		if !ok {
			return BuyResult{}, ErrGemNotFound
		}
	}

	price := gem.ShopPrice()

	var (
		box  GemBox
		inst coreitem.Instance
	)
	txRes, err := s.txRunner.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID: characterID,
	}, func(tc *economy.TxContext) error {
		if !s.catalog.IsOnSale(gem.ID, tc.Character.JobLevel) {
			return ErrGemNotForSale
		}

		var err error
		box, err = s.getOrCreateGemBoxForUpdate(tc, tc.Character)
		if err != nil {
			return err
		}

		if box.IsFull() {
			return ErrGemBoxFull
		}

		if err := tc.Character.DeductMoney(price); err != nil {
			return ErrInsufficientFunds
		}

		inst, err = coreitem.NewInstance(gem.ID, 1)
		if err != nil {
			return err
		}

		if err := box.AddItem(inst); err != nil {
			return err
		}

		return s.gemBoxes.Save(tc, box)
	})
	if err != nil {
		return BuyResult{}, mapEconomyError(err)
	}

	return BuyResult{
		Character:    txRes.Character,
		GemBox:       box,
		Gem:          gem,
		Cost:         price,
		ItemInstance: inst,
	}, nil
}

// SellGem sells a gem from the character's Gem Box for 50% of its base price.
// Transaction: ExecuteTransaction
// Lock Order: characters(2) -> character_gem_boxes(8)
func (s *Service) SellGem(ctx context.Context, characterID, itemInstanceOrDefID string) (SellResult, error) {
	characterID = strings.TrimSpace(characterID)
	itemInstanceOrDefID = strings.TrimSpace(itemInstanceOrDefID)
	if characterID == "" {
		return SellResult{}, ErrInvalidCharacterID
	}
	if itemInstanceOrDefID == "" {
		return SellResult{}, ErrInvalidGemID
	}

	var (
		box       GemBox
		gem       Gem
		sellPrice int
	)
	txRes, err := s.txRunner.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID: characterID,
	}, func(tc *economy.TxContext) error {
		var err error
		box, err = s.getOrCreateGemBoxForUpdate(tc, tc.Character)
		if err != nil {
			return err
		}

		targetInst, ok := box.FindItem(itemInstanceOrDefID)
		if !ok {
			return ErrItemNotOwned
		}

		gem, ok = s.catalog.FindGemByID(targetInst.DefinitionID)
		if !ok {
			itemName := resolveItemName(targetInst.DefinitionID, s.catalog, s.items)
			gem, ok = s.catalog.FindGemByName(itemName)
			if !ok {
				return ErrGemNotFound
			}
		}

		sellPrice = gem.SalePrice()

		if _, err := box.RemoveItem(targetInst.ID); err != nil {
			return err
		}

		if err := s.gemBoxes.Save(tc, box); err != nil {
			return err
		}

		tc.AddGrant(economy.ResourceGrant{Gold: sellPrice})
		return nil
	})
	if err != nil {
		return SellResult{}, mapEconomyError(err)
	}

	return SellResult{
		Character: txRes.Character,
		GemBox:    box,
		Gem:       gem,
		Payout:    sellPrice,
	}, nil
}
