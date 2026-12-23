package adventure

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func TestCombatTravelExplicitAdvanceAndEXHooks(t *testing.T) {
	for _, tc := range []struct {
		tool  string
		floor int
		input combatTravelInput
		want  int
	}{
		{"item-066", 0, combatTravelInput{}, 2},
		{"item-083", 8, combatTravelInput{}, 10},
		{"item-107", 0, combatTravelInput{}, 11},
		{"item-184", 0, combatTravelInput{DestinationStageID: "stage-23"}, 2},
	} {
		s, r, _, _ := travelFixture(t)
		s.cfg.Clock = &testClock{now: time.Unix(100, 0)}
		r.Round = tc.floor
		r.Battle.Fields = corebattle.LifetimeFields{Temporary: "burn", Turns: 4, Default: "snow", AntiTurns: 2}
		if _, err := s.applyCombatTravel(context.Background(), r, "a", tc.tool, tc.input, nil); err != nil {
			t.Fatal(err)
		}
		if err := s.advance(context.Background(), r, "a"); err != nil {
			t.Fatal(err)
		}
		if r.Round != tc.want || r.Battle.Fields.Temporary != "" || r.Battle.Fields.AntiTurns != 0 || r.Battle.Fields.Default != "snow" {
			t.Fatal(r)
		}
		if tc.want == 11 && (len(r.Enemies) != 0 || r.ClearPending || r.Mode != "normal" || r.Recipients["a"].Pending.Gold != 10 || r.Recipients["a"].Conditional.Gold != 0) {
			t.Fatal("107 fabricated boss or lost Try conversion", r)
		}
	}
	for _, stage := range []string{"stage-22", "stage-23", "stage-24", "stage-25", "stage-26"} {
		s, r, rng, _ := travelFixture(t)
		r.Stage, _ = s.cfg.Stages.FindByID(stage)
		r.Round = 10
		s.cfg.Clock = &testClock{now: time.Unix(100, 0)}
		if err := s.advance(context.Background(), r, "a"); err != nil {
			t.Fatal(err)
		}
		want := stage == "stage-23" || stage == "stage-25"
		if r.EXUnlocked != want || r.HasEX() != want {
			t.Fatal(stage, r.EXUnlocked)
		}
		before, _ := json.Marshal(r)
		calls := rng.calls
		if err := s.advance(context.Background(), r, "a"); err == nil {
			t.Fatal("unsupported EX/terminal advance accepted")
		}
		after, _ := json.Marshal(r)
		if string(before) != string(after) || calls != rng.calls {
			t.Fatal("unsupported EX advance changed state")
		}
	}
}

func TestCombatTravel150BossClearMarker(t *testing.T) {
	s, r, _, reset := travelFixture(t)
	r.Stage, _ = s.cfg.Stages.FindByID("stage-24")
	if _, err := s.applyCombatTravel(context.Background(), r, "a", "item-150", combatTravelInput{Floor: 10}, &reset); err != nil {
		t.Fatal(err)
	}
	if !r.EXUnlocked || !r.ClearPending || !r.Battle.SpecialBossField || r.Round != 10 || r.Stage.ID != "stage-24" {
		t.Fatal("boss creation effects missing", r)
	}
	if r.Actor("a").MaxHP != 999 || r.Actor("a").HP != 500 {
		t.Fatal("boss cap healed or omitted actor")
	}
}

func TestNativeEncounterCollisionAliases(t *testing.T) {
	monsters, err := InitialMonsterCatalog()
	if err != nil {
		t.Fatal(err)
	}
	// Source stage1 bosses11/42 share a stem but retain distinct A/B suffixes.
	first, _ := monsters.FindByID("ordinary-01-boss-11")
	second, _ := monsters.FindByID("ordinary-01-boss-42")
	if first.EncounterIdentity == second.EncounterIdentity {
		t.Fatal("boss suffix collapsed")
	}
	for _, pair := range [][2]string{{"job-39", "ordinary-00-monster-38"}, {"job-79", "ordinary-00-monster-65"}} {
		m, err := monsters.FindByID(pair[1])
		if err != nil {
			t.Fatal(err)
		}
		if generatedEncounterIdentity(pair[0]) != m.EncounterIdentity {
			t.Fatal("generated job collision alias lost", pair)
		}
	}
}

func TestCombatTravelReloadedContinuationMatchesUninterrupted(t *testing.T) {
	for _, tool := range []string{"item-066", "item-083", "item-107", "item-150"} {
		s, r, _, reset := travelFixture(t)
		s.cfg.Clock = &testClock{now: time.Unix(100, 0)}
		input := combatTravelInput{}
		if tool == "item-150" {
			input.Floor = 10
		}
		if _, err := s.applyCombatTravel(context.Background(), r, "a", tool, input, &reset); err != nil {
			t.Fatal(err)
		}
		r.Version++
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var loaded NormalRun
		if err := json.Unmarshal(data, &loaded); err != nil {
			t.Fatal(err)
		}
		// Defeat is supplied by the combat operation, whose save drops the fallen
		// enemies; both continuations carry identical finished encounter facts
		// into explicit advance.
		for _, run := range []*NormalRun{r, &loaded} {
			for i := range run.Battle.Actors {
				if slices.Contains(run.Enemies, run.Battle.Actors[i].ID) {
					run.Battle.Actors[i].HP = 0
				}
			}
			run.PruneFallenNPCs("a")
		}
		firstRNG, secondRNG := &ordinaryRNG{}, &ordinaryRNG{}
		s.cfg.RNG = firstRNG
		if err := s.advance(context.Background(), r, "a"); err != nil {
			t.Fatal(err)
		}
		s.cfg.RNG = secondRNG
		if err := s.advance(context.Background(), &loaded, "a"); err != nil {
			t.Fatal(err)
		}
		first, _ := json.Marshal(r)
		second, _ := json.Marshal(loaded)
		if string(first) != string(second) || firstRNG.calls != secondRNG.calls {
			t.Fatal("reload changed continuation", tool)
		}
	}
}

// A worn item110 does nothing while its wearer lives (_data.cgi:1376), so it never blocks an advance.
func TestAdvanceWithLivingItem110Wearer(t *testing.T) {
	s, r, _, _ := travelFixture(t)
	s.cfg.Clock = &testClock{now: time.Unix(100, 0)}
	r.LeaderID = "a"
	r.Actor("a").Gear.AccessoryID = "item-110"
	if err := s.advance(context.Background(), r, "a"); err != nil || r.Round != 1 {
		t.Fatal(r.Round, err)
	}
}

// No enemy survives from the old room and the generated encounter is not a
// target. A fallen member remains in the saved roster with one consumption.
func TestAdvanceWithFallenBracelet(t *testing.T) {
	s, r, _, _ := travelFixture(t)
	s.cfg.Clock = &testClock{now: time.Unix(100, 0)}
	r.LeaderID = "a"
	r.Actor("b").SetHeldTool("item-110")
	if err := s.advance(context.Background(), r, "a"); err != nil {
		t.Fatal(err)
	}
	b := r.Actor("b")
	if r.Round != 1 || len(r.Enemies) == 0 || b == nil || b.HP != 0 || !slices.Equal(r.Roster, []string{"b", "a"}) || b.Gear.AccessoryID != "item-110" || b.HeldToolID == nil || *b.HeldToolID != "" || len(b.ConsumedItems) != 1 || b.ConsumedItems[0].ID != "item-110" {
		t.Fatalf("advance lost party or charged wrong hand: %+v", r)
	}
	for _, id := range r.Enemies {
		if r.Actor(id).HP <= 0 {
			t.Fatalf("newly generated enemy hit by old room's reset: %s", id)
		}
	}
}
