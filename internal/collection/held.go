package collection

import (
	"context"
	"slices"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
)

// RecordHeldItems mirrors legacy add_collection (_add_collection.cgi):
// registers every item currently held in the character's hand inventory
// ($m{wea}, $m{arm}, $m{ite}) inside the caller's transaction. Item names
// and categories come from the item catalog, falling back to optional
// caller-supplied names (e.g. Oracle costume prizes) when absent from the
// configured catalog. It returns the names of the items that were not yet
// registered, in legacy hand order: weapon, armor, tool.
func (s *Service) RecordHeldItems(ctx context.Context, characterID string, inv coreinventory.Inventory, fallbackNames ...map[string]string) ([]string, error) {
	if characterID == "" {
		return nil, ErrInvalidCharacterID
	}
	if len(inv.Items) == 0 {
		return nil, nil
	}
	catalog, err := s.itemCatalog()
	if err != nil {
		return nil, err
	}
	var added [4][]string // by legacy hand kind, 1–3
	for _, held := range inv.Items {
		if held.DefinitionID == "" {
			return nil, ErrInvalidItemID
		}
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
		isNew, err := s.recordItem(ctx, characterID, held.DefinitionID, itemName, handKind)
		if err != nil {
			return nil, err
		}
		if isNew {
			added[handKind] = append(added[handKind], itemName)
		}
	}
	return slices.Concat(added[:]...), nil
}
