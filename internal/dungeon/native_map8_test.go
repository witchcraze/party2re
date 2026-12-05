package dungeon_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// Variant 1 (map/8/1.cgi), x across, y down:
//
//	2A00D0000A3
//	A00000000D0
//	0000000000B
//	000W0000000
//	0000000000C
//	0W000SW0000
//	B0000000000
//	00000000000
//	00000W00W00
//	0C000000040
//	D03000C000B
func map8Hero(id string) corecharacter.Character {
	c := createTestChar(id, 40, 1_000_000, 1, 900)
	c.JobLevel, c.JobID = 17, "job-01"
	return c
}

func TestNativeMap8_LayoutsHaveNoInnerWalls(t *testing.T) {
	d := mapDef(t, dungeon.NativeMap8ID)
	if d.RoundLimit != 50 || d.LeaderJobLevel != 17 || len(d.Variants) != 12 {
		t.Fatalf("map8 catalog %+v", d)
	}
	for i, fl := range d.Variants {
		// Every scatter destination (3–7 on both axes) lies inside the grid.
		if fl.Width < 8 || fl.Height < 8 || len(cellOf(fl, '1')) != 0 || len(cellOf(fl, 'S')) != 1 || len(fl.Pools) != 5 {
			t.Fatalf("variant %d geometry %dx%d pools=%d", i+1, fl.Width, fl.Height, len(fl.Pools))
		}
		if len(cellOf(fl, 'W')) == 0 || len(cellOf(fl, '4')) == 0 {
			t.Fatalf("variant %d lacks W or 4", i+1)
		}
	}
}

// A wall hit spends no round and scatters the party to y, then x, each
// int(rand(5) + 3) (event_1). Any member's hit moves the party.
func TestNativeMap8_WallHitScattersWithoutARound(t *testing.T) {
	f := newNativeFixture(t, map8Hero("lead"))
	f.chars.chars["ally"] = map8Hero("ally")
	f.startNativeParty(t, dungeon.NativeMap8ID, 1, 0, 3)
	for _, tc := range []struct {
		mover    string
		draw     int
		wantX, Y int
		face     string
	}{{"lead", 0, 3, 3, "＞＜"}, {"ally", 4, 7, 7, "×_×"}} {
		f.moveTo(0, 3)
		round := f.run.Round
		f.rng.ints = []int{tc.draw, tc.draw, tc.draw}
		if err := f.move(tc.mover, dungeon.DirectionWest); err != nil || len(f.run.Enemies) != 0 || f.rng.intCalls != 3 || f.rng.floatCalls != 0 {
			t.Fatalf("%s wall %+v err=%v rng=%d/%d", tc.mover, f.run, err, f.rng.intCalls, f.rng.floatCalls)
		}
		if r := f.run; r.PosX != tc.wantX || r.PosY != tc.Y || r.Round != round || len(r.ConsumedEvents) != 0 || f.member(t, tc.mover).Face != tc.face {
			t.Fatalf("%s wall state %+v", tc.mover, r)
		}
	}
	// The face is drawn first, then y and x.
	f.moveTo(10, 3)
	f.rng.ints = []int{8, 1, 3}
	f.moveOK(t, dungeon.DirectionEast)
	if f.run.PosX != 6 || f.run.PosY != 4 || f.member(t, "lead").Face != "‾□‾;" || f.member(t, "ally").Face != "×_×" {
		t.Fatalf("draw order: at (%d,%d), want (6,4)", f.run.PosX, f.run.PosY)
	}
}

// W spends the round, then scatters; the landing cell, here the other W at
// (6,5), is not dispatched.
func TestNativeMap8_PassageWarpSpendsTheRound(t *testing.T) {
	f := newNativeFixture(t, map8Hero("w"))
	f.placeNative(t, dungeon.NativeMap8ID, "w", 1, 2, 3, 10) // west of W at (3,3)
	f.rng.ints = []int{2, 3}
	f.moveOK(t, dungeon.DirectionEast)
	if r := f.run; len(r.Enemies) != 0 || f.rng.calls() != 2 || r.PosX != 6 || r.PosY != 5 || r.Round != 11 || len(r.ConsumedEvents) != 0 {
		t.Fatalf("W state %+v rng=%d", r, f.rng.calls())
	}
}

// The limit rejects a wall hit before the warp draws.
func TestNativeMap8_LimitPrecedesTheWallWarp(t *testing.T) {
	f := newNativeFixture(t, map8Hero("limit"))
	f.placeNative(t, dungeon.NativeMap8ID, "limit", 1, 0, 3, 50)
	before := f.snapshot(t)
	if err := f.move("limit", dungeon.DirectionWest); !errors.Is(err, dungeon.ErrMovementExhausted) || f.rng.calls() != 0 {
		t.Fatalf("limit err=%v rng=%d", err, f.rng.calls())
	}
	if !bytes.Equal(before, f.snapshot(t)) {
		t.Fatalf("rejected move changed state %+v", f.run)
	}
}

// The edge, W, bosses and treasure all display as passage ($map_imgs{1} = '□').
func TestNativeMap8_ViewShowsOnlyPassage(t *testing.T) {
	f := newNativeFixture(t, map8Hero("view"))
	f.placeNative(t, dungeon.NativeMap8ID, "view", 1, 0, 0, 1)
	if v := f.observe("view"); v.Map == nil || v.Map.Formatted != "□□□\n□●□\n□□□" {
		t.Fatalf("view %+v", v.Map)
	}
}

// A, B, C, D and each treasure symbol fire once per run, across every cell
// with that symbol.
func TestNativeMap8_BossesAndTreasureFireOnce(t *testing.T) {
	for _, tc := range []struct {
		name              string
		x, y, againX, agY int
		dir, againDir     dungeon.Direction
		treasure          bool
	}{
		{"A", 2, 0, 8, 0, dungeon.DirectionWest, dungeon.DirectionEast, false},
		{"B", 10, 3, 1, 6, dungeon.DirectionNorth, dungeon.DirectionWest, false},
		{"C", 10, 5, 2, 9, dungeon.DirectionNorth, dungeon.DirectionWest, false},
		{"D", 3, 0, 9, 2, dungeon.DirectionEast, dungeon.DirectionNorth, false},
		{"2", 1, 0, 1, 0, dungeon.DirectionWest, dungeon.DirectionWest, true},
		{"3", 10, 1, 1, 10, dungeon.DirectionNorth, dungeon.DirectionEast, true},
		{"4", 9, 8, 9, 8, dungeon.DirectionSouth, dungeon.DirectionSouth, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeFixture(t, map8Hero("once"))
			f.placeNative(t, dungeon.NativeMap8ID, "once", 1, tc.x, tc.y, 1)
			f.moveOK(t, tc.dir)
			if tc.treasure != (len(f.run.Boxes) != 0) || tc.treasure == (len(f.spawned()) != 0) {
				t.Fatalf("first %+v", f.run)
			}
			f.defeatEnemies()
			f.openBoxes()
			f.moveTo(tc.againX, tc.agY)
			f.rng.floats = []float64{0.99} // the passage roll, if any, spawns nothing
			f.moveOK(t, tc.againDir)
			if len(f.spawned()) != 0 || len(f.run.Boxes) != 0 || !slices.Equal(f.run.ConsumedEvents, []string{tc.name}) {
				t.Fatalf("repeat %+v", f.run)
			}
		})
	}
}
