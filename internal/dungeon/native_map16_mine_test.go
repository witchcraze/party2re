package dungeon_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
)

// placeAtSite stands the party on main-floor site B (6,8) with the site active.
func (f *nativeFixture) placeAtSite(t *testing.T, round int, depleted ...string) {
	t.Helper()
	f.setFloor(1, 6, 8)
	f.setMap16State(t, map16State{Site: "B", Depleted: depleted}, round)
}

// canMine reports さいくつ among actor's choices.
func (f *nativeFixture) canMine(actor string) bool {
	return slices.ContainsFunc(f.room.ChoicesForTest(f.run, actor), func(c runhost.Choice) bool { return c.Action == "mine" })
}

// Mining needs a living member at an active site with no living enemy or
// unopened chest.
func TestNativeMap16_MineEligibility(t *testing.T) {
	f := newMap16Fixture(t, "elig", map16Monday)
	if err := f.mine("elig"); !errors.Is(err, dungeon.ErrNoMiningSite) {
		t.Fatalf("no site: %v", err)
	}
	if f.canMine("elig") {
		t.Fatal("さいくつ offered without a site")
	}
	f.placeAtSite(t, 5)
	if !f.canMine("elig") {
		t.Fatal("さいくつ not offered at an active site")
	}
	f.rng.floats = []float64{0.3, 0.2, 0, 0, 0, 0, 0, 0, 0, 0.99} // a crystal-rock group that stays
	if err := f.mine("elig"); err != nil || len(f.spawned()) == 0 {
		t.Fatalf("mine: %+v err=%v", f.run, err)
	}
	if err := f.mine("elig"); !errors.Is(err, dungeon.ErrCombatActive) {
		t.Fatalf("living enemy: %v", err)
	}
	if f.canMine("elig") {
		t.Fatal("さいくつ offered with a living enemy")
	}
	f.consume()
	f.rng.floats = []float64{0.3, 0.3, 0.99} // treasure, site kept
	if err := f.mine("elig"); err != nil || len(f.run.Boxes) == 0 {
		t.Fatalf("treasure: %+v err=%v", f.run, err)
	}
	if err := f.mine("elig"); !errors.Is(err, dungeon.ErrCombatActive) {
		t.Fatalf("unopened chest: %v", err)
	}
	f.consume()
	f.setVitality(t, "elig", 0, 0)
	if err := f.mine("elig"); !errors.Is(err, dungeon.ErrActorFallen) {
		t.Fatalf("fallen actor: %v", err)
	}
	// Another map has no mining at all.
	g := newMap17Fixture(t, "other")
	if err := g.mine("other"); !errors.Is(err, dungeon.ErrNoMiningSite) {
		t.Fatalf("map17: %v", err)
	}
}

// Each branch and its depletion boundary; mining spends no round and works
// past the limit.
func TestNativeMap16_MineOutcomes(t *testing.T) {
	group := []float64{0, 0, 0, 0, 0, 0, 0} // one member: size, then six rolls
	withGroup := func(head []float64, deplete float64) []float64 {
		return append(append(slices.Clone(head), group...), deplete)
	}
	for _, tc := range []struct {
		name           string
		floats         []float64
		monster, chest bool
		depleted       bool
	}{
		{"nothing depletes", []float64{0.1666, 0.2499}, false, false, true},
		{"nothing stays", []float64{0.1666, 0.25}, false, false, false},
		{"monster depletes", withGroup([]float64{0.1667, 0.2499}, 0.3333), true, false, true},
		{"monster stays", withGroup([]float64{0.1667, 0.2499}, 0.3334), true, false, false},
		{"treasure depletes", []float64{0.1667, 0.25, 0.4999}, false, true, true},
		{"treasure stays", []float64{0.1667, 0.25, 0.5}, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newMap16Fixture(t, "out", map16Monday)
			f.placeAtSite(t, 150) // at the limit, where moves are rejected
			f.rng.floats = tc.floats
			if err := f.mine("out"); err != nil {
				t.Fatal(err)
			}
			st := f.map16State(t)
			if st.Site != "B" || slices.Contains(st.Depleted, "B") != tc.depleted || f.run.Round != 150 || f.run.PosX != 6 || f.run.PosY != 8 {
				t.Fatalf("state %s round %d at (%d,%d)", f.run.MapState, f.run.Round, f.run.PosX, f.run.PosY)
			}
			if ids := f.spawnedIDs(); tc.monster != (len(ids) != 0) || tc.monster && ids[0] != "nm16-crystal-rock" {
				t.Fatalf("monster: %v", ids)
			}
			if tc.chest != (len(f.run.Boxes) == 1) || !tc.chest && len(f.run.Boxes) != 0 {
				t.Fatalf("treasure: %+v", f.run.Boxes)
			}
		})
	}
}

// A depleted site accepts mining with no draw and no change.
func TestNativeMap16_MineDepletedSite(t *testing.T) {
	f := newMap16Fixture(t, "dry", map16Monday)
	f.placeAtSite(t, 3, "B")
	before := f.snapshot(t)
	if err := f.mine("dry"); err != nil || f.rng.calls() != 0 || !bytes.Equal(before, f.snapshot(t)) {
		t.Fatalf("depleted: draws %d %+v err=%v", f.rng.calls(), f.run, err)
	}
	if !f.canMine("dry") {
		t.Fatal("availability disclosed the depletion")
	}
}

// Opened chests from an earlier treasure do not block mining, and mining
// skips the pre-move reset (item 188's revival).
func TestNativeMap16_MineAfterOpenedChestsWithoutReset(t *testing.T) {
	f := newNativeFixture(t, map16Hero("lead"), withMaps(dungeon.NativeMap16()))
	f.chars.chars["ally"] = map16Hero("ally")
	f.items["lead"] = []string{"item-188"}
	f.startNativeParty(t, dungeon.NativeMap16ID, 1, 6, 8)
	f.setMap16State(t, map16State{Site: "B"}, 4)
	f.run.Boxes = []runhost.TreasureBox{{ID: "box-1", OpenedBy: "lead"}}
	f.setVitality(t, "ally", 0, 0)
	f.rng.floats, f.rng.intCalls, f.rng.floatCalls = []float64{0.1666, 0.25}, 0, 0
	if err := f.mine("lead"); err != nil || f.rng.calls() != 2 {
		t.Fatalf("mine: draws %d err=%v", f.rng.calls(), err)
	}
	if len(f.run.Enemies) != 0 || f.member(t, "ally").HP != 0 {
		t.Fatalf("enemies %v, ally HP %d", f.run.Enemies, f.member(t, "ally").HP)
	}
	// The same roster revives on a move, so the check above is not vacuous.
	f.rng.floats = []float64{0, 0.99}
	if f.moveOK(t, dungeon.DirectionNorth); f.member(t, "ally").HP == 0 {
		t.Fatal("item 188 did not revive on a move either")
	}
}
