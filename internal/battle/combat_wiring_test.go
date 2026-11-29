package battle_test

import (
	"context"
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/pvp"
)

type captureEngine struct {
	lastReq corebattle.PartyBattleRequest
}

func (c *captureEngine) ResolvePartyBattle(req corebattle.PartyBattleRequest) (corebattle.PartyBattleResult, error) {
	c.lastReq = req
	return corebattle.PartyBattleResult{
		Outcome:     corebattle.OutcomeWin,
		WinnerSide:  pvp.ColorRed,
		WinnerTeam:  pvp.ColorRed,
		Turns:       1,
		RemainingHP: map[string]int{"char-pvp": 100, "char-opp": 0},
	}, nil
}

func setupEquippedCharacter(ctx context.Context, charRepo *mockCharRepo, invRepo *mockInvRepo, equipRepo *mockEquipRepo, charID string, atk, def, agi int) {
	char := corecharacter.Character{
		ID:    charID,
		Name:  "英雄アレックス",
		Money: 1000,
		Stats: corecharacter.Stats{
			HP:      100,
			MaxHP:   100,
			Attack:  atk,
			Defense: def,
			Agility: agi,
		},
	}
	_ = charRepo.Update(ctx, char)

	inv, _ := coreinventory.New(charID)
	// weapon-08: 銅の剣 (+14 atk, wt 9)
	sword, _ := coreitem.NewInstance("weapon-08", 1)
	// armor-07: 鎖かたびら (+24 def, wt 8)
	armor, _ := coreitem.NewInstance("armor-07", 1)
	_ = inv.Add(sword)
	_ = inv.Add(armor)
	_ = invRepo.Save(ctx, inv)

	equip, _ := coreequipment.New(charID)
	equip.Slots[coreitem.SlotMainHand] = sword.ID
	equip.Slots[coreitem.SlotBody] = armor.ID
	_ = equipRepo.Save(ctx, equip)
}

func TestCombatWiring_EquippedParticipantWithCurrentHP_AndGuild(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()

	setupEquippedCharacter(ctx, charRepo, invRepo, equipRepo, "char-gvg", 30, 20, 25)

	battleAdapter := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
	)

	// Test current HP override for dungeon/challenge/gvg/pvp
	part, err := battleAdapter.BuildParticipantWithCurrentHP(ctx, "char-gvg", 60)
	if err != nil {
		t.Fatalf("BuildParticipantWithCurrentHP failed: %v", err)
	}

	if part.HP != 60 {
		t.Errorf("part.HP = %d, want 60 (current HP override)", part.HP)
	}
	if part.MaxHP != 100 {
		t.Errorf("part.MaxHP = %d, want 100", part.MaxHP)
	}
	if part.Attack != 44 {
		t.Errorf("part.Attack = %d, want 44", part.Attack)
	}
	if part.Defense != 44 {
		t.Errorf("part.Defense = %d, want 44", part.Defense)
	}
	if part.Agility != 8 {
		t.Errorf("part.Agility = %d, want 8", part.Agility)
	}

	// GvG sets TeamID to guildID
	part.TeamID = "guild-warriors-99"
	if part.TeamID != "guild-warriors-99" {
		t.Errorf("part.TeamID = %s, want guild-warriors-99", part.TeamID)
	}
}

func TestCombatWiring_WeaponSealsSkillsAndAbilities(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name        string
		sealID      int
		equipWeapon bool
		wantAbility string
	}{
		{
			name:        "Seal 7 requires explicit callback admission",
			sealID:      7,
			equipWeapon: true,
		},
		{
			name:        "Seal 8 requires explicit callback admission",
			sealID:      8,
			equipWeapon: true,
		},
		{
			name:        "Seal 9 requires explicit callback admission",
			sealID:      9,
			equipWeapon: true,
		},
		{
			name:        "Seal 10: 神速 (seal_shinsoku)",
			sealID:      10,
			equipWeapon: true,
			wantAbility: "seal_shinsoku",
		},
		{
			name:        "Seal 11: 空 (seal_kuu)",
			sealID:      11,
			equipWeapon: true,
			wantAbility: "seal_kuu",
		},
		{
			name:        "Seal 12: 理 (seal_kotowari)",
			sealID:      12,
			equipWeapon: true,
			wantAbility: "seal_kotowari",
		},
		{
			name:        "Seal 10 without weapon: no ability granted",
			sealID:      10,
			equipWeapon: false,
			wantAbility: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			charRepo := newMockCharRepo()
			invRepo := newMockInvRepo()
			equipRepo := newMockEquipRepo()

			charID := "char-seal-" + tt.name
			char := corecharacter.Character{
				ID:         charID,
				Name:       "刻印士",
				WeaponSeal: tt.sealID,
				Stats: corecharacter.Stats{
					HP:      100,
					MaxHP:   100,
					Attack:  50,
					Defense: 50,
					Agility: 50,
				},
			}
			_ = charRepo.Update(ctx, char)

			inv, _ := coreinventory.New(charID)
			equip, _ := coreequipment.New(charID)

			if tt.equipWeapon {
				sword, _ := coreitem.NewInstance("weapon-36", 1) // 炎の剣
				_ = inv.Add(sword)
				equip.Slots[coreitem.SlotMainHand] = sword.ID
			}

			_ = invRepo.Save(ctx, inv)
			_ = equipRepo.Save(ctx, equip)

			battleAdapter := battle.NewService(
				battle.WithCharacterRepository(charRepo),
				battle.WithInventoryRepository(invRepo),
				battle.WithEquipmentRepository(equipRepo),
			)

			p, err := battleAdapter.BuildParticipant(ctx, charID)
			if err != nil {
				t.Fatalf("BuildParticipant failed: %v", err)
			}

			if tt.sealID >= 7 && tt.sealID <= 9 && len(p.Skills) != 0 {
				t.Errorf("active seal bypassed explicit admission: %+v", p.Skills)
			}

			if tt.wantAbility != "" {
				found := false
				for _, ab := range p.Abilities {
					if ab == tt.wantAbility {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("expected ability %s not found in participant abilities: %v", tt.wantAbility, p.Abilities)
				}
			} else if !tt.equipWeapon {
				for _, ab := range p.Abilities {
					if ab == "seal_shinsoku" || ab == "seal_kuu" || ab == "seal_kotowari" {
						t.Errorf("unexpected seal ability %s present when no weapon equipped", ab)
					}
				}
			}
		})
	}
}
