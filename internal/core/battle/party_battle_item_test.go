package battle_test

import (
	"errors"
	"fmt"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/item"
)

func TestValidateItemAction(t *testing.T) {
	tests := []struct {
		name    string
		cat     item.UsageCategory
		wantErr error
	}{
		{
			name:    "Category 1 CombatOnly allowed",
			cat:     item.UsageCategoryCombatOnly,
			wantErr: nil,
		},
		{
			name:    "Category 0 None rejected",
			cat:     item.UsageCategoryNone,
			wantErr: corebattle.ErrCannotUseInCombat,
		},
		{
			name:    "Category 2 Anytime (seeds, medals) rejected",
			cat:     item.UsageCategoryAnytime,
			wantErr: corebattle.ErrCannotUseInCombat,
		},
		{
			name:    "Category 3 CombatPassive (shields, charms) rejected",
			cat:     item.UsageCategoryCombatPassive,
			wantErr: corebattle.ErrCannotUseInCombat,
		},
		{
			name:    "Category 4 DepotAfterAction rejected",
			cat:     item.UsageCategoryDepotAfterAction,
			wantErr: corebattle.ErrCannotUseInCombat,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			act := corebattle.ActionItem{
				ID:            "test-item",
				Name:          "テストアイテム",
				UsageCategory: tt.cat,
				Kind:          corebattle.ActionKindHeal,
				Power:         30,
			}
			err := corebattle.ValidateItemAction(act)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ValidateItemAction() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestParticipantRejectsNonCombatItems(t *testing.T) {
	// Attempt to build a participant with a seed (Category 2)
	badItem := corebattle.ActionItem{
		ID:            "item-060",
		Name:          "力の種",
		UsageCategory: item.UsageCategoryAnytime,
		Kind:          corebattle.ActionKindBuff,
		Power:         2,
	}

	builder := corebattle.NewParticipantBuilder("hero").
		WithStats(50, 10, 5).
		WithActionItems(badItem)

	_, err := builder.Build()
	if !errors.Is(err, corebattle.ErrCannotUseInCombat) {
		t.Fatalf("expected ErrCannotUseInCombat during Build(), got %v", err)
	}
}

func TestAll269ItemsBattleActionMatrix(t *testing.T) {
	catalog, err := item.InitialCatalog()
	if err != nil {
		t.Fatalf("InitialCatalog failed: %v", err)
	}

	combatAllowed := 0
	combatRejected := 0

	for _, ref := range item.LegacyItemCatalog {
		if ref.No == 0 {
			continue
		}
		itemID := fmt.Sprintf("item-%03d", ref.No)
		def, err := catalog.FindByID(itemID)
		if err != nil {
			t.Fatalf("[%s] item not found: %v", itemID, err)
		}

		act := corebattle.ActionItem{
			ID:            def.ID,
			Name:          def.Name,
			UsageCategory: def.UsageCategory,
			Kind:          corebattle.ActionKindHeal,
			Power:         10,
		}

		err = corebattle.ValidateItemAction(act)
		if def.UsageCategory == item.UsageCategoryCombatOnly {
			if err != nil {
				t.Errorf("[%s: %s] expected ValidateItemAction to succeed for Category 1, got %v", itemID, def.Name, err)
			}
			combatAllowed++
		} else {
			if !errors.Is(err, corebattle.ErrCannotUseInCombat) {
				t.Errorf("[%s: %s] expected ErrCannotUseInCombat for Category %v, got %v", itemID, def.Name, def.UsageCategory, err)
			}
			combatRejected++
		}
	}

	if combatAllowed != 53 {
		t.Errorf("combatAllowed = %d, want 53", combatAllowed)
	}
	if combatRejected != 215 {
		t.Errorf("combatRejected = %d, want 215", combatRejected)
	}
}
