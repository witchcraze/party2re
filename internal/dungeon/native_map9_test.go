package dungeon_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// Variant 1 (map/9/1.cgi), x across, y down:
//
//	0100014
//	0102010
//	0100010
//	011A110
//	0000000
//	1111101
//	0301000
//	0001000
//	0B010C0
//	1011101
//	000S000
func map9Hero(id string) corecharacter.Character {
	c := createTestChar(id, 40, 1_000_000, 1, 900) // survives and never wins
	c.JobLevel, c.JobID = 19, "job-01"
	return c
}

func TestNativeMap9_Layouts(t *testing.T) {
	d := mapDef(t, dungeon.NativeMap9ID)
	if d.RoundLimit != 60 || d.LeaderJobLevel != 19 || len(d.Variants) != 4 {
		t.Fatalf("map9 catalog %+v", d)
	}
	for i, fl := range d.Variants {
		if fl.Width != 7 || fl.Height != 11 || fl.StartX != 3 || fl.StartY != 10 || len(fl.Pools) != 1 || len(fl.Pools[0].Monsters) != 9 {
			t.Fatalf("variant %d geometry %+v", i+1, fl)
		}
		open := reachable(fl, true)
		for _, sym := range []byte("ABC234") {
			cells := cellOf(fl, sym)
			if len(cells) != 1 || !open[cells[0]] {
				t.Fatalf("variant %d: %c cells %v", i+1, sym, cells)
			}
		}
	}
}

// A passage spawn meets a sealed party, and the seal survives save/reload
// (event_0).
func TestNativeMap9_SpawnMeetsASealedParty(t *testing.T) {
	f := newNativeFixture(t, map9Hero("lead"))
	f.chars.chars["ally"] = map9Hero("ally")
	f.startNativeParty(t, dungeon.NativeMap9ID, 1, 3, 10)
	f.rng.floats = []float64{0.5} // roll 1.0 <= 1 spawns
	f.rng.ints = []int{8}
	if err := f.move("ally", dungeon.DirectionEast); err != nil {
		t.Fatal(err)
	}
	if got := f.spawned(); len(got) == 0 || got[0] != "幻騎士A" {
		t.Fatalf("spawn %v", got)
	}
	var reloaded dungeon.Run
	if err := json.Unmarshal(f.snapshot(t), &reloaded); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"lead", "ally"} {
		if a := reloaded.Actor(id); a == nil || a.Status != corebattle.StatusMagicSeal {
			t.Fatalf("%s not sealed: %+v", id, a)
		}
	}
	if f.run.PosX != 4 || f.run.Round != 2 || len(f.run.ConsumedEvents) != 0 {
		t.Fatalf("spawn state %+v", f.run)
	}
}

// event_0 seals the party before its roll, so a roll above 1 spawns nothing
// but still seals (map/9/1.cgi event_0).
func TestNativeMap9_QuietPassage(t *testing.T) {
	f := newNativeFixture(t, map9Hero("quiet"))
	f.placeNative(t, dungeon.NativeMap9ID, "quiet", 1, 3, 10, 1)
	f.moveOK(t, dungeon.DirectionEast)
	if len(f.run.Enemies) != 0 || f.rng.calls() != 1 || f.member(t, "quiet").Status != corebattle.StatusMagicSeal {
		t.Fatalf("quiet %+v rng=%d", f.run, f.rng.calls())
	}
}

// A uses _data.cgi's boss; B and C draw a stage 8–12 boss. Each meets a
// sealed party, sets only its own flag, and is silent on re-entry.
func TestNativeMap9_BossesAreSealedAndOnce(t *testing.T) {
	stageBoss := map[int]string{}
	for _, draw := range []int{0, 4} {
		f := newNativeFixture(t, map9Hero("probe"))
		f.placeNative(t, dungeon.NativeMap9ID, "probe", 1, 1, 7, 1)
		f.rng.ints = []int{draw}
		f.moveOK(t, dungeon.DirectionSouth)
		ids := f.spawnedIDs()
		if len(ids) == 0 {
			t.Fatalf("draw %d %+v", draw, f.run)
		}
		stageBoss[draw] = ids[0]
	}
	if stageBoss[0] == stageBoss[4] {
		t.Fatalf("stages 8 and 12 drew the same boss %v", stageBoss)
	}
	for _, tc := range []struct {
		name string
		x, y int
		dir  dungeon.Direction
		draw int
		want string
	}{
		{"A", 3, 4, dungeon.DirectionNorth, 0, "nm9-knight-golem"},
		{"B", 1, 9, dungeon.DirectionNorth, 4, stageBoss[4]},
		{"C", 5, 9, dungeon.DirectionNorth, 0, stageBoss[0]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeFixture(t, map9Hero("boss"))
			f.placeNative(t, dungeon.NativeMap9ID, "boss", 1, tc.x, tc.y, 1)
			f.rng.ints = []int{tc.draw}
			f.moveOK(t, tc.dir)
			if ids := f.spawnedIDs(); !slices.Contains(ids, tc.want) {
				t.Fatalf("boss %v", ids)
			}
			if f.member(t, "boss").Status != corebattle.StatusMagicSeal || !slices.Equal(f.run.ConsumedEvents, []string{tc.name}) {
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

// Treasure fires once per symbol and is marked until opened.
func TestNativeMap9_TreasureOnceAndMarked(t *testing.T) {
	for _, tc := range []struct {
		sym     string
		variant int
		x, y    int
		dir     dungeon.Direction
	}{{"2", 1, 2, 1, dungeon.DirectionEast}, {"3", 1, 0, 6, dungeon.DirectionEast}, {"4", 1, 6, 1, dungeon.DirectionNorth}} {
		t.Run(tc.sym, func(t *testing.T) {
			f := newNativeFixture(t, map9Hero("chest"))
			f.placeNative(t, dungeon.NativeMap9ID, "chest", tc.variant, tc.x, tc.y, 1)
			if v := f.observe("chest"); v.Map == nil || !strings.Contains(v.Map.Formatted, "宝") {
				t.Fatalf("mark %+v", v.Map)
			}
			f.moveOK(t, tc.dir)
			if len(f.run.Boxes) == 0 {
				t.Fatalf("first %+v", f.run)
			}
			f.openBoxes()
			f.moveTo(tc.x, tc.y)
			f.moveOK(t, tc.dir)
			if len(f.run.Boxes) != 0 || !slices.Equal(f.run.ConsumedEvents, []string{tc.sym}) {
				t.Fatalf("repeat %+v", f.run)
			}
		})
	}
}

// The limit rejects before the seal or any draw.
func TestNativeMap9_RoundLimit(t *testing.T) {
	f := newNativeFixture(t, map9Hero("limit"))
	f.placeNative(t, dungeon.NativeMap9ID, "limit", 1, 3, 10, 60)
	before := f.snapshot(t)
	if err := f.move("limit", dungeon.DirectionEast); !errors.Is(err, dungeon.ErrMovementExhausted) || f.rng.calls() != 0 {
		t.Fatalf("limit err=%v rng=%d", err, f.rng.calls())
	}
	if !bytes.Equal(before, f.snapshot(t)) {
		t.Fatalf("rejected move changed state %+v", f.run)
	}
}
