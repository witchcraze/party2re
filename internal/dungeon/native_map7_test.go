package dungeon_test

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// Variant 1 (map/7/1.cgi), x across, y down:
//
//	01213
//	T0B1A
//	10110
//	00000
//	0101T
//	01S10
//	01011
//	00001
//	D1101
//	01t0b
//	4101K
func map7Hero(id, job string, hp, attack int) corecharacter.Character {
	c := createTestChar(id, 30, hp, attack, 900)
	c.JobLevel, c.JobID = 15, job
	return c
}

func TestNativeMap7_LayoutsHideTheLastTreasureBehindTheRock(t *testing.T) {
	d := mapDef(t, dungeon.NativeMap7ID)
	if d.RoundLimit != 60 || d.LeaderJobLevel != 15 || len(d.Variants) != 6 {
		t.Fatalf("map7 catalog %+v", d)
	}
	for i, fl := range d.Variants {
		if fl.Width != 5 || fl.Height != 11 || fl.StartX != 2 || fl.StartY != 5 {
			t.Fatalf("variant %d geometry %+v", i+1, fl)
		}
		for _, sym := range []byte("KDABb4") {
			if n := len(cellOf(fl, sym)); n != 1 {
				t.Fatalf("variant %d has %d %c cells", i+1, n, sym)
			}
		}
		closed, open := reachable(fl, false), reachable(fl, true)
		if !closed[cellOf(fl, 'K')[0]] || closed[cellOf(fl, '4')[0]] || !open[cellOf(fl, '4')[0]] {
			t.Fatalf("variant %d: K must be reachable and 4 only through D", i+1)
		}
	}
}

// K is any mover's switch; it opens D through the shared flag once, and both
// marks disappear (map/7/1.cgi:20–21,30).
func TestNativeMap7_SwitchOpensTheRock(t *testing.T) {
	f := newNativeFixture(t, map7Hero("switch", "job-01", 5000, 900))
	south := func(x, y int) string { // the tile south of (x, y)
		f.moveTo(x, y)
		v := f.observe("switch")
		if v.Map == nil {
			t.Fatalf("observe %+v", v)
		}
		return v.Map.Tiles[2][1]
	}
	f.placeNative(t, dungeon.NativeMap7ID, "switch", 1, 4, 9, 1)
	if k, d := south(4, 9), south(0, 7); k != "★" || d != "岩" {
		t.Fatalf("marks before the switch %q %q", k, d)
	}
	for range 2 {
		f.moveTo(4, 9) // north of K is the boss b
		f.moveOK(t, dungeon.DirectionSouth)
		if len(f.run.Enemies) != 0 || f.rng.calls() != 0 || !slices.Equal(f.run.ConsumedEvents, []string{"DK"}) {
			t.Fatalf("switch %+v rng=%d", f.run, f.rng.calls())
		}
	}
	if k, d := south(4, 9), south(0, 7); k != "□" || d != "□" {
		t.Fatalf("marks after the switch %q %q", k, d)
	}
	f.moveOK(t, dungeon.DirectionSouth)
	if f.run.PosX != 0 || f.run.PosY != 8 || !slices.Equal(f.run.ConsumedEvents, []string{"DK"}) {
		t.Fatalf("open rock %+v", f.run)
	}
}

// Variant 6 defines no K mark, so the switch looks like a passage.
func TestNativeMap7_Variant6SwitchIsUnmarked(t *testing.T) {
	f := newNativeFixture(t, map7Hero("v6", "job-01", 5000, 900))
	f.placeNative(t, dungeon.NativeMap7ID, "v6", 6, 1, 1, 1)
	if v := f.observe("v6"); v.Map == nil || v.Map.Tiles[0][0] != "□" {
		t.Fatalf("variant 6 view %+v", v.Map)
	}
}

// A denied entry spends the round and returns to the only approach: --$py in
// variants 1, 5 and 6, ++$py in 2–4. A wall hit spends nothing.
func TestNativeMap7_DeniedRockSpendsTheRoundAndReturns(t *testing.T) {
	for _, tc := range []struct {
		variant, x, y int
		dir           dungeon.Direction
	}{{1, 0, 7, dungeon.DirectionSouth}, {2, 4, 3, dungeon.DirectionNorth}} {
		t.Run(fmt.Sprint(tc.variant), func(t *testing.T) {
			f := newNativeFixture(t, map7Hero("denied", "job-01", 5000, 900))
			f.placeNative(t, dungeon.NativeMap7ID, "denied", tc.variant, tc.x, tc.y, 10)
			f.moveOK(t, tc.dir)
			if r := f.run; len(r.Enemies) != 0 || r.PosX != tc.x || r.PosY != tc.y || r.Round != 11 || len(r.ConsumedEvents) != 0 || f.rng.calls() != 0 {
				t.Fatalf("denied state %+v rng=%d", r, f.rng.calls())
			}
			if tc.variant != 1 {
				return
			}
			if err := f.move("denied", dungeon.DirectionWest); err != nil {
				t.Fatalf("wall err=%v", err)
			}
			if r := f.run; r.Round != 11 || r.PosX != tc.x || r.PosY != tc.y || f.member(t, "denied").Face != "＞＜" {
				t.Fatalf("wall changed %+v", f.run)
			}
		})
	}
}

// Only the acting character's job 4 or 25 breaks the rock; another member's
// job does not count, and the switch then does nothing.
func TestNativeMap7_OnlyTheActingJob4Or25BreaksTheRock(t *testing.T) {
	f := newNativeFixture(t, map7Hero("lead", "job-01", 5000, 900))
	f.chars.chars["ally"] = map7Hero("ally", "job-04", 5000, 900)
	f.startNativeParty(t, dungeon.NativeMap7ID, 1, 0, 7)
	f.moveOK(t, dungeon.DirectionSouth)
	if f.run.PosY != 7 || len(f.run.ConsumedEvents) != 0 {
		t.Fatalf("ally job 4 opened the rock for the actor %+v", f.run)
	}
	if err := f.move("ally", dungeon.DirectionSouth); err != nil {
		t.Fatal(err)
	}
	if f.run.PosY != 8 || !slices.Equal(f.run.ConsumedEvents, []string{"DK"}) {
		t.Fatalf("acting job 4 %+v", f.run)
	}
	f.moveTo(4, 9)
	if err := f.move("lead", dungeon.DirectionSouth); err != nil || f.rng.calls() != 0 {
		t.Fatalf("switch after the rock err=%v rng=%d", err, f.rng.calls())
	}
	if !slices.Equal(f.run.ConsumedEvents, []string{"DK"}) {
		t.Fatalf("switch after the rock %v", f.run.ConsumedEvents)
	}

	g := newNativeFixture(t, map7Hero("j25", "job-25", 5000, 900))
	g.placeNative(t, dungeon.NativeMap7ID, "j25", 2, 4, 3, 1)
	g.moveOK(t, dungeon.DirectionNorth)
	if g.run.PosY != 2 || !slices.Equal(g.run.ConsumedEvents, []string{"DK"}) {
		t.Fatalf("acting job 25 %+v", g.run)
	}
}

// The limit applies to a denied entry like any step.
func TestNativeMap7_DeniedRockAtRoundLimit(t *testing.T) {
	f := newNativeFixture(t, map7Hero("limit", "job-01", 5000, 900))
	f.placeNative(t, dungeon.NativeMap7ID, "limit", 1, 0, 7, 59)
	f.moveOK(t, dungeon.DirectionSouth)
	before := f.snapshot(t)
	if err := f.move("limit", dungeon.DirectionNorth); !errors.Is(err, dungeon.ErrMovementExhausted) {
		t.Fatalf("limit err=%v", err)
	}
	if !bytes.Equal(before, f.snapshot(t)) || f.run.Round != 60 {
		t.Fatalf("rejected move changed state %+v", f.run)
	}
}

// T paralyses the party, then an encounter follows on every entry (event_T).
func TestNativeMap7_ParalysisPrecedesEncounter(t *testing.T) {
	f := newNativeFixture(t, map7Hero("gas", "job-01", 1_000_000, 1))
	f.placeNative(t, dungeon.NativeMap7ID, "gas", 1, 1, 1, 1) // east of T at (0,1)
	f.moveOK(t, dungeon.DirectionWest)
	if len(f.spawned()) == 0 || f.member(t, "gas").Status != corebattle.StatusParalyze || len(f.run.ConsumedEvents) != 0 {
		t.Fatalf("gas encounter %+v", f.run)
	}
}

// t hits every member with _trap_d(150), or 140 in variant 3.
func TestNativeMap7_HeatTrapHitsEveryMember(t *testing.T) {
	for _, tc := range []struct {
		variant, x, y, want int
	}{{1, 3, 9, 500 - 135}, {3, 1, 1, 500 - 126}} {
		t.Run(fmt.Sprint(tc.variant), func(t *testing.T) {
			f := newNativeFixture(t, map7Hero("lead", "job-01", 500, 900))
			f.chars.chars["ally"] = map7Hero("ally", "job-01", 500, 900)
			f.startNativeParty(t, dungeon.NativeMap7ID, tc.variant, tc.x, tc.y)
			f.rng.floats = []float64{0, 0}
			f.moveOK(t, dungeon.DirectionWest)
			if f.member(t, "lead").HP != tc.want || f.member(t, "ally").HP != tc.want || len(f.run.ConsumedEvents) != 0 {
				t.Fatalf("trap %+v %v", f.run.Battle.Actors, f.run.ConsumedEvents)
			}
		})
	}
}

// Each event draws one of stages 8–11, and the fixed group replaces its boss
// one time in three (_data.cgi).
func TestNativeMap7_BossDrawsTheFixedGroupOneInThree(t *testing.T) {
	for _, tc := range []struct {
		pool  int
		fixed bool
	}{{0, false}, {1, false}, {2, true}, {11, true}} {
		t.Run(fmt.Sprint(tc.pool), func(t *testing.T) {
			f := newNativeFixture(t, map7Hero("boss", "job-01", 1_000_000, 1))
			f.placeNative(t, dungeon.NativeMap7ID, "boss", 1, 4, 2, 1) // south of A at (4,1)
			f.rng.ints = []int{tc.pool}
			f.moveOK(t, dungeon.DirectionNorth)
			if ids := f.spawnedIDs(); len(ids) == 0 || slices.Contains(ids, "nm7-ifrit") != tc.fixed {
				t.Fatalf("boss %v", ids)
			}
		})
	}
}

// A, b, B and each treasure symbol fire once per run; re-entry after the
// encounter is cleared draws nothing.
func TestNativeMap7_BossesAndTreasureFireOnce(t *testing.T) {
	for _, tc := range []struct {
		name          string
		variant, x, y int
		dir           dungeon.Direction
		treasure      bool
	}{
		{"A", 1, 4, 2, dungeon.DirectionNorth, false},
		{"b", 1, 3, 9, dungeon.DirectionEast, false},
		{"B", 1, 1, 1, dungeon.DirectionEast, false},
		{"4", 1, 0, 9, dungeon.DirectionSouth, true},
		{"2", 3, 4, 4, dungeon.DirectionSouth, true},
		{"3", 2, 0, 9, dungeon.DirectionSouth, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeFixture(t, map7Hero("once", "job-01", 1_000_000, 1))
			f.placeNative(t, dungeon.NativeMap7ID, "once", tc.variant, tc.x, tc.y, 1)
			f.moveOK(t, tc.dir)
			if tc.treasure != (len(f.run.Boxes) != 0) || tc.treasure == (len(f.spawned()) != 0) {
				t.Fatalf("first %+v", f.run)
			}
			f.defeatEnemies()
			f.openBoxes()
			f.moveTo(tc.x, tc.y)
			f.moveOK(t, tc.dir)
			if len(f.spawned()) != 0 || len(f.run.Boxes) != 0 {
				t.Fatalf("repeat %+v", f.run)
			}
		})
	}
}
