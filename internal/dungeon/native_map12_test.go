package dungeon_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/dungeon"
)

// map/12/1.cgi has map11's layout: bosses at (1, 3·k) for A..F, H flanking B..F.
func TestNativeMap12_Catalog(t *testing.T) {
	d := mapDef(t, dungeon.NativeMap12ID)
	if d.RoundLimit != 30 || d.LeaderJobLevel != 25 || len(d.Variants) != 1 {
		t.Fatalf("map12 catalog %+v", d)
	}
	fl := d.Variants[0]
	if fl.Width != 3 || fl.Height != 22 || fl.StartX != 1 || fl.StartY != 21 || len(fl.Pools[0].Monsters) != 5 {
		t.Fatalf("geometry %+v", fl)
	}
	for sym, stage := range map[byte]string{'C': "ordinary-13-", 'D': "ordinary-18-", 'E': "ordinary-12-", 'F': "ordinary-10-"} {
		if !strings.HasPrefix(fl.Bosses[sym][0].ID, stage) {
			t.Errorf("%c boss %q, want stage %s", sym, fl.Bosses[sym][0].ID, stage)
		}
	}
	// A (get_boss_data2) and B (get_boss_data) have different groups.
	if !slices.Contains(monsterIDs(fl.Bosses['A']), "nm12-diabolos-a") || !slices.Contains(monsterIDs(fl.Bosses['B']), "nm12-diabolos-b") {
		t.Errorf("A %v B %v", monsterIDs(fl.Bosses['A']), monsterIDs(fl.Bosses['B']))
	}
}

// Each boss fires once with its own binding; re-entry draws nothing.
func TestNativeMap12_BossBindingsFireOnce(t *testing.T) {
	fl := mapDef(t, dungeon.NativeMap12ID).Variants[0]
	for i, sym := range "ABCDEF" {
		t.Run(string(sym), func(t *testing.T) {
			y := 3 * (i + 1)
			f := newNativeFixture(t, map11Hero("boss", "job-01"))
			f.placeNative(t, dungeon.NativeMap12ID, "boss", 1, 1, y+1, 1)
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

func TestNativeMap12_RemedyTable(t *testing.T) {
	remedyTable(t, dungeon.NativeMap12ID)
}

// Treasure 2/3/4 fire once per symbol.
func TestNativeMap12_TreasureOnce(t *testing.T) {
	for _, tc := range []struct {
		sym  string
		x, y int
		dir  dungeon.Direction
	}{{"2", 1, 0, dungeon.DirectionWest}, {"3", 1, 1, dungeon.DirectionNorth}, {"4", 1, 0, dungeon.DirectionEast}} {
		t.Run(tc.sym, func(t *testing.T) {
			f := newNativeFixture(t, map11Hero("chest", "job-01"))
			f.placeNative(t, dungeon.NativeMap12ID, "chest", 1, tc.x, tc.y, 1)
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

func TestNativeMap12_RoundLimit(t *testing.T) {
	f := newNativeFixture(t, map11Hero("limit", "job-01"))
	f.placeNative(t, dungeon.NativeMap12ID, "limit", 1, 1, 20, 30)
	before := f.snapshot(t)
	if err := f.move("limit", dungeon.DirectionNorth); !errors.Is(err, dungeon.ErrMovementExhausted) || f.rng.calls() != 0 {
		t.Fatalf("limit err=%v rng=%d", err, f.rng.calls())
	}
	if !bytes.Equal(before, f.snapshot(t)) {
		t.Fatalf("rejected move changed state %+v", f.run)
	}
}
