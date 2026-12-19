package runhost

import (
	"reflect"
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/skill"
)

func TestNarrateLearnedSkipsExtendedSkills(t *testing.T) {
	var defs skill.BattleDefinitions
	defs.RegisterPlayerCallbacks(skill.PlayerCallbackContexts{}, 1)

	for _, tc := range []struct {
		name  string
		items []string
		want  bool
	}{
		{name: "without extension item", items: nil, want: false},
		{name: "with warrior extension item", items: []string{"item-181"}, want: true},
		{name: "with universal extension amulet", items: []string{"item-158"}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := corebattle.LifetimeState{
				Actors: []corebattle.LifetimeActor{{
					Participant: corebattle.Participant{
						ID:                "hero",
						TeamID:            "party",
						MP:                100,
						ItemDefinitionIDs: tc.items,
					},
					Jobs: corebattle.BattleJobs{JobID: "job-01", SP: 80},
				}},
			}
			su := &combatSetup{
				defs:     defs,
				callback: corebattle.CallbackContext{TargetContext: corebattle.TargetContext{ActorID: "hero", PartyIDs: []string{"hero"}}},
			}

			su.narrateLearned(&state, &corecharacter.Character{ID: "hero", JobID: "job-01", SP: 80})

			wantNarration := []corebattle.Narration{{Kind: corebattle.NarrateSkillLearned, Actor: "hero", Name: "まじんぎり"}}
			if got := state.TakeNarration(); !reflect.DeepEqual(got, wantNarration) {
				t.Fatalf("TakeNarration() = %+v, want %+v", got, wantNarration)
			}

			entries, err := jobEntries(su.defs, &state, &su.callback, &state.Actors[0], "job-01", false)
			if err != nil {
				t.Fatalf("jobEntries() error = %v", err)
			}
			hasExtended := slices.ContainsFunc(entries, func(b corebattle.CallbackBinding) bool {
				return b.ID == "job-1-entry-6"
			})
			if hasExtended != tc.want {
				t.Fatalf("jobEntries contains job-1-entry-6 = %v, want %v", hasExtended, tc.want)
			}
		})
	}

	t.Run("job-73 skips extended and gear entries", func(t *testing.T) {
		state := corebattle.LifetimeState{
			Actors: []corebattle.LifetimeActor{{
				Participant: corebattle.Participant{
					ID:                "hero",
					TeamID:            "party",
					Attack:            1,
					MP:                10,
					ItemDefinitionIDs: []string{"item-158"},
				},
				Jobs: corebattle.BattleJobs{JobID: "job-73", SP: 80},
			}},
		}
		su := &combatSetup{
			defs:     defs,
			callback: corebattle.CallbackContext{TargetContext: corebattle.TargetContext{ActorID: "hero", PartyIDs: []string{"hero"}}},
		}

		su.narrateLearned(&state, &corecharacter.Character{ID: "hero", JobID: "job-73", SP: 80})

		wantNarration := []corebattle.Narration{{Kind: corebattle.NarrateSkillLearned, Actor: "hero", Name: "まじんぎり"}}
		if got := state.TakeNarration(); !reflect.DeepEqual(got, wantNarration) {
			t.Fatalf("TakeNarration() = %+v, want %+v", got, wantNarration)
		}
	})
}
