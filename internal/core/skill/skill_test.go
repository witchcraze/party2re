package skill

import (
	"errors"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

func TestSkillUseChecksConditionsConsumesMPAndReturnsBattleEffect(t *testing.T) {
	value, err := corecharacter.NewWithOptions("Alice", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	value.SP = 1 // SP must meet RequiredSP threshold
	value.Stats.MP = 5
	definition := Definition{
		ID: "power-strike", Name: "Power Strike", RequiredJobIDs: []string{"job-01"},
		RequiredSP: 1, MPCost: 3, Effect: corebattle.Effect{Kind: "damage", Power: 10},
	}

	effect, err := definition.Use(UseRequest{Character: &value})
	if err != nil {
		t.Fatal(err)
	}
	if effect.Kind != "damage" || effect.Power != 10 || value.Stats.MP != 2 {
		t.Fatalf("Use() effect = %#v, character = %#v", effect, value)
	}
}

func TestSkillRejectsUnavailableConditionsAndInsufficientMP(t *testing.T) {
	value, _ := corecharacter.NewWithOptions("Alice", "job-01", "m", nil)
	// RequiredSP = 5; character SP = 0 → ErrUnavailable (wrong job first)
	definition := Definition{
		ID: "locked", Name: "Locked Skill", RequiredJobIDs: []string{"vanguard"},
		RequiredSP: 5, MPCost: 2, Effect: corebattle.Effect{Kind: "damage", Power: 1},
	}
	if err := definition.CanUse(UseRequest{Character: &value}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("wrong job/SP error = %v", err)
	}
	value.JobID = "vanguard"
	value.SP = 5 // meet RequiredSP
	value.Stats.MP = 1
	if err := definition.CanUse(UseRequest{Character: &value}); !errors.Is(err, ErrInsufficientMP) {
		t.Fatalf("insufficient MP error = %v", err)
	}
}

func TestSkillRequiresOwnedItemWhenConfigured(t *testing.T) {
	value, _ := corecharacter.NewWithOptions("Alice", "job-01", "m", nil)
	value.SP = 1 // meet RequiredSP = 1
	definition := Definition{
		ID: "item-skill", Name: "Item Skill", RequiredSP: 1, MPCost: 0,
		Effect: corebattle.Effect{Kind: "heal", Power: 5},
	}
	if err := definition.CanUse(UseRequest{
		Character:      &value,
		RequiredItemID: "focus-item",
		HasItem:        func(string) bool { return false },
	}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing item error = %v", err)
	}
}

func TestSkillCanUseAndUseNilCharacter(t *testing.T) {
	definition := Definition{ID: "heal", Name: "Heal", RequiredSP: 1, MPCost: 1, Effect: corebattle.Effect{Kind: "heal", Power: 5}}
	if err := definition.CanUse(UseRequest{Character: nil}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("CanUse(nil character) error = %v, want %v", err, ErrUnavailable)
	}
	if _, err := definition.Use(UseRequest{Character: nil}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Use(nil character) error = %v, want %v", err, ErrUnavailable)
	}
}

func TestSkillUseInsufficientMPLeavesMPUnchanged(t *testing.T) {
	value, err := corecharacter.NewWithOptions("Alice", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	value.SP = 1 // meet RequiredSP = 1
	value.Stats.MP = 2
	definition := Definition{ID: "heavy-strike", Name: "Heavy Strike", RequiredSP: 1, MPCost: 5, Effect: corebattle.Effect{Kind: "damage", Power: 20}}
	if _, err := definition.Use(UseRequest{Character: &value}); !errors.Is(err, ErrInsufficientMP) {
		t.Fatalf("Use(insufficient MP) error = %v, want %v", err, ErrInsufficientMP)
	}
	if value.Stats.MP != 2 {
		t.Fatalf("MP modified on failed Use: %d, want 2", value.Stats.MP)
	}
}
