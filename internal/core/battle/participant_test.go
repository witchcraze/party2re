package battle_test

import (
	"testing"

	"github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

func TestNewParticipant(t *testing.T) {
	p, err := battle.NewParticipant("hero-1", 100, 50, 30)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.ID != "hero-1" || p.HP != 100 || p.Attack != 50 || p.Defense != 30 {
		t.Errorf("unexpected participant: %#v", p)
	}

	_, err = battle.NewParticipant("", 100, 50, 30)
	if err == nil {
		t.Error("expected error for empty ID")
	}

	_, err = battle.NewParticipant("hero-1", 0, 50, 30)
	if err == nil {
		t.Error("expected error for 0 HP")
	}
}

func TestParticipantBuilder(t *testing.T) {
	char := corecharacter.Character{
		ID:   "char-builder",
		Name: "Bob",
		Stats: corecharacter.Stats{
			HP:      50,
			MaxHP:   100,
			MP:      12,
			MaxMP:   20,
			Attack:  30,
			Defense: 20,
			Agility: 15,
		},
	}

	p, err := battle.NewParticipantBuilder("").
		FromCharacter(char).
		WithName("Sir Bob").
		WithAttack(45).
		WithDefense(25).
		WithAgility(18).
		WithAbilities("touki_shield").
		WithItems("item-161").
		Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.ID != "char-builder" || p.Name != "Sir Bob" || p.HP != 50 || p.MaxHP != 100 || p.MP != 12 || p.MaxMP != 20 || p.Attack != 45 || p.Defense != 25 || p.Agility != 18 {
		t.Errorf("unexpected built participant: %#v", p)
	}
	if len(p.Abilities) != 1 || p.Abilities[0] != "touki_shield" || len(p.ItemDefinitionIDs) != 1 || p.ItemDefinitionIDs[0] != "item-161" {
		t.Errorf("unexpected abilities/items: %#v / %#v", p.Abilities, p.ItemDefinitionIDs)
	}

	// FromCharacter with HP <= 0 falls back to MaxHP.
	charFallen := corecharacter.Character{
		ID:   "fallen",
		Name: "Ghost",
		Stats: corecharacter.Stats{
			HP:      0,
			MaxHP:   90,
			Attack:  10,
			Defense: 5,
		},
	}
	pFallen, err := battle.NewParticipantBuilder("").FromCharacter(charFallen).Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pFallen.HP != 90 {
		t.Errorf("expected fallback to MaxHP 90, got %d", pFallen.HP)
	}

	// Build error: empty ID
	if _, err := battle.NewParticipantBuilder("   ").FromCharacter(corecharacter.Character{
		ID:    "   ",
		Stats: corecharacter.Stats{HP: 100, MaxHP: 100, Attack: 10, Defense: 5},
	}).Build(); err == nil {
		t.Error("expected error for empty ID in builder")
	}

	// Build error: HP = 0
	if _, err := battle.NewParticipantBuilder("valid").Build(); err == nil {
		t.Error("expected error for HP=0 in builder")
	}
}
