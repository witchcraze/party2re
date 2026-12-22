package collection

import (
	"context"
	"fmt"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

type CompletionKind string

const (
	CompletionMonsterBook CompletionKind = "monster_book"
	CompletionWeapon      CompletionKind = "weapon"
	CompletionArmor       CompletionKind = "armor"
	CompletionItem        CompletionKind = "item"
)

// completeMilestone executes the atomic completion induction boundary for a collection category.
// The Hall of Fame induction (LegendInductor) is a mandatory persistent milestone and must succeed
// before marking completion. If legend induction fails, completion is not finalized and the error
// is returned to the caller so the failure is never masked as success.
// The trajectory entry and news are written only when newly completed.
func (s *Service) completeMilestone(ctx context.Context, characterID string, kind CompletionKind, legendCategory, formatMsg string) error {
	s.milestoneMu.Lock()
	defer s.milestoneMu.Unlock()

	completed, err := s.repo.IsCompleted(ctx, characterID, kind)
	if err != nil {
		return fmt.Errorf("check %s completion: %w", kind, err)
	}
	if completed {
		return nil
	}
	if s.legend != nil {
		if err := s.legend.RecordLegend(ctx, legendCategory, characterID); err != nil {
			return fmt.Errorf("record legend for %s (%s): %w", kind, legendCategory, err)
		}
	}
	newlyCompleted, err := s.repo.MarkCompleted(ctx, characterID, kind)
	if err != nil {
		return fmt.Errorf("mark %s completed: %w", kind, err)
	}
	if newlyCompleted {
		if err := s.memories.Record(ctx, characterID, corecharacter.MemoryCompletion, completionMemories[kind]); err != nil {
			return fmt.Errorf("record %s memory: %w", kind, err)
		}
	}
	if newlyCompleted && s.newsPub != nil {
		char, err := s.charRepo.FindByID(ctx, characterID)
		if err != nil {
			return fmt.Errorf("find character for %s news: %w", kind, err)
		}
		if err := s.newsPub.PublishNews(ctx, "collection", fmt.Sprintf(formatMsg, char.Name)); err != nil {
			return fmt.Errorf("publish %s news: %w", kind, err)
		}
	}
	return nil
}

// completionMemories are the legacy trajectory lines per completion kind.
var completionMemories = map[CompletionKind]string{
	CompletionMonsterBook: "MonsterBook Complete!!",
	CompletionWeapon:      "Weapon Complete!!",
	CompletionArmor:       "Armor Complete!!",
	CompletionItem:        "Item Complete!!",
}

func (s *Service) checkMonsterBookCompletion(ctx context.Context, characterID string) error {
	if s.totalMonsters <= 0 {
		return nil
	}
	count, err := s.repo.GetMonsterBookCount(ctx, characterID)
	if err != nil {
		return err
	}
	if count < s.totalMonsters {
		return nil
	}
	return s.completeMilestone(ctx, characterID, CompletionMonsterBook, "comp_mon", "%sのモンスターブックに全種類がそろいました。")
}

func (s *Service) checkWeaponCollectionCompletion(ctx context.Context, characterID string) error {
	if s.totalWeapons <= 0 {
		return nil
	}
	_, progress, err := s.GetWeaponCollection(ctx, characterID)
	if err != nil {
		return err
	}
	if !progress.IsCompleted {
		return nil
	}
	return s.completeMilestone(ctx, characterID, CompletionWeapon, "comp_wea", "%sの武器図鑑に全種類がそろいました。")
}

func (s *Service) checkArmorCollectionCompletion(ctx context.Context, characterID string) error {
	if s.totalArmors <= 0 {
		return nil
	}
	_, progress, err := s.GetArmorCollection(ctx, characterID)
	if err != nil {
		return err
	}
	if !progress.IsCompleted {
		return nil
	}
	return s.completeMilestone(ctx, characterID, CompletionArmor, "comp_arm", "%sの防具図鑑に全種類がそろいました。")
}

func (s *Service) checkItemCollectionCompletion(ctx context.Context, characterID string) error {
	if s.totalItems <= 0 {
		return nil
	}
	_, progress, err := s.GetItemCollection(ctx, characterID, "item")
	if err != nil {
		return err
	}
	if !progress.IsCompleted {
		return nil
	}
	return s.completeMilestone(ctx, characterID, CompletionItem, "comp_ite", "%sのアイテム図鑑に全種類がそろいました。")
}

// RecoverMissingLegends inspects all 4 collection milestone completions for a character and re-inducts
// any missing Hall of Fame records idempotently. This serves as the recovery procedure for existing completed
// records that lost Hall of Fame induction due to prior persistence failures.
func (s *Service) RecoverMissingLegends(ctx context.Context, characterID string) error {
	if characterID == "" {
		return ErrInvalidCharacterID
	}
	if s.legend == nil {
		return nil
	}
	milestones := []struct {
		kind     CompletionKind
		category string
	}{
		{CompletionMonsterBook, "comp_mon"},
		{CompletionWeapon, "comp_wea"},
		{CompletionArmor, "comp_arm"},
		{CompletionItem, "comp_ite"},
	}
	for _, m := range milestones {
		completed, err := s.repo.IsCompleted(ctx, characterID, m.kind)
		if err != nil {
			return fmt.Errorf("check %s completion: %w", m.kind, err)
		}
		if completed {
			if err := s.legend.RecordLegend(ctx, m.category, characterID); err != nil {
				return fmt.Errorf("recover legend for %s (%s): %w", m.kind, m.category, err)
			}
		}
	}
	return nil
}
