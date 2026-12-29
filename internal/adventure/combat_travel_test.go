package adventure

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
)

func travelFixture(t *testing.T) (*NormalRunService, *NormalRun, *ordinaryRNG, corebattle.EquipmentResetContext) {
	t.Helper()
	stages, err := InitialStageCatalog()
	if err != nil {
		t.Fatal(err)
	}
	monsters, err := InitialMonsterCatalog()
	if err != nil {
		t.Fatal(err)
	}
	stage, err := stages.FindByID("stage-00")
	if err != nil {
		t.Fatal(err)
	}
	party := ordinaryParty()
	for i := range party {
		party[i].Gear = &corebattle.BattleGearStats{}
	}
	r := &NormalRun{State: runhost.State{ID: "travel", Mode: "try", Admission: runhost.Admission{Speed: 3}, Round: 0, Roster: []string{"b", "a"}, LeaderID: "b", Battle: corebattle.LifetimeState{Actors: party}, LastActions: map[string]time.Time{}, Recipients: map[string]runhost.Recipient{"a": {Conditional: runhost.Earnings{Gold: 7}}}}, Stage: stage}
	rng := &ordinaryRNG{}
	s := &NormalRunService{cfg: NormalRunConfig{Common: runhost.Common{Characters: levelCharacters{}, RNG: rng, Blessings: runhosttest.Idle{}}, History: &repositoryStub{}, Stages: stages, Monsters: monsters}}
	frame := corebattle.EquipmentResetContext{TargetContext: corebattle.TargetContext{ActorID: "a", PartyIDs: []string{"a", "b"}, Command: "tool"}}
	return s, r, rng, frame
}

// travelKinds is each travel tool's own text (_data.cgi:1060–1130,1244–1640).
var travelKinds = map[string]corebattle.NarrationKind{
	"item-066": corebattle.NarrateTravelInto, "item-067": corebattle.NarrateTravelInvited, "item-068": corebattle.NarrateTravelReached,
	"item-069": corebattle.NarrateTravelInto, "item-070": corebattle.NarrateTravelReached, "item-071": corebattle.NarrateTravelSky,
	"item-083": corebattle.NarrateWingThrown, "item-104": corebattle.NarrateTravelInto, "item-107": corebattle.NarrateKeyRaised,
	"item-184": corebattle.NarrateTravelInto,
}

func TestCombatTravelCoordinatesAndNoEffect(t *testing.T) {
	for _, tc := range []struct {
		tool, stage string
		floor, want int
		input       combatTravelInput
	}{
		{"item-066", "stage-15", 0, 1, combatTravelInput{}},
		{"item-067", "stage-16", 11, 1, combatTravelInput{}},
		{"item-068", "stage-17", 3, 1, combatTravelInput{}},
		{"item-069", "stage-18", 3, 1, combatTravelInput{}},
		{"item-070", "stage-19", 3, 1, combatTravelInput{}},
		{"item-071", "stage-20", 3, 1, combatTravelInput{}},
		{"item-104", "stage-21", 3, 1, combatTravelInput{}},
		{"item-184", "stage-23", 3, 1, combatTravelInput{DestinationStageID: "stage-23"}},
		{"item-184", "stage-25", 3, 1, combatTravelInput{DestinationStageID: "stage-25"}},
		{"item-083", "stage-00", 0, 1, combatTravelInput{}},
		{"item-083", "stage-00", 8, 9, combatTravelInput{}},
		{"item-083", "stage-00", 9, 9, combatTravelInput{}},
		{"item-083", "stage-00", 10, 10, combatTravelInput{}},
		{"item-083", "stage-00", 11, 11, combatTravelInput{}},
		{"item-107", "stage-00", 0, 10, combatTravelInput{}},
		{"item-107", "stage-00", 10, 10, combatTravelInput{}},
	} {
		t.Run(fmt.Sprintf("%s/%d/%s", tc.tool, tc.floor, tc.stage), func(t *testing.T) {
			for _, enemies := range []bool{false, true} {
				s, r, rng, _ := travelFixture(t)
				r.Round, r.EXUnlocked, r.ClearPending = tc.floor, true, true
				r.Battle.Fields = corebattle.LifetimeFields{Temporary: "burn", Turns: 3, AntiTurns: 2}
				if tc.floor == TreasureRoomFloor {
					r.Boxes = []runhost.TreasureBox{{ID: "old-box", ItemID: "item-001"}}
				}
				r.Actor("a").Status = corebattle.StatusPoison
				r.Actor("a").Gear.WeaponID, r.Actor("a").Gear.ArmorID = "weapon-35", "armor-37"
				if enemies {
					r.Enemies = []string{"old"}
					r.Battle.Actors = append(r.Battle.Actors, corebattle.LifetimeActor{Participant: corebattle.Participant{ID: "old", HP: 4}, NPC: true})
				}
				before, _ := json.Marshal(r)
				if err := s.validateCombatTravel(r, "a", tc.tool, tc.input, nil); err != nil {
					t.Fatal(err)
				}
				after, _ := json.Marshal(r)
				if string(before) != string(after) || rng.calls != 0 {
					t.Fatal("preflight changed state or RNG")
				}
				result, err := s.applyCombatTravel(context.Background(), r, "a", tc.tool, tc.input, nil)
				if err != nil {
					t.Fatal(err)
				}

				var kinds []corebattle.NarrationKind
				for _, fact := range result.narration {
					kinds = append(kinds, fact.Kind)
				}
				want083 := tc.tool == "item-083" && tc.floor == tc.want
				if erased := slices.Contains(kinds, corebattle.NarrateErased); len(kinds) == 0 || kinds[0] != travelKinds[tc.tool] || erased != want083 {
					t.Fatal("wrong travel text", kinds)
				}
				wantStageID := ""
				if travelStage(tc.tool, tc.input) != "" {
					wantStageID = tc.stage
				}
				if r.Stage.ID != tc.stage || r.StageID != wantStageID || r.Round != tc.want || !result.Consume {
					t.Fatal(r.Stage.ID, r.StageID, r.Round, result)
				}
				// Only coordinates change, even with no effect, living enemies or floor0 nonleader use.
				var want NormalRun
				if err := json.Unmarshal(before, &want); err != nil {
					t.Fatal(err)
				}
				want.Stage, want.StageID, want.Round = r.Stage, wantStageID, tc.want
				got, _ := json.Marshal(r)
				expected, _ := json.Marshal(want)
				if string(got) != string(expected) || rng.calls != 0 {
					t.Fatal("coordinate tool changed other room facts")
				}
			}
		})
	}
}

func TestCombatTravelRejectsWithoutMutation(t *testing.T) {
	for _, tc := range []struct {
		tool   string
		input  combatTravelInput
		mutate func(*NormalRun)
	}{
		{"item-071", combatTravelInput{}, func(*NormalRun) {}},
		{"item-184", combatTravelInput{}, func(*NormalRun) {}},
		{"item-184", combatTravelInput{DestinationStageID: "stage-24"}, func(*NormalRun) {}},
		{"item-150", combatTravelInput{Floor: 0}, func(*NormalRun) {}},
		{"item-150", combatTravelInput{Floor: 11}, func(*NormalRun) {}},
		{"item-150", combatTravelInput{Floor: 1}, func(r *NormalRun) { r.Actor("b").Gear.AccessoryID = "unknown-accessory" }},
		{"item-150", combatTravelInput{Floor: 1}, func(r *NormalRun) {
			r.Actor("b").RosterDetached, r.Actor("b").RosterIdentity = true, "dismissed-helper"
		}},
		{"item-107", combatTravelInput{}, func(r *NormalRun) { r.Actor("a").HP = 0 }},
		{"item-999", combatTravelInput{}, func(*NormalRun) {}},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			s, r, rng, reset := travelFixture(t)
			tc.mutate(r)
			before, _ := json.Marshal(r)
			if _, err := s.applyCombatTravel(context.Background(), r, "a", tc.tool, tc.input, &reset); err == nil {
				t.Fatal("invalid travel accepted")
			}
			after, _ := json.Marshal(r)
			if string(before) != string(after) || rng.calls != 0 {
				t.Fatal("rejection mutated state/RNG")
			}
		})
	}
	for _, input := range []string{"", "0", "11", "-1", "1.5", "stage-23", "99999999999999999999"} {
		s, r, _, reset := travelFixture(t)
		value, ok := travelInput("item-150", input)
		if !ok {
			t.Fatal("item-150 not recognized as travel tool")
		}
		if err := s.validateCombatTravel(r, "a", "item-150", value, &reset); err == nil {
			t.Fatal("invalid typed input accepted", input)
		}
	}
}

// The listed destinations are exactly the ones the tools admit (_data.cgi:1614–1640,1765–1787).
func TestTravelInputsListAdmittedDestinations(t *testing.T) {
	var floors []runhost.InputChoice
	for floor := 1; floor <= 10; floor++ {
		floors = append(floors, runhost.InputChoice{Value: strconv.Itoa(floor)})
	}
	s, r, _, reset := travelFixture(t)
	var stages []runhost.InputChoice
	for _, id := range []string{"stage-23", "stage-25"} {
		stage, err := s.cfg.Stages.FindByID(id)
		if err != nil {
			t.Fatal(err)
		}
		stages = append(stages, runhost.InputChoice{Value: id, Name: stage.Name})
	}
	for tool, want := range map[string][]runhost.InputChoice{"item-150": floors, "item-184": stages, "item-066": nil, "item-168": nil} {
		got, err := s.travelInputs(r, "a", tool, &reset)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %+v err=%v, want %+v", tool, got, err, want)
		}
	}
	r.Actor("b").RosterDetached = true // Detached member blocks item-150 as a choice rule.
	if got, err := s.travelInputs(r, "a", "item-150", &reset); err != nil || len(got) != 0 {
		t.Errorf("detached member lists %+v err=%v", got, err)
	}
	r.Actor("b").RosterDetached = false
	r.Actor("b").Gear.AccessoryID = "unknown-accessory" // Corrupt accessory surfaces as an internal error.
	if _, err := s.travelInputs(r, "a", "item-150", &reset); err == nil {
		t.Errorf("unknown accessory did not return internal error")
	}
	r.Mode = "challenge"
	if got, err := s.travelInputs(r, "a", "item-184", &reset); err != nil || len(got) != 0 {
		t.Errorf("another room lists %+v err=%v", got, err)
	}
}

func TestCombatTravel150ReplacementAndReload(t *testing.T) {
	for _, state := range []string{"absent", "ready", "collision", "treasure", "enemy-helper"} {
		t.Run(state, func(t *testing.T) {
			s, r, rng, reset := travelFixture(t)
			r.Round = 2
			if state == "treasure" {
				r.Round = 11
			}
			r.Battle.Fields = corebattle.LifetimeFields{Temporary: "burn", Turns: 4, AntiTurns: 2, Default: "snow"}
			r.Actor("a").Status, r.Actor("a").Tension = corebattle.StatusPoison, 5
			if state != "absent" {
				a := r.Actor("a").Clone()
				a.ID, a.TeamID, a.NPC, a.HP, a.EncounterIdentity = "old", "enemies", true, 10, "other-native-enemy"
				if state == "collision" {
					// The actual catalog identity is used below, independent of display names.
					m, err := s.cfg.Monsters.FindByID("ordinary-00-monster-29")
					if err != nil {
						t.Fatal(err)
					}
					a.EncounterIdentity = m.EncounterIdentity + "A"
				}
				r.Enemies = []string{a.ID}
				r.Battle.Actors = append(r.Battle.Actors, a)
				if state == "enemy-helper" {
					var summon corebattle.RosterContext
					summon.ActorID, summon.PartyIDs, summon.EnemyIDs = a.ID, r.Enemies, reset.PartyIDs
					summon.RequesterLevel = new(10)
					p := corebattle.HelperPayload{Identity: "dummy", Name: "Dummy", Stats: [5]float64{10}}
					result, err := r.Battle.AddHelper(&summon, p, rng)
					if err != nil || !result.Applied {
						t.Fatal(result, err)
					}
					r.Enemies = summon.PartyIDs
					if got := r.Actor(result.HelperID).EncounterIdentity; got != p.Identity {
						t.Errorf("helper encounter identity = %q, want %q", got, p.Identity)
					}
				}
				reset.EnemyIDs = append([]string(nil), r.Enemies...)
				r.LastActions[a.ID] = time.Unix(1, 0)
			}
			fields := r.Battle.Fields
			transition, err := s.applyCombatTravel(context.Background(), r, "a", "item-150", combatTravelInput{Floor: 1}, &reset)
			if err != nil {
				t.Fatal(err)
			}
			if !transition.Consume || r.Round != 1 || r.Actor("a").Status != "" || r.Actor("a").Tension != 1 || r.Actor("a").HP != 500 || r.Battle.Fields != fields || rng.calls == 0 {
				t.Fatal("reset/generation contract failed", transition)
			}
			if len(r.Enemies) == 0 || r.Actor("old") != nil || !r.LastActions["old"].IsZero() {
				t.Fatal("replacement kept an old member or its timing", r.Enemies, r.LastActions)
			}
			if len(r.Battle.Actors) != len(r.Enemies)+2 {
				t.Fatal("unsaved roster leaked", r.Battle.Actors)
			}
			data, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			var loaded NormalRun
			if err := json.Unmarshal(data, &loaded); err != nil {
				t.Fatal(err)
			}
			again, _ := json.Marshal(loaded)
			if string(data) != string(again) {
				t.Fatal("reload changed encounter facts")
			}
		})
	}
}
