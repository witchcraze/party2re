package home

import (
	"context"
	"fmt"
	"slices"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/economy"
)

// CostumeApplier applies active costume state for a character.
type CostumeApplier interface {
	// ApplyCostume stores the costume and returns an undo that restores the
	// previous one only while this costume is still current.
	ApplyCostume(ctx context.Context, characterID, icon string) (func(context.Context) error, error)
}

// SetCostumeApplier registers a cross-domain costume application hook.
func (s *Service) SetCostumeApplier(a CostumeApplier) {
	s.costumeApplier = a
}

// Items whose appearance is drawn on each use.
const (
	transformStaffID  = "item-043" // a monster
	transformScrollID = "item-141" // a character
)

// drawnLooks are the numbers each item draws from. The original has no picture
// for some of them and shows one fixed look instead (_data.cgi:789–796,1572–1577);
// which numbers those are never depends on the installed packs.
var drawnLooks = map[string]struct {
	effect    HomeItemEffect
	prefix    string
	highest   int
	undrawn   []int
	otherwise string
}{
	transformStaffID: {HomeItemEffectMonsterForm, "mon", 108, []int{
		5, 7, 9, 14, 16, 17, 18, 19, 23, 24, 28, 29, 33, 34, 37, 42, 45, 48, 49, 51, 53, 55, 57, 62, 67, 69,
		73, 76, 79, 82, 85, 86, 87, 88, 89, 93, 94, 95, 96, 97, 98, 99, 104,
	}, "chr_038"},
	transformScrollID: {HomeItemEffectTransformScroll, "chr", 40, []int{39, 40}, "chr_098"},
}

func (s *Service) applyCostumeConsumable(ctx context.Context, char *corecharacter.Character, def item.Definition) (HomeItemOutcome, error) {
	effect, icon := HomeItemEffectCostume, def.Appearance
	if looks, drawn := drawnLooks[def.ID]; drawn {
		no := s.randomInt(looks.highest) + 1
		effect, icon = looks.effect, fmt.Sprintf("%s_%03d", looks.prefix, no)
		if slices.Contains(looks.undrawn, no) {
			icon = looks.otherwise
		}
	} else if def.FemaleAppearance != "" && char.Gender == corecharacter.GenderFemale {
		icon = def.FemaleAppearance
	}
	if err := s.wearAppearance(ctx, char.ID, icon); err != nil {
		return HomeItemOutcome{}, err
	}
	return HomeItemOutcome{Effect: effect}, nil
}

func (s *Service) wearAppearance(ctx context.Context, characterID, icon string) error {
	undo, err := s.costumeApplier.ApplyCostume(ctx, characterID, icon)
	if err != nil {
		return err
	}
	economy.OnRollback(ctx, undo)
	return nil
}
