package battle_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/skill"
	"github.com/witchcraze/party2re/internal/customskill"
)

func TestBuilderNativeAdmission(t *testing.T) {
	char := corecharacter.Character{ID: "a", SP: 100, Stats: corecharacter.Stats{HP: 100, MaxHP: 100, MP: 20, Attack: 10}}
	// Synthetic native fixtures certify only the simple operations exercised here,
	// not the similarly named legacy catalog effects.
	native := skill.BattleDefinitions{
		JobSkills: map[string]corebattle.ActionSkill{
			"supported": {Kind: corebattle.ActionKindAttack, Power: 20, TargetScope: corebattle.TargetScopeSingleEnemy},
			"unknown":   {Kind: "unknown"},
			"random":    {Kind: "random"},
		},
		Gems: map[string]corebattle.GemEffect{
			"field":     {Kind: "field", Element: corebattle.ElementFire, Duration: 3},
			"attack":    {Kind: corebattle.ActionKindAttack, Power: 20, Element: corebattle.ElementFire},
			"unknown":   {Kind: "unknown"},
			"random":    {Kind: "random"},
			"delegated": {Kind: "delegated"},
		},
	}
	jobs := []skill.Definition{
		{ID: "supported", Name: "Strike", MPCost: 5},
		{ID: "unknown", Effect: corebattle.Effect{Kind: "unknown"}},
		{ID: "random", Effect: corebattle.Effect{Kind: "random"}},
		{ID: "uncertified", Effect: corebattle.Effect{Kind: "attack", Power: 20}},
	}
	for _, tc := range []struct {
		name     string
		slots    [3]string
		accepted bool
	}{
		{"empty", [3]string{}, false},
		{"missing payload", [3]string{"missing"}, false},
		{"unknown", [3]string{"unknown"}, false},
		{"valid first unsupported second", [3]string{"attack", "unknown"}, false},
		{"absent random descendant", [3]string{"random"}, false},
		{"unsupported delegated descendant", [3]string{"delegated"}, false},
		{"ordered duplicates", [3]string{"field", "attack", "attack"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := &customskill.CustomSkill{Name: "Blend", CMP: 5, Gems: tc.slots}
			p, err := battle.BuildParticipantFromData(char, coreinventory.Inventory{}, coreequipment.Equipment{}, jobs, cs, native)
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Skills) != 1 || p.Skills[0].ID != "supported" {
				t.Fatalf("skills: %+v", p.Skills)
			}
			action, admissionErr := native.CustomAction("custom-skill-a", cs.Name, cs.Comment, cs.CMP, cs.Gems)
			if !tc.accepted {
				if len(p.CustomSkills) != 0 || !errors.Is(admissionErr, corebattle.ErrUnsupportedEffect) {
					t.Fatalf("discovery and admission disagree: %+v, %v", p.CustomSkills, admissionErr)
				}
				return
			}
			if admissionErr != nil || len(p.CustomSkills) != 1 || !reflect.DeepEqual(p.CustomSkills[0], action) {
				t.Fatalf("hydration: %+v, %v", p.CustomSkills, admissionErr)
			}
		})
	}
	p, err := battle.BuildParticipantFromData(char, coreinventory.Inventory{}, coreequipment.Equipment{}, jobs, &customskill.CustomSkill{Name: "Blend", Gems: [3]string{"attack"}}, skill.BattleDefinitions{})
	if err != nil || len(p.Skills) != 0 || len(p.CustomSkills) != 0 {
		t.Fatalf("uncertified defaults: %+v, %v", p, err)
	}
}
