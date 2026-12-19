package dungeon_test

import (
	"bytes"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// The ちず radius uses the observing actor's own job and carried items
// (vs_dungeon.cgi:43,116): only item 197 itself counts, and another member
// cannot lend either.
func TestMapObservationUsesTheActorsOwnSources(t *testing.T) {
	hero := createTestChar("hero", 10, 100, 30, 20)
	hero.JobID = "job-09"
	f := newNativeFixture(t, hero)
	f.items["hero"] = []string{"item-197"}
	f.placeNative(t, dungeon.NativeMap0ID, "hero", 1, 2, 4, 1)
	before := f.snapshot(t)
	if view := f.observe("hero"); view.Map == nil || view.Map.Radius != 3 || view.Floor != 1 || view.FloorName != "地下迷路" || view.Round != 1 || view.RoundLimit != 20 {
		t.Fatalf("solo map: %+v", view)
	}
	if !bytes.Equal(before, f.snapshot(t)) || f.rng.calls() != 0 {
		t.Fatal("observation mutated the run or drew RNG")
	}
	for _, item := range []string{"197", "item-1970", "scope_goggles", "スコープ"} {
		f.member(t, "hero").ItemDefinitionIDs = []string{item}
		if got := f.observe("hero"); got.Map.Radius != 2 {
			t.Fatalf("item %s: radius %d", item, got.Map.Radius)
		}
	}

	g := newNativeFixture(t, createTestChar("lead", 10, 100, 30, 20))
	scout := createTestChar("scout", 10, 100, 30, 20)
	scout.JobID = "job-79"
	g.chars.chars["scout"] = scout
	g.items["scout"] = []string{"item-197"}
	if err := g.open(t, dungeon.NativeMap0ID, 1, "lead", "scout"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		actor  string
		radius int
	}{{"lead", 1}, {"scout", 3}} {
		if got := g.observe(tc.actor); got.Map == nil || got.Map.Radius != tc.radius {
			t.Fatalf("actor %s: %+v", tc.actor, got.Map)
		}
	}
	if got := g.observe("outsider"); got.Map == nil || got.Map.Radius != 1 || got.Map.ScoutingBonusActive {
		t.Fatalf("a spectator's map: %+v", got.Map)
	}
}

// A saved layout that cannot be projected yields no map rather than a partial one.
func TestMapObservationRejectsInvalidGeometry(t *testing.T) {
	for _, grid := range [][]string{{}, {"S"}, {"S0", "0"}} {
		broken := dungeon.Dungeon{ID: "broken", Variants: []dungeon.Floor{{Width: 2, Height: 2, Grid: grid}}}
		f := newNativeFixture(t, corecharacter.Character{ID: "hero"}, func(c *dungeon.RunConfig) { c.Dungeons = []dungeon.Dungeon{broken} })
		f.run = &dungeon.Run{MapVariant: 1}
		f.run.Admission.StageID, f.run.LeaderID, f.run.Roster = "broken", "hero", []string{"hero"}
		f.run.Battle.Actors = append(f.run.Battle.Actors, actorOf(corecharacter.Character{ID: "hero"}, nil))
		if got := f.observe("hero"); got.Map != nil {
			t.Fatalf("partial broken map: %+v", got.Map)
		}
	}
}

func TestMapObservationDefaultsAndPreservesFloorNumber(t *testing.T) {
	for _, tc := range []struct {
		name        string
		floorNumber int
		wantFloor   int
	}{
		{"omitted defaults to 1", 0, 1},
		{"explicit > 1 preserved", 3, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			floors := dungeon.Dungeon{ID: "floors", Variants: []dungeon.Floor{{FloorNumber: tc.floorNumber, Width: 2, Height: 1, Grid: []string{"S0"}}}}
			hero := corecharacter.Character{ID: "hero", JobID: "job-01"}
			f := newNativeFixture(t, hero, func(c *dungeon.RunConfig) { c.Dungeons = []dungeon.Dungeon{floors} })
			if err := f.open(t, "floors", 1, "hero"); err != nil {
				t.Fatal(err)
			}
			if view := f.observe("hero"); view.Floor != tc.wantFloor {
				t.Fatalf("floor=%v want=%d", view.Floor, tc.wantFloor)
			}
		})
	}
}
