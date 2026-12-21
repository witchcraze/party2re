package home

import (
	"context"
	"fmt"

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

// transformScrollID is legacy item 141, whose appearance is drawn on each use.
const transformScrollID = "item-141"

func (s *Service) applyCostumeConsumable(ctx context.Context, char *corecharacter.Character, def item.Definition) (HomeItemOutcome, error) {
	effect, icon := HomeItemEffectCostume, def.Appearance
	switch {
	case def.ID == transformScrollID:
		effect, icon = HomeItemEffectTransformScroll, fmt.Sprintf("chr_%03d", s.randomInt(40)+1)
	case def.FemaleAppearance != "" && char.Gender == corecharacter.GenderFemale:
		icon = def.FemaleAppearance
	}
	if err := s.wearAppearance(ctx, char.ID, icon); err != nil {
		return HomeItemOutcome{}, err
	}
	return HomeItemOutcome{Effect: effect}, nil
}

func (s *Service) wearAppearance(ctx context.Context, characterID, icon string) error {
	if s.costumeApplier == nil {
		return nil
	}
	undo, err := s.costumeApplier.ApplyCostume(ctx, characterID, icon)
	if err != nil {
		return err
	}
	economy.OnRollback(ctx, undo)
	return nil
}
