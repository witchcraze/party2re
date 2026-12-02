package dungeon_test

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

func map1Hero(id, job string) corecharacter.Character {
	c := createTestChar(id, 30, 5000, 900, 900)
	c.JobLevel, c.JobID = 3, job
	return c
}

func TestNativeMap1_LayoutsSealTheBossBehindOneDoorApproach(t *testing.T) {
	d := mapDef(t, dungeon.NativeMap1ID)
	if d.RoundLimit != 50 || d.LeaderJobLevel != 3 || len(d.Variants) != 7 {
		t.Fatalf("limit=%d job=%d variants=%d", d.RoundLimit, d.LeaderJobLevel, len(d.Variants))
	}
	// Legacy entry direction into the locked door: ++$px (west) in 1, 2, 5; --$py (south) otherwise.
	entry := []dungeon.Direction{"west", "west", "south", "south", "west", "south", "south"}
	for i, fl := range d.Variants {
		counts := map[byte]int{}
		for _, row := range fl.Grid {
			if len(row) != 9 {
				t.Fatalf("variant %d row %q", i+1, row)
			}
			for j := range len(row) {
				counts[row[j]]++
			}
		}
		if len(fl.Grid) != 9 || counts['S'] != 1 || counts['B'] != 1 || counts['D'] != 1 || counts['2'] != 1 ||
			counts['3'] < 1 || counts['K'] < 1 || counts['H'] < 1 || len(fl.Pools) != 1 {
			t.Fatalf("variant %d counts %v", i+1, counts)
		}
		closed, open := reachable(fl, false), reachable(fl, true)
		for _, sym := range []byte("K3H") {
			for _, p := range cellOf(fl, sym) {
				if !closed[p] {
					t.Fatalf("variant %d %c at %v needs the door", i+1, sym, p)
				}
			}
		}
		for _, sym := range []byte("B2") {
			p := cellOf(fl, sym)[0]
			if closed[p] || !open[p] {
				t.Fatalf("variant %d %c at %v not sealed behind the door", i+1, sym, p)
			}
		}
		door := cellOf(fl, 'D')[0]
		var approaches []dungeon.Direction
		for _, c := range []struct {
			dx, dy int
			dir    dungeon.Direction
		}{{1, 0, dungeon.DirectionWest}, {-1, 0, dungeon.DirectionEast}, {0, -1, dungeon.DirectionSouth}, {0, 1, dungeon.DirectionNorth}} {
			if closed[[2]int{door[0] + c.dx, door[1] + c.dy}] {
				approaches = append(approaches, c.dir)
			}
		}
		if !slices.Equal(approaches, []dungeon.Direction{entry[i]}) {
			t.Fatalf("variant %d door approaches %v, want %v", i+1, approaches, entry[i])
		}
	}
}

// Variant 1: K at (8,0); door (3,0) entered west from (4,0); boss (1,0); 2 at (0,0).
func TestNativeMap1_KeyOpensDoorWithoutBeingConsumed(t *testing.T) {
	f := newNativeFixture(t, map1Hero("key", "job-01"))
	f.placeNative(t, dungeon.NativeMap1ID, "key", 1, 8, 1, 1)
	f.moveOK(t, dungeon.DirectionNorth)
	if len(f.run.Enemies) != 0 || !slices.Equal(f.run.ConsumedEvents, []string{"K"}) || f.rng.calls() != 0 {
		t.Fatalf("key %+v rng=%d", f.run, f.rng.calls())
	}
	f.moveTo(4, 0)
	f.moveOK(t, dungeon.DirectionWest)
	if f.run.PosX != 3 || f.run.PosY != 0 || !slices.Equal(f.run.ConsumedEvents, []string{"K", "D"}) || f.run.Round != 3 {
		t.Fatalf("opened %+v", f.run)
	}
	// Re-entering the open door is a plain move: no event, spawn roll or new state.
	f.moveOK(t, dungeon.DirectionEast)
	f.rng.intCalls, f.rng.floatCalls = 0, 0
	f.moveOK(t, dungeon.DirectionWest)
	if f.run.PosX != 3 || !slices.Equal(f.run.ConsumedEvents, []string{"K", "D"}) || f.rng.calls() != 0 {
		t.Fatalf("repeat %+v rng=%d", f.run, f.rng.calls())
	}
}

func TestNativeMap1_EveryKeyCellSharesOneKey(t *testing.T) {
	f := newNativeFixture(t, map1Hero("keys", "job-01"))
	f.placeNative(t, dungeon.NativeMap1ID, "keys", 3, 1, 1, 1) // variant 3 keys at (1,0) and (6,8)
	f.moveOK(t, dungeon.DirectionNorth)
	f.moveTo(6, 7)
	f.moveOK(t, dungeon.DirectionSouth)
	if f.run.PosX != 6 || f.run.PosY != 8 || !slices.Equal(f.run.ConsumedEvents, []string{"K"}) || f.rng.calls() != 0 {
		t.Fatalf("second key %+v rng=%d", f.run, f.rng.calls())
	}
}

func TestNativeMap1_LockedDoorSpendsTheRoundAndReturns(t *testing.T) {
	for _, tc := range []struct {
		variant, x, y int
		dir           dungeon.Direction
	}{{1, 4, 0, dungeon.DirectionWest}, {3, 8, 4, dungeon.DirectionSouth}} {
		t.Run(fmt.Sprint(tc.variant), func(t *testing.T) {
			f := newNativeFixture(t, map1Hero("locked", "job-01"))
			f.placeNative(t, dungeon.NativeMap1ID, "locked", tc.variant, tc.x, tc.y, 10)
			f.moveOK(t, tc.dir)
			if r := f.run; len(r.Enemies) != 0 || r.PosX != tc.x || r.PosY != tc.y || r.Round != 11 || len(r.ConsumedEvents) != 0 || f.rng.calls() != 0 {
				t.Fatalf("locked state %+v rng=%d", r, f.rng.calls())
			}
		})
	}
	// An ordinary wall spends nothing.
	f := newNativeFixture(t, map1Hero("wall", "job-01"))
	f.placeNative(t, dungeon.NativeMap1ID, "wall", 1, 4, 0, 10)
	before := f.snapshot(t)
	if err := f.move("wall", dungeon.DirectionNorth); !errors.Is(err, dungeon.ErrImpassableWall) {
		t.Fatalf("wall err=%v", err)
	}
	if !bytes.Equal(before, f.snapshot(t)) {
		t.Fatalf("wall changed %+v", f.run)
	}
}

func TestNativeMap1_OnlyTheActingJob9OpensWithoutKey(t *testing.T) {
	f := newNativeFixture(t, map1Hero("thief", "job-09"))
	f.placeNative(t, dungeon.NativeMap1ID, "thief", 1, 4, 0, 1)
	f.moveOK(t, dungeon.DirectionWest)
	if f.run.PosX != 3 || !slices.Equal(f.run.ConsumedEvents, []string{"D"}) {
		t.Fatalf("job 9 %+v", f.run)
	}

	g := newNativeFixture(t, map1Hero("lead", "job-01"))
	g.chars.chars["ally"] = map1Hero("ally", "job-09")
	g.startNativeParty(t, dungeon.NativeMap1ID, 1, 4, 0)
	g.moveOK(t, dungeon.DirectionWest)
	if g.run.PosX != 4 || len(g.run.ConsumedEvents) != 0 {
		t.Fatalf("ally job 9 opened the door for the actor %+v", g.run)
	}
}

func TestNativeMap1_LockedDoorAtRoundLimit(t *testing.T) {
	f := newNativeFixture(t, map1Hero("limit", "job-01"))
	f.placeNative(t, dungeon.NativeMap1ID, "limit", 1, 4, 0, 49)
	if err := f.move("limit", dungeon.DirectionWest); err != nil {
		t.Fatalf("round 49 -> 50: %v", err)
	}
	if f.run.Round != 50 || f.run.PosX != 4 {
		t.Fatalf("at limit %+v", f.run)
	}
	before := f.snapshot(t)
	if err := f.move("limit", dungeon.DirectionSouth); !errors.Is(err, dungeon.ErrMovementExhausted) {
		t.Fatalf("limit err=%v", err)
	}
	if !bytes.Equal(before, f.snapshot(t)) || f.rng.calls() != 0 {
		t.Fatalf("rejected move changed state %+v", f.run)
	}
}

// Variant 3: 3 at (8,0) and (0,8), reached through hidden passages, share one flag; 2 at (8,8) below the boss.
func TestNativeMap1_TreasureSymbolsAreIndependentOnceTriggers(t *testing.T) {
	f := newNativeFixture(t, map1Hero("chest", "job-01"))
	f.placeNative(t, dungeon.NativeMap1ID, "chest", 3, 8, 1, 1)
	f.moveOK(t, dungeon.DirectionNorth)
	if len(f.run.Boxes) == 0 {
		t.Fatalf("first 3 %+v", f.run)
	}
	clear := func(x, y int) {
		f.openBoxes()
		f.moveTo(x, y)
	}
	clear(1, 8)
	f.moveOK(t, dungeon.DirectionWest)
	if len(f.run.Boxes) != 0 || len(f.run.Enemies) != 0 {
		t.Fatalf("second 3 %+v", f.run)
	}
	clear(8, 7)
	f.moveOK(t, dungeon.DirectionSouth)
	if len(f.run.Boxes) == 0 || !slices.Equal(f.run.ConsumedEvents, []string{"3", "2"}) {
		t.Fatalf("2 %+v", f.run)
	}
}

func TestNativeMap1_ObservationFollowsKeyAndDoorState(t *testing.T) {
	f := newNativeFixture(t, map1Hero("look", "job-01"))
	f.placeNative(t, dungeon.NativeMap1ID, "look", 1, 8, 1, 1)
	tile := func(row, col int) string {
		t.Helper()
		before := f.snapshot(t)
		view := f.observe("look")
		if !bytes.Equal(before, f.snapshot(t)) || f.rng.calls() != 0 {
			t.Fatal("observation mutated the run or drew RNG")
		}
		return view.Map.Tiles[row][col]
	}
	if got := tile(0, 1); got != "★" {
		t.Fatalf("key before pickup %q", got)
	}
	f.moveOK(t, dungeon.DirectionNorth)
	f.moveTo(8, 1)
	if got := tile(0, 1); got != "□" {
		t.Fatalf("key after pickup %q", got)
	}
	f.moveTo(4, 0)
	if got := tile(1, 0); got != "扉" {
		t.Fatalf("closed door %q", got)
	}
	f.moveOK(t, dungeon.DirectionWest)
	f.moveTo(4, 0)
	if got := tile(1, 0); got != "□" {
		t.Fatalf("open door %q", got)
	}
	// Hidden passage (1,7) looks like a wall before and after crossing it.
	f.moveTo(1, 6)
	if got := tile(2, 1); got != "■" {
		t.Fatalf("hidden before %q", got)
	}
	f.rng.floats = []float64{0.99, 0.99}
	f.moveOK(t, dungeon.DirectionSouth)
	f.moveOK(t, dungeon.DirectionSouth)
	f.rng.intCalls, f.rng.floatCalls = 0, 0
	if got := tile(0, 1); got != "■" {
		t.Fatalf("hidden after %q", got)
	}
}
