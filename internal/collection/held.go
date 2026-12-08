package collection

import (
	"context"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
)

// RecordHeldItems mirrors legacy add_collection (_add_collection.cgi):
// registers every item currently held in the character's hand inventory
// ($m{wea}, $m{arm}, $m{ite}) inside the caller's transaction. Item names
// and categories come from the item catalog, falling back to optional
// caller-supplied names (e.g. Oracle costume prizes) when absent from the
// configured catalog.
func (s *Service) RecordHeldItems(ctx context.Context, characterID string, inv coreinventory.Inventory, fallbackNames ...map[string]string) error {
	if characterID == "" {
		return ErrInvalidCharacterID
	}
	if len(inv.Items) == 0 {
		return nil
	}
	catalog := s.itemDefs
	if catalog == nil {
		var err error
		catalog, err = item.DefaultCatalog()
		if err != nil {
			return err
		}
	}
	for _, held := range inv.Items {
		itemName := held.DefinitionID
		handKind := item.LegacyHandKindByID(held.DefinitionID)
		if def, err := catalog.FindByID(held.DefinitionID); err == nil {
			itemName = def.Name
			handKind = def.LegacyHandKind()
		} else {
			for _, names := range fallbackNames {
				if name, ok := names[held.DefinitionID]; ok && name != "" {
					itemName = name
					break
				}
			}
		}
		if err := s.RecordItemDiscovered(ctx, characterID, held.DefinitionID, itemName, item.LegacyCollectionCategory(handKind)); err != nil {
			return err
		}
	}
	return nil
}
