package economy

import (
	"context"
	"fmt"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
)

// ExchangeRequest describes a compound atomic economic exchange.
type ExchangeRequest struct {
	CharacterID        string
	DeductGold         int
	AddGold            int
	DeductMedals       int
	AddMedals          int
	ConsumeInstanceID  string
	ConsumeInstanceQty int
	GrantDefinitionID  string
	GrantQuantity      int
}

// ExchangeResult describes the outcome of a compound economic exchange.
type ExchangeResult struct {
	Character   corecharacter.Character
	Inventory   coreinventory.Inventory
	GrantedItem *coreitem.Instance
}

// Exchange performs a compound atomic currency and inventory exchange following strict lock hierarchy.
func (s *Service) Exchange(ctx context.Context, req ExchangeRequest) (*ExchangeResult, error) {
	if strings.TrimSpace(req.CharacterID) == "" {
		return nil, ErrInvalidCharacterID
	}
	if req.DeductGold < 0 || req.AddGold < 0 || req.DeductMedals < 0 || req.AddMedals < 0 {
		return nil, ErrInvalidAmount
	}
	if req.ConsumeInstanceQty < 0 || req.GrantQuantity < 0 {
		return nil, ErrInvalidQuantity
	}

	var result *ExchangeResult

	err := s.runInTx(ctx, func(txCtx context.Context) error {
		// 1. Lock Character first (Deterministic lock order: characters -> inventory_items)
		char, err := s.findCharacter(txCtx, req.CharacterID)
		if err != nil {
			return characterLookupError(err)
		}

		if err := s.checkMutation(txCtx, req.CharacterID); err != nil {
			return err
		}

		// Validate gold and medal deductions
		if req.DeductGold > 0 {
			if char.Money < req.DeductGold {
				return ErrInsufficientGold
			}
			if err := char.DeductMoney(req.DeductGold); err != nil {
				return ErrInsufficientGold
			}
		}
		if req.DeductMedals > 0 {
			if char.SmallMedals < req.DeductMedals {
				return ErrInsufficientMedals
			}
			if err := char.DeductSmallMedals(req.DeductMedals); err != nil {
				return ErrInsufficientMedals
			}
		}
		if req.AddGold > 0 {
			if err := char.AddMoney(req.AddGold); err != nil {
				return err
			}
		}
		if req.AddMedals > 0 {
			if err := char.AddSmallMedals(req.AddMedals); err != nil {
				return err
			}
		}

		// 2. Lock Inventory next
		needsInventory := req.ConsumeInstanceID != "" || req.GrantDefinitionID != ""
		var inv coreinventory.Inventory
		var grantedInst *coreitem.Instance

		if needsInventory {
			inv, err = s.findInventory(txCtx, req.CharacterID)
			if err != nil {
				return err
			}

			// Validate and consume item instance if requested
			if req.ConsumeInstanceID != "" && req.ConsumeInstanceQty > 0 {
				inst, found := inv.Find(req.ConsumeInstanceID)
				if !found {
					return ErrItemNotFound
				}
				if inst.Quantity < req.ConsumeInstanceQty {
					return ErrInsufficientItemQuantity
				}
				if err := inv.Consume(req.ConsumeInstanceID, req.ConsumeInstanceQty); err != nil {
					return err
				}
			}

			// Grant item if requested
			if req.GrantDefinitionID != "" && req.GrantQuantity > 0 {
				if inv.IsFull(req.GrantDefinitionID) {
					return ErrInventoryFull
				}
				newInst, err := coreitem.NewInstance(req.GrantDefinitionID, req.GrantQuantity)
				if err != nil {
					return err
				}
				if err := inv.Add(newInst); err != nil {
					return fmt.Errorf("%w: %v", ErrInventoryFull, err)
				}
				grantedInst = &newInst
			}

			if err := s.inventories.Save(txCtx, inv); err != nil {
				return err
			}
		}

		if err := s.characters.Update(txCtx, char); err != nil {
			return err
		}

		result = &ExchangeResult{
			Character:   char,
			Inventory:   inv,
			GrantedItem: grantedInst,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
