package character

import (
	"context"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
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
	return s.heldFrom(char, inv), nil
}

func (s Inspector) heldFrom(char corecharacter.Character, inv coreinventory.Inventory) HeldItems {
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
	return held
}

// StatusHeader is the owner's status header (lib/system.cgi header_html): the
// carried hands and the stored attack, defense and agility adjusted by the
// @weas/@arms table attack, defense and weight of the weapon and armor hands.
type StatusHeader struct {
	Held    HeldItems
	Attack  int
	Defense int
	Agility int
}

// StatusHeader reads the hands once. Variable table entries are rolled per call,
// as legacy evaluates @weas/@arms per request; the roll is display-only.
func (s Inspector) StatusHeader(ctx context.Context, char corecharacter.Character) (StatusHeader, error) {
	held, err := s.Held(ctx, char)
	if err != nil {
		return StatusHeader{}, err
	}
	return NewStatusHeader(char, held, s.RNG), nil
}

// NewStatusHeader projects the header from known hands; nil hands are empty.
func NewStatusHeader(char corecharacter.Character, held HeldItems, rng random.Generator) StatusHeader {
	h := StatusHeader{Held: held, Attack: char.Stats.Attack, Defense: char.Stats.Defense, Agility: char.Stats.Agility}
	if held.Weapon != nil {
		// The table attack excludes the battle-only _weapon_revision.
		_, weight, attack := coreitem.CalculateWeaponStatsAndTable(held.Weapon.DefinitionID, char, rng, false)
		h.Attack += attack
		h.Agility -= weight
	}
	if held.Armor != nil {
		defense, weight := coreitem.CalculateArmorStats(held.Armor.DefinitionID, char, rng)
		h.Defense += defense
		h.Agility -= weight
	}
	h.Agility = max(h.Agility, 0)
	return h
}
