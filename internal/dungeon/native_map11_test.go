package dungeon_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// map/11/1.cgi, x across, y down: 234 / 101 101 / 0A0 / 101 101 / HBH / … /
// HFH / 101 101 / 1S1. Bosses sit at (1, 3·k) for A..F; H flanks B..F.
func map11Hero(id, job string) corecharacter.Character {
	c := createTestChar(id, 40, 1_000_000, 1, 900) // survives and never wins
	c.JobLevel, c.JobID = 25, job                  // enough for map11 (23) and map12 (25)
	return c
}

func TestNativeMap11_Catalog(t *testing.T) {
	d := mapDef(t, dungeon.NativeMap11ID)
	if d.RoundLimit != 30 || d.LeaderJobLevel != 23 || len(d.Variants) != 1 {
		t.Fatalf("map11 catalog %+v", d)
	}
	fl := d.Variants[0]
	if fl.Width != 3 || fl.Height != 22 || fl.StartX != 1 || fl.StartY != 21 || len(fl.Pools) != 1 || len(fl.Pools[0].Monsters) != 5 {
		t.Fatalf("geometry %+v", fl)
	}
	for sym, stage := range map[byte]string{'B': "ordinary-20-", 'C': "ordinary-17-", 'D': "ordinary-11-", 'E': "ordinary-09-", 'F': "ordinary-08-"} {
		if !strings.HasPrefix(fl.Bosses[sym][0].ID, stage) {
			t.Errorf("%c boss %q, want stage %s", sym, fl.Bosses[sym][0].ID, stage)
		}
	}
	if !slices.Contains(monsterIDs(fl.Bosses['A']), "nm11-lucifer") {
		t.Errorf("A bosses %v", monsterIDs(fl.Bosses['A']))
	}
}

// The base passage event draws the map's five enemies uniformly.
func TestNativeMap11_PassageSpawn(t *testing.T) {
	f := newNativeFixture(t, map11Hero("spawn", "job-01"))
	f.placeNative(t, dungeon.NativeMap11ID, "spawn", 1, 1, 2, 1)
	f.rng.floats, f.rng.ints = []float64{0.5}, []int{4}
	f.moveOK(t, dungeon.DirectionNorth)
	if ids := f.spawnedIDs(); !slices.Contains(ids, "nm11-lantern-imp") {
		t.Fatalf("spawn %v", ids)
	}
}

// Each boss fires once with its own binding; re-entry draws nothing.
func TestNativeMap11_BossBindingsFireOnce(t *testing.T) {
	fl := mapDef(t, dungeon.NativeMap11ID).Variants[0]
	for i, sym := range "ABCDEF" {
		t.Run(string(sym), func(t *testing.T) {
			y := 3 * (i + 1)
			f := newNativeFixture(t, map11Hero("boss", "job-01"))
			f.placeNative(t, dungeon.NativeMap11ID, "boss", 1, 1, y+1, 1)
			f.moveOK(t, dungeon.DirectionNorth)
			if ids := f.spawnedIDs(); !slices.Equal(ids, monsterIDs(fl.Bosses[byte(sym)])) {
				t.Fatalf("boss %v", ids)
			}
			if !slices.Equal(f.run.ConsumedEvents, []string{string(sym)}) {
				t.Fatalf("flags %v", f.run.ConsumedEvents)
			}
			f.defeatEnemies()
			f.run.PosY = y + 1
			f.rng.intCalls, f.rng.floatCalls = 0, 0
			f.moveOK(t, dungeon.DirectionNorth)
			if len(f.spawned()) != 0 || f.rng.calls() != 0 {
				t.Fatalf("repeat %+v rng=%d", f.run, f.rng.calls())
			}
		})
	}
}

// Only an acting job 43 deciphers H: the roster, fallen included, returns to
// full HP and MP, and one flag covers every H cell.
func TestNativeMap11_RemedyTable(t *testing.T) {
	remedyTable(t, dungeon.NativeMap11ID)
}

// remedyTable checks the H tables shared by map11 and map12 on mapID.
func remedyTable(t *testing.T, mapID string) {
	f := newNativeFixture(t, map11Hero("lead", "job-01"))
	f.chars.chars["medic"] = map11Hero("medic", "job-43")
	f.chars.chars["lead"] = map11Hero("lead", "job-01")
	if err := f.open(t, mapID, 1, "lead", "medic"); err != nil {
		t.Fatal(err)
	}
	f.run.Round = 1
	f.setVitality(t, "medic", 10, 0)

	// The leader's job does not qualify: nothing changes and H stays unspent.
	f.moveTo(1, 6)
	f.moveOK(t, dungeon.DirectionWest)
	if f.member(t, "medic").HP != 10 || len(f.run.ConsumedEvents) != 0 {
		t.Fatalf("leader job 1 deciphered H %+v", f.run)
	}
	f.setVitality(t, "lead", 0, 0) // fallen members are restored too
	f.moveTo(1, 6)
	if err := f.move("medic", dungeon.DirectionEast); err != nil {
		t.Fatal(err)
	}
	l, m := f.member(t, "lead"), f.member(t, "medic")
	if l.HP != l.MaxHP || l.MP != l.MaxMP || m.HP != m.MaxHP || m.MP != m.MaxMP || !slices.Equal(f.run.ConsumedEvents, []string{"H"}) || f.run.PosX != 2 {
		t.Fatalf("remedy %+v", f.run)
	}

	// Another H cell is spent too.
	f.setVitality(t, "lead", 5, 0)
	f.moveTo(1, 9)
	if err := f.move("medic", dungeon.DirectionWest); err != nil {
		t.Fatal(err)
	}
	if f.member(t, "lead").HP != 5 {
		t.Fatalf("second H restored %+v", f.run.Battle.Actors)
	}
}

// Treasure 2/3/4 fire once per symbol.
func TestNativeMap11_TreasureOnce(t *testing.T) {
	for _, tc := range []struct {
		sym  string
		x, y int
		dir  dungeon.Direction
	}{{"2", 1, 0, dungeon.DirectionWest}, {"3", 1, 1, dungeon.DirectionNorth}, {"4", 1, 0, dungeon.DirectionEast}} {
		t.Run(tc.sym, func(t *testing.T) {
			f := newNativeFixture(t, map11Hero("chest", "job-01"))
			f.placeNative(t, dungeon.NativeMap11ID, "chest", 1, tc.x, tc.y, 1)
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

func TestNativeMap11_RoundLimit(t *testing.T) {
	f := newNativeFixture(t, map11Hero("limit", "job-01"))
	f.placeNative(t, dungeon.NativeMap11ID, "limit", 1, 1, 20, 30)
	before := f.snapshot(t)
	if err := f.move("limit", dungeon.DirectionNorth); !errors.Is(err, dungeon.ErrMovementExhausted) || f.rng.calls() != 0 {
		t.Fatalf("limit err=%v rng=%d", err, f.rng.calls())
	}
	if !bytes.Equal(before, f.snapshot(t)) {
		t.Fatalf("rejected move changed state %+v", f.run)
	}
}
