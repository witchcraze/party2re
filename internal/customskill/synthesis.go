package customskill

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/validation"
)

func (s *Service) GetCustomSkill(ctx context.Context, characterID string) (*CustomSkill, error) {
	return s.repo.FindCustomSkill(ctx, characterID)
}

// GetEquippedGems returns the character's non-empty custom-skill gems with their
// catalog names, failing if any equipped gem cannot be resolved.
func (s *Service) GetEquippedGems(ctx context.Context, characterID string) ([]ResolvedGem, error) {
	skill, err := s.repo.FindCustomSkill(ctx, characterID)
	if err != nil || skill == nil {
		return nil, err
	}
	var resolved []ResolvedGem
	for _, gemID := range skill.Gems {
		if gemID == "" {
			continue
		}
		if s.gems == nil {
			return nil, ErrGemDependencies
		}
		def, ok := s.gems.FindGemByID(gemID)
		if !ok {
			return nil, fmt.Errorf("%w: %q", ErrGemNotFound, gemID)
		}
		resolved = append(resolved, ResolvedGem{ID: gemID, Name: def.Name})
	}
	return resolved, nil
}

// ResolveChoosableGems aggregates and resolves the gems SetCustomSkill accepts
// next (the gem box and the set skill's gems, which return to it first),
// failing if any gem ID cannot be resolved from the catalog.
func (s *Service) ResolveChoosableGems(box gemstore.GemBox, set *CustomSkill) ([]ChoosableGem, error) {
	ids := choosableGemIDs(box, set)
	if len(ids) == 0 {
		return nil, nil
	}
	if s.gems == nil {
		return nil, ErrGemDependencies
	}
	gems := make([]ChoosableGem, 0, len(ids))
	for _, id := range ids {
		if i := slices.IndexFunc(gems, func(g ChoosableGem) bool { return g.DefinitionID == id }); i >= 0 {
			gems[i].Quantity++
			continue
		}
		def, ok := s.gems.FindGemByID(id)
		if !ok {
			return nil, fmt.Errorf("%w: %q", ErrGemNotFound, id)
		}
		gems = append(gems, ChoosableGem{
			DefinitionID: id,
			Name:         def.Name,
			Quantity:     1,
			SlotCost:     def.SlotCost,
			MPCost:       def.MPCost,
		})
	}
	return gems, nil
}

func choosableGemIDs(box gemstore.GemBox, set *CustomSkill) []string {
	var ids []string
	for _, gem := range box.Items {
		ids = append(ids, gem.DefinitionID)
	}
	if set != nil {
		for _, id := range set.Gems {
			if id != "" {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func (s *Service) SetCustomSkill(ctx context.Context, characterID, name, comment string, gems [3]string) (*CustomSkill, error) {
	if strings.TrimSpace(characterID) == "" {
		return nil, ErrCharacterNotFound
	}
	name = validation.StripLegacyText(name)
	comment = validation.StripLegacyText(comment)
	if err := validateText(name, true); err != nil {
		return nil, err
	}
	if err := validateText(comment, false); err != nil {
		return nil, err
	}
	if s.gems == nil || s.gemBox == nil {
		return nil, ErrGemDependencies
	}
	var result *CustomSkill
	run := func(txCtx context.Context) error {
		char, err := s.charRepo.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}
		expectedCap := gemstore.CalculateGemBoxCapacity(char.JobLevel)
		box, err := s.gemBox.FindByCharacterIDForUpdate(txCtx, characterID)
		if errors.Is(err, gemstore.ErrGemBoxNotFound) {
			box = gemstore.GemBox{
				CharacterID: characterID,
				Capacity:    expectedCap,
				Items:       []coreitem.Instance{},
			}
		} else if err != nil {
			return err
		}
		box.Capacity = expectedCap

		var slotTotal, cmpTotal int
		required := make(map[string]int)
		for _, gemID := range gems {
			if gemID == "" {
				continue
			}
			gem, found := s.gems.FindGemByID(gemID)
			if !found {
				return ErrGemNotFound
			}
			slotTotal += gem.SlotCost
			cmpTotal += gem.MPCost
			required[gemID]++
			if slotTotal > 3 {
				return ErrTooManyGemSlots
			}
		}

		previous, err := s.repo.FindCustomSkill(txCtx, characterID)
		if err != nil {
			return err
		}
		// Returned gems bypass GemBox deposit capacity so a post-job-change capacity drop cannot lock out skill edits.
		if previous != nil {
			for _, oldGem := range previous.Gems {
				if oldGem == "" {
					continue
				}
				instance, createErr := coreitem.NewInstance(oldGem, 1)
				if createErr != nil {
					return createErr
				}
				box.Items = append(box.Items, instance)
			}
		}

		for gemID, count := range required {
			owned := 0
			for _, item := range box.Items {
				if item.DefinitionID == gemID {
					owned++
				}
			}
			if owned < count {
				return ErrGemNotOwned
			}
		}

		for _, gemID := range gems {
			if gemID == "" {
				continue
			}
			if _, err := box.RemoveItem(gemID); err != nil {
				return ErrGemNotOwned
			}
		}

		if err := s.gemBox.Save(txCtx, box); err != nil {
			return err
		}

		result = &CustomSkill{
			CharacterID: characterID,
			Name:        name,
			Comment:     comment,
			CMP:         cmpTotal,
			Gems:        gems,
			UpdatedAt:   time.Now().UTC(),
		}
		return s.repo.SaveCustomSkill(txCtx, *result)
	}
	if s.txProvider != nil {
		if err := s.txProvider.RunInTx(ctx, run); err != nil {
			return nil, err
		}
	} else if err := run(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

// reservedNames is the original's whole list (custom_skill.cgi:18). It leaves out
// other run commands such as まえ: a custom skill with such a name is accepted but
// hidden while the command is listed (_skill.cgi:290).
var reservedNames = []string{"こうげき", "ぼうぎょ", "てんしょん", "ささやき", "にげる", "すくしょ", "すすむ"}

func validateText(value string, name bool) error {
	value = validation.StripLegacyText(value)
	if utf8.RuneCountInString(value) > 60 || strings.ContainsAny(value, validation.TagChars) {
		if name {
			return ErrInvalidSkillName
		}
		return ErrInvalidSkillComment
	}
	if name {
		if value == "" || validation.ContainsWhitespace(value) {
			return ErrInvalidSkillName
		}
		if slices.Contains(reservedNames, value) {
			return ErrInvalidSkillName
		}
	}
	if err := validation.CheckText(value); err != nil {
		if name {
			return ErrInvalidSkillName
		}
		return ErrInvalidSkillComment
	}
	return nil
}
