package store

import (
	"context"
	"strings"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/id"
)

// ListGoldItem lists an item from the character's depot for gold sale.
// Transaction: delegates to listItem (RunInTx).
// Lock Order: characters(2) -> inventory_items(3) -> character_depots/depot_items(5).
func (s *Service) ListGoldItem(ctx context.Context, characterID, depotItemInstanceID string, price int) (*Sale, error) {
	if price < 1 || price > 999999 {
		return nil, ErrInvalidPrice
	}

	return s.listItem(ctx, depotItemInstanceID, Sale{CharacterID: characterID, SaleType: SaleTypeGold, Price: price})
}

// ListBarterItem lists an item from the character's depot for barter exchange with a desired item.
// Transaction: delegates to listItem (RunInTx).
// Lock Order: characters(2) -> inventory_items(3) -> character_depots/depot_items(5).
func (s *Service) ListBarterItem(ctx context.Context, characterID, depotItemInstanceID, wishItemName string) (*Sale, error) {
	// Legacy validates only a non-empty wish (store.cgi:208); an empty one
	// lists a barter no visitor can complete.
	var wish coreitem.Definition
	if wishItemName != "" {
		wishItemName = strings.TrimSpace(wishItemName)
		if s.itemCatalog == nil || wishItemName == "" {
			return nil, ErrItemNotFound
		}
		var err error
		wish, err = s.itemCatalog.FindByName(wishItemName)
		if err != nil {
			return nil, ErrItemNotFound
		}
	}

	return s.listItem(ctx, depotItemInstanceID, Sale{CharacterID: characterID, SaleType: SaleTypeBarter, WishItemDefinitionID: wish.ID})
}

func (s *Service) listItem(ctx context.Context, depotItemInstanceID string, sale Sale) (*Sale, error) {
	characterID := sale.CharacterID
	now := s.nowFunc().UTC()

	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		char, err := s.charRepo.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}
		if err := s.checkMutation(txCtx, characterID); err != nil {
			return err
		}

		var inv coreinventory.Inventory
		if s.collection != nil && s.invRepo != nil {
			inv, err = s.invRepo.FindByCharacterIDForUpdate(txCtx, characterID)
			if err != nil {
				return err
			}
		}

		dep, err := depot.FindOrCreate(txCtx, s.depotRepo, char)
		if err != nil {
			return err
		}

		st, err := s.repo.GetStoreByCharacterID(txCtx, characterID)
		if err != nil {
			return err
		}
		if !st.IsActive(now) {
			return ErrStoreExpired
		}

		sales, err := s.repo.GetSalesByStoreID(txCtx, st.ID)
		if err != nil {
			return err
		}
		if len(sales) >= MaxListings(char.OverStore) {
			return ErrMaxListingsReached
		}

		// Withdraw 1 from depot
		itemInst, err := dep.ConsumeOne(depotItemInstanceID)
		if err != nil {
			return ErrItemNotFound
		}

		if err := s.depotRepo.Save(txCtx, dep); err != nil {
			return err
		}

		// Find next available slot number
		usedSlots := make(map[int]bool)
		for _, sale := range sales {
			usedSlots[sale.SlotNumber] = true
		}
		slotNumber := 1
		for usedSlots[slotNumber] {
			slotNumber++
		}

		sale.ID = id.New()
		sale.StoreID = st.ID
		sale.SlotNumber = slotNumber
		sale.ItemDefinitionID = itemInst.DefinitionID
		sale.Quantity = 1
		sale.EnhancementLevel = itemInst.EnhancementLevel
		sale.CreatedAt = now
		if err := s.repo.SaveSale(txCtx, sale); err != nil {
			return err
		}
		if s.collection != nil {
			if sale.Registered, err = s.collection.RecordHeldItems(txCtx, characterID, inv); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	s.setSaleNames(&sale)
	return &sale, nil
}

// WithdrawListing withdraws a listed item back to the owner's depot and
// returns the withdrawn listing.
func (s *Service) WithdrawListing(ctx context.Context, characterID, saleID string) (*Sale, error) {
	var withdrawn Sale
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		// Rank 0: shared sale lock
		sale, err := s.repo.GetSaleByIDForUpdate(txCtx, saleID)
		if err != nil {
			return err
		}
		if sale.CharacterID != characterID {
			return ErrListingNotFound
		}

		// Rank 2: character lock
		char, err := s.charRepo.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}
		if err := s.checkMutation(txCtx, characterID); err != nil {
			return err
		}

		// Owner commands need an active store, as legacy owners act inside it.
		st, err := s.repo.GetStoreByCharacterID(txCtx, characterID)
		if err != nil {
			return err
		}
		if !st.IsActive(s.nowFunc().UTC()) {
			return ErrStoreExpired
		}

		// Rank 5: depot lock
		dep, err := depot.FindOrCreate(txCtx, s.depotRepo, char)
		if err != nil {
			return err
		}

		delivered, err := sale.newItem()
		if err != nil {
			return err
		}
		dep.Deliver(delivered)
		if err := s.depotRepo.Save(txCtx, dep); err != nil {
			return err
		}

		withdrawn = sale
		return s.repo.DeleteSale(txCtx, saleID)
	})
	if err != nil {
		return nil, err
	}
	s.setSaleNames(&withdrawn)
	return &withdrawn, nil
}

func (s *Service) setSaleNames(sale *Sale) {
	sale.ItemName = s.itemName(sale.ItemDefinitionID)
	sale.WishItemName = s.itemName(sale.WishItemDefinitionID)
}

func (s *Service) itemName(definitionID string) string {
	if definitionID != "" && s.itemCatalog != nil {
		if def, err := s.itemCatalog.FindByID(definitionID); err == nil {
			return def.Name
		}
	}
	return definitionID
}

func (sale Sale) newItem() (coreitem.Instance, error) {
	return coreitem.NewInstanceWithEnhancement(sale.ItemDefinitionID, sale.Quantity, sale.EnhancementLevel)
}
