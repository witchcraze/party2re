package character

import (
	"context"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
)

// HeldItem is one carried hand of the owner's status header.
type HeldItem struct {
	EquippedItemInfo
	Quantity int `json:"quantity"`
}

// HeldItems are the legacy hands $m{wea}, $m{arm} and $m{ite} shown by the
// status header (lib/system.cgi header_html). They follow the legacy hand kind,
// not equipment slots, so a carried shield or consumable is the item hand.
// A nil hand is empty.
type HeldItems struct {
	Weapon *HeldItem `json:"weapon"`
	Armor  *HeldItem `json:"armor"`
	Item   *HeldItem `json:"item"`
}

// Held reads only char's inventory; callers pass the authenticated owner.
func (s Inspector) Held(ctx context.Context, char corecharacter.Character) (HeldItems, error) {
	inv, err := s.Inventory.FindByCharacterID(ctx, char.ID)
	if err != nil {
		return HeldItems{}, err
	}
	var held HeldItems
	hands := [...]**HeldItem{1: &held.Weapon, 2: &held.Armor, 3: &held.Item}
	customNames := [...]string{1: char.WeaponCustomName, 2: char.ArmorCustomName, 3: ""}
	for _, inst := range inv.Items {
		kind := coreitem.LegacyHandKindByID(inst.DefinitionID)
		// Hand writers keep one row per kind; the first wins if that ever breaks.
		if hand := hands[kind]; *hand == nil {
			*hand = &HeldItem{EquippedItemInfo: s.itemInfo(inst, customNames[kind]), Quantity: inst.Quantity}
		}
	}
	return held, nil
}
