package dungeon_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/dungeon"
)

// place opens map0 variant 1 for id and then sets position and round:
//
//	00002
//	11B11
//	00000
//	I1110
//	00S00
func (f *nativeFixture) place(t *testing.T, id string, x, y, round int) {
	t.Helper()
	f.placeNative(t, dungeon.NativeMap0ID, id, 1, x, y, round)
}

// moves lists the direction choices offered to actor.
func (f *nativeFixture) moves(actor string) []string {
	var out []string
	for _, c := range f.room.ChoicesForTest(f.run, actor) {
		switch dungeon.Direction(c.Action) {
		case dungeon.DirectionNorth, dungeon.DirectionSouth, dungeon.DirectionEast, dungeon.DirectionWest:
			out = append(out, c.Action)
		}
	}
	return out
}

var allDirections = []dungeon.Direction{dungeon.DirectionNorth, dungeon.DirectionSouth, dungeon.DirectionEast, dungeon.DirectionWest}

func TestNativeMap0_LayoutsMatchLegacy(t *testing.T) {
	// Raw map/0/1.cgi–6.cgi grids, in variant order.
	legacy := []string{
		"00002 11B11 00000 I1110 00S00",
		"00002 11B11 00000 0111I 00S00",
		"0I002 01B11 0I000 01110 00S00",
		"01002 01B11 0I000 01110 00S00",
		"20000 11B11 00000 11110 00S00",
		"20000 11B11 00000 01111 00S00",
	}
	nativeCells := strings.NewReplacer("I", "H", "2", "C")
	d := mapDef(t, dungeon.NativeMap0ID)
	if d.RoundLimit != 20 || len(d.Variants) != len(legacy) {
		t.Fatalf("limit=%d variants=%d", d.RoundLimit, len(d.Variants))
	}
	for i, f := range d.Variants {
		want := strings.Fields(nativeCells.Replace(legacy[i]))
		if !slices.Equal(f.Grid, want) || f.Width != 5 || f.Height != 5 {
			t.Fatalf("variant %d grid %v (%dx%d), want %v (5x5)", i+1, f.Grid, f.Width, f.Height, want)
		}
		if hidden := len(cellOf(f, 'H')) > 0; hidden != (i < 4) {
			t.Fatalf("variant %d hidden passage presence %v", i+1, hidden)
		}
		if f.Grid[f.StartY][f.StartX] != 'S' || len(f.Pools) != 2 {
			t.Fatalf("variant %d start/content invalid", i+1)
		}
	}
	// Listing never discloses variant grids or hidden passages.
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), d.Variants[0].Grid[1]) || strings.Contains(string(b), "variants") {
		t.Fatalf("native definition leaked layout: %s", b)
	}
}

func TestNativeMap0_OpenSelectsVariantAtRoundZero(t *testing.T) {
	f := newNativeFixture(t, strongHero("start"))
	if err := f.open(t, dungeon.NativeMap0ID, 4, "start"); err != nil {
		t.Fatal(err)
	}
	v4 := mapDef(t, dungeon.NativeMap0ID).Variants[3]
	if r := f.run; r.PosX != v4.StartX || r.PosY != v4.StartY || r.Round != 0 || r.RoundLimit != 20 || len(r.ConsumedEvents) != 0 || len(r.Enemies) != 0 {
		t.Fatalf("open state %+v", r)
	}
	if err := f.room.AdvanceForTest(t.Context(), f.run, "start"); err != nil {
		t.Fatal(err)
	}
	before := f.snapshot(t)
	if obs := f.observe("start"); obs.Round != 1 || obs.RoundLimit != 20 || len(f.moves("start")) != 4 {
		t.Fatalf("observation %+v moves %v", obs, f.moves("start"))
	}
	if !bytes.Equal(before, f.snapshot(t)) {
		t.Fatal("observation changed the run")
	}
}

func TestNativeMap0_RoundLimitAndWalls(t *testing.T) {
	f := newNativeFixture(t, strongHero("limit"))
	f.place(t, "limit", 3, 0, 19)

	// A wall/bound spends no round and draws nothing.
	before := f.snapshot(t)
	if err := f.move("limit", dungeon.DirectionSouth); !errors.Is(err, dungeon.ErrImpassableWall) {
		t.Fatalf("wall move err=%v", err)
	}
	if !bytes.Equal(before, f.snapshot(t)) || f.rng.calls() != 0 {
		t.Fatalf("wall changed state %+v rng=%d", f.run, f.rng.calls())
	}

	// Round 19 → 20 dispatches the destination (the treasure trigger).
	f.moveOK(t, dungeon.DirectionEast)
	if len(f.run.Boxes) != 1 || f.run.Round != 20 {
		t.Fatalf("round 20 step %+v", f.run)
	}

	// Release the chest so only the limit applies, then every move rejects unchanged.
	f.openBoxes()
	f.rng.intCalls, f.rng.floatCalls = 0, 0
	before = f.snapshot(t)
	for _, dir := range allDirections {
		if err := f.move("limit", dir); !errors.Is(err, dungeon.ErrMovementExhausted) {
			t.Fatalf("%s at limit err=%v", dir, err)
		}
	}
	if !bytes.Equal(before, f.snapshot(t)) || f.run.PosX != 4 || f.run.PosY != 0 || len(f.run.ConsumedEvents) != 1 || f.rng.calls() != 0 {
		t.Fatalf("limit rejection changed state %+v rng=%d", f.run, f.rng.calls())
	}
}

func TestNativeMap0_PassageEncounterBoundary(t *testing.T) {
	for _, tc := range []struct {
		name  string
		half  float64 // Float64 sample; r = 2 × sample
		spawn bool
	}{
		{"zero", 0, true},
		{"just below one", 0.4999999, true},
		{"exactly one", 0.5, true},
		{"just above one", 0.5000001, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeFixture(t, strongHero("pass"))
			f.place(t, "pass", 0, 0, 1)
			f.rng.floats = []float64{tc.half}
			f.moveOK(t, dungeon.DirectionEast)
			if spawned := len(f.spawned()) > 0; spawned != tc.spawn {
				t.Fatalf("spawned=%v run=%+v", spawned, f.run)
			}
			if !tc.spawn && f.rng.calls() != 1 {
				t.Fatalf("non-spawn draws=%d", f.rng.calls())
			}
			if f.run.PosX != 1 || f.run.Round != 2 {
				t.Fatalf("passage step %+v", f.run)
			}
		})
	}
}

func TestNativeMap0_NonPassageEventsDrawNoPassageRNG(t *testing.T) {
	for _, tc := range []struct {
		name     string
		x, y     int
		dir      dungeon.Direction
		consumed []string
	}{
		{"start", 3, 4, dungeon.DirectionWest, nil},
		{"hidden", 0, 4, dungeon.DirectionNorth, nil},
		{"consumed treasure", 3, 0, dungeon.DirectionEast, []string{"C:4:0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeFixture(t, strongHero("quiet"))
			f.place(t, "quiet", tc.x, tc.y, 5)
			f.run.ConsumedEvents = tc.consumed
			f.moveOK(t, tc.dir)
			if len(f.run.Enemies) != 0 || len(f.run.Boxes) != 0 || f.rng.calls() != 0 || f.run.Round != 6 {
				t.Fatalf("run %+v rng=%d", f.run, f.rng.calls())
			}
		})
	}
}

func TestNativeMap0_TreasureBlocksMovementUntilEveryChestIsOpened(t *testing.T) {
	f := newNativeFixture(t, strongHero("chest"))
	f.place(t, "chest", 3, 0, 3)

	f.moveOK(t, dungeon.DirectionEast)
	if len(f.run.Boxes) != 1 || !slices.Equal(f.run.ConsumedEvents, []string{"C:4:0"}) || f.run.Round != 4 {
		t.Fatalf("treasure trigger %+v", f.run)
	}

	assertBlocked := func(label string) {
		t.Helper()
		f.rng.intCalls, f.rng.floatCalls = 0, 0
		before := f.snapshot(t)
		if moves := f.moves("chest"); len(moves) != 0 {
			t.Fatalf("%s: moves %v", label, moves)
		}
		for _, dir := range allDirections {
			if err := f.move("chest", dir); !errors.Is(err, dungeon.ErrCombatActive) {
				t.Fatalf("%s: %s err=%v", label, dir, err)
			}
		}
		if !bytes.Equal(before, f.snapshot(t)) || f.rng.calls() != 0 {
			t.Fatalf("%s: rejection changed state %+v rng=%d", label, f.run, f.rng.calls())
		}
	}
	assertBlocked("single chest")

	// Partial opening of several chests still blocks; the last one releases.
	f.run.Boxes = append(f.run.Boxes, f.run.Boxes[0])
	f.run.Boxes[0].OpenedBy = "chest"
	assertBlocked("partially opened")
	f.openBoxes()
	f.moveOK(t, dungeon.DirectionWest)
	if len(f.run.Boxes) != 0 || f.run.PosX != 3 || f.run.Round != 5 {
		t.Fatalf("released move %+v", f.run)
	}

	// Revisiting never regenerates the treasure.
	f.rng.floats = []float64{0.99}
	f.moveOK(t, dungeon.DirectionEast)
	if len(f.run.Boxes) != 0 || len(f.run.ConsumedEvents) != 1 {
		t.Fatalf("revisit %+v", f.run)
	}
}

func TestNativeMap0_TreasureCountFollowsLivingRosterAndJob78(t *testing.T) {
	lead := strongHero("hunter")
	lead.JobID = "job-78"
	f := newNativeFixture(t, lead)
	f.chars.chars["mate"] = strongHero("mate")
	f.chars.chars["fallen"] = strongHero("fallen")
	if err := f.open(t, dungeon.NativeMap0ID, 1, "hunter", "mate", "fallen"); err != nil {
		t.Fatal(err)
	}
	f.run.PosX, f.run.PosY, f.run.Round = 3, 0, 1
	f.member(t, "fallen").HP = 0
	f.rng.ints = []int{0, 1} // the request's stage, then job 78: 1 + rand(2) = 2 extra
	f.moveOK(t, dungeon.DirectionEast)
	if got := len(f.run.Boxes); got != 4 {
		t.Fatalf("chests=%d, want 2 living + 2", got)
	}
}

// The boss spawns once on entry, spending the move's round, and blocks moves
// until the host's combat fells it; a revisit spawns nothing.
func TestNativeMap0_BossTriggersOnce(t *testing.T) {
	f := newNativeFixture(t, strongHero("boss"))
	f.place(t, "boss", 2, 2, 4)
	boss := mapDef(t, dungeon.NativeMap0ID).Variants[0].Pools[0].Bosses[0]

	f.moveOK(t, dungeon.DirectionNorth)
	if got := f.spawned(); !slices.Equal(got, []string{boss.Name}) || f.run.PosX != 2 || f.run.PosY != 1 || f.run.Round != 5 ||
		!slices.Equal(f.run.ConsumedEvents, []string{"B:2:1"}) {
		t.Fatalf("boss trigger %v %+v", got, f.run)
	}
	if moves := f.moves("boss"); len(moves) != 0 {
		t.Fatalf("boss combat offers moves %v", moves)
	}
	f.defeatEnemies()
	f.moveOK(t, dungeon.DirectionSouth)
	f.moveOK(t, dungeon.DirectionNorth)
	if len(f.run.Enemies) != 0 {
		t.Fatalf("boss revisit %+v", f.run)
	}
}

func TestNativeMap0_HiddenPassageAlwaysLooksLikeAWall(t *testing.T) {
	f := newNativeFixture(t, strongHero("seek"))
	f.place(t, "seek", 0, 4, 2)
	observe := func() [][]string {
		t.Helper()
		before := f.snapshot(t)
		view := f.observe("seek")
		b, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		for _, leak := range []string{"variant", "consumed", "H:", "grid", "chests"} {
			if strings.Contains(string(b), leak) {
				t.Fatalf("observation leaked %q: %s", leak, b)
			}
		}
		if !bytes.Equal(before, f.snapshot(t)) {
			t.Fatal("observation mutated the run")
		}
		return view.Map.Tiles
	}
	// Radius 1 around (0,4): the row below is out of bounds and (0,3) is hidden.
	if tiles := observe(); tiles[2][1] != "■" || tiles[0][1] != "■" || tiles[1][1] != "●" {
		t.Fatalf("before traversal %v", tiles)
	}
	if err := f.move("seek", dungeon.DirectionNorth); err != nil {
		t.Fatalf("hidden passage is traversable: %v", err)
	}
	if tiles := observe(); tiles[1][1] != "●" || tiles[0][1] != "□" {
		t.Fatalf("on hidden passage %v", tiles)
	}
	f.moveOK(t, dungeon.DirectionNorth)
	if tiles := observe(); tiles[2][1] != "■" {
		t.Fatalf("after traversal %v", tiles)
	}
}
