package store

import (
	"context"
	"strings"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
)

// ListGoldItem lists an item from the character's depot for gold sale.
// Transaction: RunInTx.
// Lock Order: characters(2) -> inventory_items(3) -> character_depots/depot_items(5).
func (s *Service) ListGoldItem(ctx context.Context, characterID, depotItemInstanceID string, price int) (*Sale, error) {
	if price < 1 || price > 999999 {
		return nil, ErrInvalidPrice
	}

	now := s.nowFunc().UTC()
	var createdSale *Sale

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

		itemName := itemInst.DefinitionID
		if s.itemCatalog != nil {
			if def, err := s.itemCatalog.FindByID(itemInst.DefinitionID); err == nil {
				itemName = def.Name
			}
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

		saleObj := Sale{
			ID:               s.idGen(),
			StoreID:          st.ID,
			CharacterID:      characterID,
			SlotNumber:       slotNumber,
			ItemDefinitionID: itemInst.DefinitionID,
			ItemName:         itemName,
			Quantity:         1,
			EnhancementLevel: itemInst.EnhancementLevel,
			SaleType:         SaleTypeGold,
			Price:            price,
			WishItemName:     "",
			CreatedAt:        now,
		}
		if err := s.repo.SaveSale(txCtx, saleObj); err != nil {
			return err
		}
		if err := s.recordHeldCollection(txCtx, characterID, inv); err != nil {
			return err
		}

		createdSale = &saleObj
		return nil
	})
	if err != nil {
		return nil, err
	}
	return createdSale, nil
}

// ListBarterItem lists an item from the character's depot for barter exchange with a desired item.
// Transaction: RunInTx.
// Lock Order: characters(2) -> inventory_items(3) -> character_depots/depot_items(5).
func (s *Service) ListBarterItem(ctx context.Context, characterID, depotItemInstanceID, wishItemName string) (*Sale, error) {
	// Legacy validates only a non-empty wish (store.cgi:208); an empty one
	// lists a barter no visitor can complete.
	resolvedWishName := strings.TrimSpace(wishItemName)
	if wishItemName != "" {
		if resolvedWishName == "" {
			return nil, ErrItemNotFound
		}
		if s.itemCatalog != nil {
			def, err := s.itemCatalog.FindByName(resolvedWishName)
			if err != nil {
				return nil, ErrItemNotFound
			}
			resolvedWishName = def.Name
		}
	}

	now := s.nowFunc().UTC()
	var createdSale *Sale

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

		itemName := itemInst.DefinitionID
		if s.itemCatalog != nil {
			if def, err := s.itemCatalog.FindByID(itemInst.DefinitionID); err == nil {
				itemName = def.Name
			}
		}

		if err := s.depotRepo.Save(txCtx, dep); err != nil {
			return err
		}

		usedSlots := make(map[int]bool)
		for _, sale := range sales {
			usedSlots[sale.SlotNumber] = true
		}
		slotNumber := 1
		for usedSlots[slotNumber] {
			slotNumber++
		}

		saleObj := Sale{
			ID:               s.idGen(),
			StoreID:          st.ID,
			CharacterID:      characterID,
			SlotNumber:       slotNumber,
			ItemDefinitionID: itemInst.DefinitionID,
			ItemName:         itemName,
			Quantity:         1,
			EnhancementLevel: itemInst.EnhancementLevel,
			SaleType:         SaleTypeBarter,
			Price:            0,
			WishItemName:     resolvedWishName,
			CreatedAt:        now,
		}
		if err := s.repo.SaveSale(txCtx, saleObj); err != nil {
			return err
		}
		if err := s.recordHeldCollection(txCtx, characterID, inv); err != nil {
			return err
		}

		createdSale = &saleObj
		return nil
	})
	if err != nil {
		return nil, err
	}
	return createdSale, nil
}

// recordHeldCollection mirrors legacy add_collection (store.cgi:175-176, 276-277;
// goods.cgi:78-79): registers all held hand items rather than a Depot-delivered item.
func (s *Service) recordHeldCollection(ctx context.Context, characterID string, inv coreinventory.Inventory, fallbackNames ...map[string]string) error {
	if s.collection == nil {
		return nil
	}
	for _, held := range inv.Items {
		itemName := held.DefinitionID
		handKind := coreitem.LegacyHandKindByID(held.DefinitionID)
		if s.itemCatalog != nil {
			if def, err := s.itemCatalog.FindByID(held.DefinitionID); err == nil {
				itemName = def.Name
				handKind = def.LegacyHandKind()
			}
		}
		if itemName == held.DefinitionID && len(fallbackNames) > 0 {
			if name, ok := fallbackNames[0][held.DefinitionID]; ok && name != "" {
				itemName = name
			}
		}
		if err := s.collection.RecordItemDiscovered(ctx, characterID, held.DefinitionID, itemName, collectionCategoryForHandKind(handKind)); err != nil {
			return err
		}
	}
	return nil
}

func collectionCategoryForHandKind(kind int) string {
	switch kind {
	case 1:
		return "weapon"
	case 2:
		return "armor"
	default:
		return "item"
	}
}

// WithdrawListing withdraws a listed item back to the owner's depot.
func (s *Service) WithdrawListing(ctx context.Context, characterID, saleID string) error {
	return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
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

		dep.Deliver(coreitem.Instance{
			ID:               s.idGen(),
			DefinitionID:     sale.ItemDefinitionID,
			Quantity:         sale.Quantity,
			EnhancementLevel: sale.EnhancementLevel,
		})
		if err := s.depotRepo.Save(txCtx, dep); err != nil {
			return err
		}

		return s.repo.DeleteSale(txCtx, saleID)
	})
}
