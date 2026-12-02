package dungeon_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// Variant 1 (map/6/1.cgi); 2 and 5 have 203 on top, 3 has 11D and 4 C11 on row 9:
//
//	020  1X1  101  000  A1B  050  101  101  000
//	C1D  060  101  101  000  E1F  070  101  1S1
func map6Hero(id string, hp int) corecharacter.Character {
	c := createTestChar(id, 30, hp, 900, 900)
	c.JobLevel = 13
	return c
}

func TestNativeMap6_Layouts(t *testing.T) {
	d := mapDef(t, dungeon.NativeMap6ID)
	if d.RoundLimit != 30 || d.LeaderJobLevel != 13 || len(d.Variants) != 5 {
		t.Fatalf("map6 %+v", d)
	}
	for i, fl := range d.Variants {
		all := strings.Join(fl.Grid, "")
		if fl.Width != 3 || fl.Height != 18 || fl.StartX != 1 || fl.StartY != 17 {
			t.Fatalf("variant %d geometry %+v", i+1, fl)
		}
		for _, sym := range []string{"X", "2", "5", "6", "7", "A", "B", "E", "F"} {
			if strings.Count(all, sym) != 1 {
				t.Fatalf("variant %d has %d %s cells", i+1, strings.Count(all, sym), sym)
			}
		}
		wantCD := 2
		if i == 2 || i == 3 {
			wantCD = 1
		}
		if strings.Count(all, "C")+strings.Count(all, "D") != wantCD {
			t.Fatalf("variant %d row 9 %q", i+1, fl.Grid[9])
		}
		if (i == 0) != (strings.Count(all, "3") == 0) {
			t.Fatalf("variant %d treasure 3 count", i+1)
		}
		// Every non-wall cell, the hidden one included, connects the start to the top.
		seen := map[[2]int]bool{{1, 17}: true}
		queue := [][2]int{{1, 17}}
		for len(queue) > 0 {
			p := queue[0]
			queue = queue[1:]
			for _, dlt := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				q := [2]int{p[0] + dlt[0], p[1] + dlt[1]}
				if q[0] < 0 || q[1] < 0 || q[0] >= 3 || q[1] >= 18 || seen[q] || fl.Grid[q[1]][q[0]] == '1' {
					continue
				}
				seen[q] = true
				queue = append(queue, q)
			}
		}
		if !seen[[2]int{0, 0}] || !seen[[2]int{2, 0}] {
			t.Fatalf("variant %d top unreachable", i+1)
		}
	}
}

// approach is the cell north of each choice cell; the move is south.
var map6Approach = map[byte][2]int{'A': {0, 3}, 'B': {2, 3}, 'C': {0, 8}, 'D': {2, 8}, 'E': {0, 13}, 'F': {2, 13}}

// Each choice draws rand(k) < 1 for its first outcome: just below 1/k takes
// it, 1/k takes the second (map/6/<n>.cgi:35–45). Random bases draw 0.5.
func TestNativeMap6_ChoiceOutcomesAtBoundaries(t *testing.T) {
	const below = 1e-9
	for _, tc := range []struct {
		variant       int
		cell          byte
		odds          float64
		first, second string
	}{
		{1, 'A', 3, "nm6-silver-drop", "nm6-slime"},
		{1, 'B', 7, "nm6-silver-king", "nm6-king-slime"},
		{1, 'C', 2, "trap", "none"}, // gold pickup: the run host applies it
		{1, 'D', 2, "heal", "none"}, // gold loss: the run host applies it
		{1, 'E', 3, "boss:stage", "monster:stage"},
		{1, 'F', 3, "rock", "none"},
		{2, 'A', 5, "treasure", "nm6-man-eater,nm6-mimic,nm6-pandora"},
		{2, 'B', 3, "boss:stage", "monster:stage"},
		{2, 'C', 0, "boss:stage", "boss:stage"},
		{2, 'D', 3, "monster:stage", "rock"},
		{2, 'E', 0, "nm6-pup-a,nm6-cerberus,nm6-pup-b", "nm6-pup-a,nm6-cerberus,nm6-pup-b"},
		{2, 'F', 0, "nm6-cub-a,nm6-shadow-panther,nm6-cub-b", "nm6-cub-a,nm6-shadow-panther,nm6-cub-b"},
		{3, 'A', 0, "boss:stage", "boss:stage"},
		{3, 'B', 6, "treasure", "nm6-man-eater,nm6-mimic,nm6-pandora"},
		{3, 'D', 0, "none", "none"},
		{3, 'E', 2, "boss:stage", "monster:stage"},
		{3, 'F', 2, "rock", "none"},
		{4, 'C', 0, "none", "none"},
		{5, 'C', 3, "heal", "rock"},
		{5, 'D', 3, "trap", "heal"},
		{5, 'E', 5, "treasure", "nm6-man-eater,nm6-mimic,nm6-pandora"},
		{5, 'F', 3, "none", "none"}, // gold pickup / loss: the run host applies it
	} {
		for side, want := range []string{tc.first, tc.second} {
			draw := 0.0
			if tc.odds > 0 {
				draw = 1/tc.odds - below
				if side == 1 {
					draw = 1 / tc.odds
				}
			}
			got := map6Outcome(t, tc.variant, tc.cell, draw)
			if got != want {
				t.Errorf("variant %d %c draw %v: %s, want %s", tc.variant, tc.cell, draw, got, want)
			}
		}
	}
}

// map6Outcome enters one choice cell at 300/500 HP and classifies its effect:
// a stage group by add_boss (boss:stage) or add_monster (monster:stage), a
// map group by its sources, a treasure, or the HP change.
func map6Outcome(t *testing.T, variant int, cell byte, draw float64) string {
	t.Helper()
	f := newNativeFixture(t, map6Hero("out", 500))
	at := map6Approach[cell]
	f.placeNative(t, dungeon.NativeMap6ID, "out", variant, at[0], at[1], 2)
	f.setVitality(t, "out", 300, 0)
	f.rng.floats = []float64{draw, 0.5}
	if err := f.move("out", dungeon.DirectionSouth); err != nil {
		t.Fatalf("variant %d %c: %v", variant, cell, err)
	}
	if !slices.ContainsFunc(f.run.ConsumedEvents, func(k string) bool { return strings.ContainsRune(k, rune(cell)) }) {
		t.Fatalf("variant %d %c flag missing: %v", variant, cell, f.run.ConsumedEvents)
	}
	if ids := f.spawnedIDs(); len(ids) != 0 {
		if !strings.HasPrefix(ids[0], "nm6-") {
			if slices.ContainsFunc(ids, func(id string) bool { return strings.Contains(id, "-boss-") }) {
				return "boss:stage"
			}
			return "monster:stage"
		}
		return strings.Join(slices.Compact(ids), ",") // an ordinary group repeats its one source
	}
	if len(f.run.Boxes) != 0 {
		return "treasure"
	}
	switch hp := f.member(t, "out").HP; hp {
	case 300:
		return "none"
	case 300 - 119: // int(100 × 1.197): base rand(200) = 100
		return "trap"
	case 300 - 126: // int(120 × 1.05): the member roll draws 0.5
		return "rock"
	case 300 + 59: // int(50 × 1.197): base rand(100) = 50
		return "heal"
	default:
		return fmt.Sprintf("hp:%d", hp)
	}
}

// A pair runs once: the other side and a re-entry draw nothing.
func TestNativeMap6_PairOnce(t *testing.T) {
	f := newNativeFixture(t, map6Hero("pair", 500))
	f.placeNative(t, dungeon.NativeMap6ID, "pair", 1, 2, 13, 2)
	f.rng.floats = []float64{0} // F: falling rock
	f.moveOK(t, dungeon.DirectionSouth)
	if !slices.Equal(f.run.ConsumedEvents, []string{"EF"}) || f.member(t, "pair").HP != 500-143 {
		t.Fatalf("F %v %+v", f.run.ConsumedEvents, f.run.Battle.Actors)
	}
	// Passages draw their base spawn (0.99: none); the other side and F itself draw nothing.
	for _, step := range []struct {
		d     dungeon.Direction
		event bool
	}{{dungeon.DirectionNorth, false}, {dungeon.DirectionWest, false}, {dungeon.DirectionWest, false}, {dungeon.DirectionSouth, true},
		{dungeon.DirectionNorth, false}, {dungeon.DirectionEast, false}, {dungeon.DirectionEast, false}, {dungeon.DirectionSouth, true}} {
		f.rng.intCalls, f.rng.floatCalls = 0, 0
		f.rng.floats = []float64{0.99}
		if err := f.move("pair", step.d); err != nil || len(f.run.Enemies) != 0 || len(f.run.Boxes) != 0 || step.event && f.rng.calls() != 0 {
			t.Fatalf("after F, %s: %+v err=%v rng=%d", step.d, f.run, err, f.rng.calls())
		}
	}
	if !slices.Equal(f.run.ConsumedEvents, []string{"EF"}) || f.run.PosX != 2 || f.run.PosY != 14 {
		t.Fatalf("E/F replay %+v", f.run)
	}
}

// _trap_d hits fallen members. _heals gives a fallen member's share to the
// actor (_check_party, _skill.cgi:9638). Both truncate only after the
// multiplier, so a base below 1 still moves 1 HP.
func TestNativeMap6_TrapAndHealTargetsWithFractionalBase(t *testing.T) {
	for _, tc := range []struct {
		name             string
		cell             byte
		floats           []float64
		wantLead, wantAl int
	}{
		{"trap", 'C', []float64{0, 0.0049}, 299, 0}, // base 0.98: int(0.98 × 1.197) = 1
		{"heal", 'D', []float64{0, 0.0099}, 302, 0}, // base 0.99: 1 for the actor, 1 for the fallen ally's share
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeFixture(t, map6Hero("lead", 500))
			f.chars.chars["ally"] = map6Hero("ally", 500)
			at := map6Approach[tc.cell]
			f.startNativeParty(t, dungeon.NativeMap6ID, 1, at[0], at[1])
			f.setVitality(t, "lead", 300, 0)
			f.setVitality(t, "ally", 0, 0)
			f.rng.floats = tc.floats
			f.moveOK(t, dungeon.DirectionSouth)
			if f.member(t, "lead").HP != tc.wantLead || f.member(t, "ally").HP != tc.wantAl {
				t.Fatalf("%+v", f.run.Battle.Actors)
			}
		})
	}
}

// X is the _data.cgi sage group in every variant, once per run.
func TestNativeMap6_SagesInEveryVariant(t *testing.T) {
	for v := 1; v <= 5; v++ {
		f := newNativeFixture(t, map6Hero("sage", 500_000))
		f.placeNative(t, dungeon.NativeMap6ID, "sage", v, 1, 2, 2)
		f.moveOK(t, dungeon.DirectionNorth)
		if !slices.Contains(f.spawnedIDs(), "nm6-sage-1") {
			t.Fatalf("variant %d X %v", v, f.spawnedIDs())
		}
	}
}

// Variants 3/4 show their only route on row 9 as a wall until it is entered.
func TestNativeMap6_HiddenRouteRevealedOnEntry(t *testing.T) {
	for _, tc := range []struct {
		variant int
		x       int
	}{{3, 2}, {4, 0}} {
		f := newNativeFixture(t, map6Hero("hide", 500))
		f.placeNative(t, dungeon.NativeMap6ID, "hide", tc.variant, 1, 8, 2)
		view := func() []string {
			v := f.observe("hide")
			if v.Map == nil {
				t.Fatalf("observe %+v", v)
			}
			return v.Map.Tiles[2]
		}
		if row := view(); !slices.Equal(row, []string{"■", "■", "■"}) {
			t.Fatalf("variant %d before %v", tc.variant, row)
		}
		f.moveTo(tc.x, 10)
		f.moveOK(t, dungeon.DirectionNorth)
		if len(f.run.Enemies) != 0 || f.rng.calls() != 0 {
			t.Fatalf("variant %d entry %+v rng=%d", tc.variant, f.run, f.rng.calls())
		}
		f.moveTo(1, 8)
		if row := view(); row[tc.x] != "□" || row[1] != "■" {
			t.Fatalf("variant %d after %v", tc.variant, row)
		}
	}
}
