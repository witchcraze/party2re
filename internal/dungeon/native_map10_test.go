package dungeon_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// Floors (map/10/1.cgi, _1.cgi, __1.cgi), x across, y down:
//
//	0F0  101  234
//	000  101  000
//	0A0  101  0C0
//	101  101  101
//	101  0B0  101
//	101  000  101
//	1S1  0F0  101
func map10Hero(id string) corecharacter.Character {
	c := createTestChar(id, 40, 1_000_000, 1, 900) // survives and never wins
	c.JobLevel, c.JobID = 21, "job-01"
	return c
}

// placeMap10 opens the first floor, then moves the run to variant at (x, y).
func (f *nativeFixture) placeMap10(t *testing.T, id string, variant, x, y, round int) {
	t.Helper()
	f.placeNative(t, dungeon.NativeMap10ID, id, 1, x, y, round)
	f.run.MapVariant = variant
}

func TestNativeMap10_StartsOnTheFirstFloor(t *testing.T) {
	d := mapDef(t, dungeon.NativeMap10ID)
	if d.RoundLimit != 30 || d.LeaderJobLevel != 21 || len(d.Variants) != 3 {
		t.Fatalf("map10 catalog %+v", d)
	}
	f := newNativeFixture(t, map10Hero("start"))
	f.rng.ints = []int{2}
	if err := f.openRaw(dungeon.NativeMap10ID, "start"); err != nil || f.run.MapVariant != 1 || f.run.PosX != 1 || f.run.PosY != 6 || f.run.RoundLimit != 30 {
		t.Fatalf("open %+v err=%v", f.run, err)
	}
}

// F climbs at the same coordinate; round, flags and the roster carry over.
func TestNativeMap10_RoutesCarryTheRun(t *testing.T) {
	f := newNativeFixture(t, map10Hero("lead"))
	f.chars.chars["ally"] = map10Hero("ally")
	f.startNativeParty(t, dungeon.NativeMap10ID, 1, 1, 1)
	f.run.Round, f.run.ConsumedEvents = 7, []string{"A"}
	if v := f.observe("ally"); v.Floor != 1 || v.FloorName != "封刃の魔塔１階" {
		t.Fatalf("floor 1 view %+v", v)
	}
	for _, tc := range []struct {
		mover          string
		dir            dungeon.Direction
		variant, y     int
		round, floorNo int
		floorName      string
	}{
		{"ally", dungeon.DirectionNorth, 2, 0, 8, 2, "封刃の魔塔２階"},
		{"lead", dungeon.DirectionSouth, 3, 6, 9, 3, "封刃の魔塔３階"},
	} {
		if tc.variant == 3 {
			f.moveTo(1, 5)
		}
		f.rng.intCalls, f.rng.floatCalls = 0, 0
		if err := f.move(tc.mover, tc.dir); err != nil || len(f.run.Enemies) != 0 || f.rng.floatCalls != 0 {
			t.Fatalf("route to %d %+v err=%v", tc.variant, f.run, err)
		}
		if r := f.run; r.MapVariant != tc.variant || r.PosX != 1 || r.PosY != tc.y || r.Round != tc.round || r.RoundLimit != 30 ||
			len(r.Boxes) != 0 || !slices.Equal(r.ConsumedEvents, []string{"A"}) || len(r.Roster) != 2 {
			t.Fatalf("route to %d %+v", tc.variant, r)
		}
		if v := f.observe("ally"); v.Floor != tc.floorNo || v.FloorName != tc.floorName {
			t.Fatalf("view %+v", v)
		}
	}
}

// A passage spawn meets an attack-sealed party (event_0); index 24 of the
// appearance list is the rarer metal enemy.
func TestNativeMap10_SpawnMeetsASealedParty(t *testing.T) {
	f := newNativeFixture(t, map10Hero("spawn"))
	f.placeMap10(t, "spawn", 1, 1, 6, 1)
	f.rng.floats, f.rng.ints = []float64{0.5}, []int{24}
	f.moveOK(t, dungeon.DirectionNorth)
	if ids := f.spawnedIDs(); !slices.Contains(ids, "nm10-quicksilver-king") {
		t.Fatalf("spawn %v", ids)
	}
	if f.member(t, "spawn").Status != corebattle.StatusPhysicalSeal {
		t.Fatalf("not sealed %+v", f.member(t, "spawn"))
	}
}

// Each floor binds its own boss; each meets a sealed party, sets only its own
// flag and is silent on re-entry.
func TestNativeMap10_FloorBosses(t *testing.T) {
	for _, tc := range []struct {
		name          string
		variant, x, y int
		dir           dungeon.Direction
		want          string
	}{
		{"A", 1, 1, 3, dungeon.DirectionNorth, "nm10-dark-sorcerer"},
		{"B", 2, 1, 3, dungeon.DirectionSouth, "nm10-fire-bird"},
		{"C", 3, 1, 3, dungeon.DirectionNorth, "nm10-end-beast"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeFixture(t, map10Hero("boss"))
			f.placeMap10(t, "boss", tc.variant, tc.x, tc.y, 1)
			f.moveOK(t, tc.dir)
			if ids := f.spawnedIDs(); !slices.Contains(ids, tc.want) {
				t.Fatalf("boss %v", ids)
			}
			if f.member(t, "boss").Status != corebattle.StatusPhysicalSeal || !slices.Equal(f.run.ConsumedEvents, []string{tc.name}) {
				t.Fatalf("boss state %+v", f.run)
			}
			f.defeatEnemies()
			f.moveTo(tc.x, tc.y)
			f.rng.intCalls, f.rng.floatCalls = 0, 0
			f.moveOK(t, tc.dir)
			if len(f.spawned()) != 0 || f.rng.calls() != 0 {
				t.Fatalf("repeat %+v rng=%d", f.run, f.rng.calls())
			}
		})
	}
}

// The top floor's treasure fires once per symbol.
func TestNativeMap10_TopFloorTreasure(t *testing.T) {
	for x, sym := range []string{"2", "3", "4"} {
		t.Run(sym, func(t *testing.T) {
			f := newNativeFixture(t, map10Hero("chest"))
			f.placeMap10(t, "chest", 3, x, 1, 1)
			f.moveOK(t, dungeon.DirectionNorth)
			if len(f.run.Boxes) == 0 {
				t.Fatalf("first %+v", f.run)
			}
			f.openBoxes()
			f.run.PosY = 1
			f.moveOK(t, dungeon.DirectionNorth)
			if len(f.run.Boxes) != 0 || !slices.Equal(f.run.ConsumedEvents, []string{sym}) {
				t.Fatalf("repeat %+v", f.run)
			}
		})
	}
}

// The limit rejects on an upper floor before any draw.
func TestNativeMap10_RoundLimit(t *testing.T) {
	f := newNativeFixture(t, map10Hero("limit"))
	f.placeMap10(t, "limit", 2, 1, 5, 30)
	before := f.snapshot(t)
	if err := f.move("limit", dungeon.DirectionSouth); !errors.Is(err, dungeon.ErrMovementExhausted) || f.rng.calls() != 0 {
		t.Fatalf("limit err=%v rng=%d", err, f.rng.calls())
	}
	if !bytes.Equal(before, f.snapshot(t)) {
		t.Fatalf("rejected move changed state %+v", f.run)
	}
}
