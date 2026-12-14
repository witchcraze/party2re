package dungeon_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// Main floor (map/15/1.cgi), x across, y down; B (0,3), A (2,3), C (4,3),
// stairs 2 (2,0) to _1 and 4 (2,8) to _2:
//
//	00200
//	01010
//	01010
//	B1A1C
//	01010
//	00000
//	11S11
//	11011
//	10401
func map15Hero(id string) corecharacter.Character {
	c := createTestChar(id, 60, 1_000_000, 1, 900) // survives and never wins
	c.JobLevel, c.JobID, c.Stats.MaxMP, c.Stats.MP = 50, "job-01", 900, 900
	return c
}

// newMap15Fixture opens map15 for id at its start after the first advance.
func newMap15Fixture(t *testing.T, id string) *nativeFixture {
	t.Helper()
	f := newNativeFixture(t, map15Hero(id))
	if err := f.open(t, dungeon.NativeMap15ID, 1, id); err != nil {
		t.Fatal(err)
	}
	f.run.Round = 1
	f.rng.ints, f.rng.intCalls, f.rng.floatCalls = nil, 0, 0
	return f
}

// Map15 is listed for leader job level 50; joiners are not gated.
func TestNativeMap15_CatalogAndFloorLimits(t *testing.T) {
	hero := map15Hero("lead")
	hero.JobLevel = 49
	f := newNativeFixture(t, hero)
	for _, level := range []int{49, 50} {
		listed := slices.ContainsFunc(listAt(t, level), func(d dungeon.Dungeon) bool { return d.ID == dungeon.NativeMap15ID })
		if listed != (level == 50) {
			t.Fatalf("job level %d: listed=%t", level, listed)
		}
	}
	if err := f.openRaw(dungeon.NativeMap15ID, hero.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.room.AdmitMemberForTest(t.Context(), f.run, hero.ID); !errors.Is(err, dungeon.ErrJobLevelRequired) {
		t.Fatalf("leader at job level 49: %v", err)
	}
	ally := map15Hero("ally")
	ally.JobLevel = 1
	f.chars.chars[ally.ID] = ally
	hero.JobLevel = 50
	f.chars.chars[hero.ID] = hero
	if err := f.openRaw(dungeon.NativeMap15ID, hero.ID, ally.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range f.run.Roster {
		if err := f.room.AdmitMemberForTest(t.Context(), f.run, id); err != nil {
			t.Fatalf("party with a level-1 joiner: %v", err)
		}
	}
	d := mapDef(t, dungeon.NativeMap15ID)
	if d.RoundLimit != 30 || d.LeaderJobLevel != 50 || d.Initial != 1 || len(d.Variants) != 4 {
		t.Fatalf("map15 %+v", d)
	}
	main := d.Variants[0]
	if main.StartX != 2 || main.StartY != 6 || main.Width != 5 || main.Height != 9 {
		t.Fatalf("main floor geometry %+v", main)
	}
	// Each stair keeps the coordinate and lands on a passage.
	for i, tc := range []struct {
		x, y, limit int
	}{{2, 0, 60}, {2, 8, 50}} {
		fl := d.Variants[i+1]
		if fl.Grid[tc.y][tc.x] != '0' || fl.RoundLimit != tc.limit {
			t.Fatalf("floor %d landing %q, limit %d", i+2, fl.Grid[tc.y][tc.x], fl.RoundLimit)
		}
	}
}

// A–C draw each of outcomes 2, 3, 4 exactly once; a spent trigger is a plain
// passage that redraws nothing.
func TestNativeMap15_ExclusivePool(t *testing.T) {
	f := newMap15Fixture(t, "pool")
	// From (2,4) the top row of the radius-1 view is y=3 with A in the middle.
	tiles := func() []string {
		t.Helper()
		f.moveTo(2, 4)
		view := f.observe("pool")
		if view.Map == nil {
			t.Fatalf("observe %+v", view)
		}
		return view.Map.Tiles[0]
	}
	if got := tiles(); got[1] != "◎" || f.rng.calls() != 0 {
		t.Fatalf("A before use %q, draws %d", got[1], f.rng.calls())
	}
	var drawn []int
	for _, tc := range []struct {
		trigger  byte
		x        int
		ints     []int
		floats   []float64
		monsters []string // distinct source IDs in spawn order
		outcome  int
	}{
		{'A', 2, []int{2}, nil, []string{"nm15-private"}, 4},                                              // last of 234; an ordinary group
		{'B', 0, []int{0}, []float64{0.5}, []string{"nm15-inferno-a", "nm15-blaze", "nm15-inferno-b"}, 2}, // first of 23; second group
		{'C', 4, nil, nil, []string{"nm15-bomb-a", "nm15-bomb-b", "nm15-bomb-c"}, 3},                      // the only one left
	} {
		f.moveTo(tc.x, 4)
		f.rng.ints, f.rng.floats = tc.ints, tc.floats
		f.moveOK(t, dungeon.DirectionNorth)
		drawn = append(drawn, tc.outcome)
		if st := f.map15Outcomes(t); !slices.Equal(st, drawn) {
			t.Fatalf("%c: map state %s", tc.trigger, f.run.MapState)
		}
		if ids := slices.Compact(f.spawnedIDs()); !slices.Equal(ids, tc.monsters) || !slices.Contains(f.run.ConsumedEvents, string(tc.trigger)) {
			t.Fatalf("%c: enemies %v flags %v", tc.trigger, ids, f.run.ConsumedEvents)
		}
		after := slices.Clone(f.run.MapState)
		f.clearEncounter()
		f.moveTo(tc.x, 4)
		f.rng.ints, f.rng.floats = nil, nil
		f.moveOK(t, dungeon.DirectionNorth)
		if len(f.run.Enemies) != 0 || f.rng.calls() != 0 || string(f.run.MapState) != string(after) {
			t.Fatalf("%c repeated: %+v draws %d", tc.trigger, f.run, f.rng.calls())
		}
	}
	if got := tiles(); got[1] != "□" {
		t.Fatalf("A after use %q", got[1])
	}
	raw, err := json.Marshal(f.observe("pool"))
	if err != nil || strings.Contains(string(raw), "outcomes") {
		t.Fatalf("observation leaks map state %s err=%v", raw, err)
	}
}

// Outcome 2 picks the first group when rand(2) < 1.
func TestNativeMap15_FirstGroup(t *testing.T) {
	f := newMap15Fixture(t, "group")
	f.moveTo(2, 4)
	f.rng.ints, f.rng.floats = []int{0}, []float64{0.49}
	f.moveOK(t, dungeon.DirectionNorth)
	if ids := f.spawnedIDs(); !slices.Equal(ids, []string{"nm15-blaze-a", "nm15-inferno", "nm15-blaze-b"}) {
		t.Fatalf("enemies %v", ids)
	}
}

// The stairs move to _1 and _2 at the same coordinate under their limits.
func TestNativeMap15_Stairs(t *testing.T) {
	for _, tc := range []struct {
		fromY   int
		dir     dungeon.Direction
		variant int
		toY     int
		limit   int
	}{{1, dungeon.DirectionNorth, 2, 0, 60}, {7, dungeon.DirectionSouth, 3, 8, 50}} {
		f := newMap15Fixture(t, "stairs")
		if view := f.observe("stairs"); view.Floor != 1 {
			t.Fatalf("main floor %+v", view)
		}
		f.moveTo(2, tc.fromY)
		round := f.run.Round
		f.moveOK(t, tc.dir)
		if r := f.run; len(r.Enemies) != 0 || r.MapVariant != tc.variant || r.PosX != 2 || r.PosY != tc.toY || r.Round != round+1 || r.RoundLimit != tc.limit {
			t.Fatalf("stairs to %d: %+v", tc.variant, r)
		}
		if view := f.observe("stairs"); view.Floor != 2 || view.FloorName != "機兵の砦" {
			t.Fatalf("branch floor %+v", view)
		}
	}
}

// Map15 enemies carry their legacy battle fields (__data.cgi:91–109).
func TestNativeMap15_EnemyFields(t *testing.T) {
	m := mapDef(t, dungeon.NativeMap15ID).Variants[0].Pools[0].Monsters[1]
	a := m.EnemyCombatForTest()
	if m.ID != "nm15-roughneck" || a.Temporary != "null_magic" || !slices.Equal(a.ItemDefinitionIDs, []string{"item-147"}) || a.Jobs.OldJobID != "job-50" {
		t.Fatalf("roughneck %+v %+v", m, a)
	}
}

// _1 (map/15/_1.cgi), x across, y down; E (0,3), D (2,3), F (4,3), walls d
// (2,4), (0,5), (4,5), treasure a (2,5), stairs 3 (2,6) to __1:
//
//	11011
//	00000
//	01010
//	E1D1F
//	01d10
//	d0a0d
//	11311
func TestNativeMap15_NorthPoolOpensWalls(t *testing.T) {
	f := newMap15Fixture(t, "north")
	f.setVitality(t, "north", 1000, 0)
	wallView := func() string {
		t.Helper()
		view := f.observe("north")
		if view.Map == nil {
			t.Fatalf("observe %+v", view)
		}
		return view.Map.Tiles[2][1] // the cell south of (0,4)
	}
	bump := func(open bool) {
		t.Helper()
		f.setFloor(2, 0, 4)
		round, flags := f.run.Round, slices.Clone(f.run.ConsumedEvents)
		want := "■"
		if open {
			want = "□"
		}
		if got := wallView(); got != want {
			t.Fatalf("wall shows %q, want %q", got, want)
		}
		err := f.move("north", dungeon.DirectionSouth)
		wantY, wantRound, draws, face := 4, round, 1, "＞＜" // the closed wall's face
		if open {
			wantY, wantRound, draws, face = 5, round+1, 0, ""
		}
		if err != nil || len(f.run.Enemies) != 0 || f.run.PosY != wantY || f.run.Round != wantRound || f.rng.calls() != draws || f.member(t, "north").Face != face || !slices.Equal(f.run.ConsumedEvents, flags) {
			t.Fatalf("open=%t: y %d round %d/%d, draws %d, flags %v err=%v", open, f.run.PosY, f.run.Round, round, f.rng.calls(), f.run.ConsumedEvents, err)
		}
	}
	bump(false)
	var drawn []int
	for _, tc := range []struct {
		trigger  byte
		x        int
		ints     []int
		monsters []string
		outcome  int
	}{
		{'D', 2, []int{2}, nil, 7}, // last of 567: recovery
		{'E', 0, []int{0}, []string{"nm15-cyber-armor-a", "nm15-grand-hazard", "nm15-cyber-armor-b"}, 5},   // first of 56: the boss opens the walls
		{'F', 4, nil, []string{"nm15-shielded-bomb-a", "nm15-shielded-bomb-b", "nm15-shielded-bomb-c"}, 6}, // the only one left
	} {
		if !slices.Contains(drawn, 5) {
			bump(false)
		}
		f.setFloor(2, tc.x, 2)
		f.rng.ints = tc.ints
		f.moveOK(t, dungeon.DirectionSouth)
		drawn = append(drawn, tc.outcome)
		if st := f.map15Outcomes(t); !slices.Equal(st, drawn) || !slices.Contains(f.run.ConsumedEvents, string(tc.trigger)) {
			t.Fatalf("%c: state %s flags %v", tc.trigger, f.run.MapState, f.run.ConsumedEvents)
		}
		if tc.monsters == nil {
			hero := f.member(t, "north")
			if len(f.run.Enemies) != 0 || hero.HP <= 1000 || hero.MP <= 0 || hero.HP > 1000+121 || hero.MP > 121 {
				t.Fatalf("recovery 100 gave HP %d MP %d", hero.HP, hero.MP)
			}
		} else if ids := f.spawnedIDs(); !slices.Equal(ids, tc.monsters) {
			t.Fatalf("%c: enemies %v", tc.trigger, ids)
		}
		f.clearEncounter()
		f.setVitality(t, "north", 1_000_000, 900)
	}
	bump(true)
	f.setFloor(2, 2, 5)
	f.moveOK(t, dungeon.DirectionSouth)
	if r := f.run; len(r.Enemies) != 0 || r.MapVariant != 4 || r.PosX != 2 || r.PosY != 6 || r.RoundLimit != 90 {
		t.Fatalf("stairs to __1: %+v", r)
	}
	if view := f.observe("north"); view.Floor != 3 || view.FloorName != "機兵の砦" {
		t.Fatalf("final floor %+v", view)
	}
}

// __1 (map/15/__1.cgi): w (1,1), z (2,1), v (3,1), X (2,2), G (2,4), landing (2,6).
func TestNativeMap15_FinalFloor(t *testing.T) {
	f := newMap15Fixture(t, "final")
	f.setFloor(4, 2, 6)
	f.setVitality(t, "final", 1000, 0)
	north := func() {
		t.Helper()
		f.moveOK(t, dungeon.DirectionNorth)
	}
	f.rng.floats = []float64{0} // would spawn on an ordinary passage
	if north(); len(f.run.Enemies) != 0 || f.rng.floatCalls != 0 {
		t.Fatal("__1 passage rolled a spawn")
	}
	f.rng.floats = nil
	north() // G
	if healed := f.member(t, "final"); healed.HP <= 1000+270 || healed.MP <= 270 {
		t.Fatalf("recovery 300 gave HP %d MP %d", healed.HP, healed.MP)
	}
	f.setVitality(t, "final", 1000, 0)
	f.setFloor(4, 2, 5)
	if north(); f.member(t, "final").HP != 1000 {
		t.Fatalf("G healed twice: HP %d", f.member(t, "final").HP)
	}
	north() // (2,3)
	f.setVitality(t, "final", 1_000_000, 900)
	north()
	if ids := f.spawnedIDs(); !slices.Equal(ids, []string{"nm15-triangle-shield-a", "nm15-core", "nm15-triangle-shield-b"}) {
		t.Fatalf("X enemies %v", ids)
	}
	bossState := slices.Clone(f.run.MapState)
	f.clearEncounter()
	north()
	if len(f.run.Boxes) != 1 || string(f.run.MapState) != string(bossState) {
		t.Fatalf("z chests %+v state %s", f.run.Boxes, f.run.MapState)
	}
	f.clearEncounter()
	if f.moveOK(t, dungeon.DirectionWest); len(f.run.Boxes) == 0 { // w
		t.Fatalf("w %+v", f.run)
	}
}

// The fixed treasure counts every player, fallen included, and ignores job 78.
func TestNativeMap15_FixedTreasureCountsFallen(t *testing.T) {
	lead := map15Hero("lead")
	lead.JobID = "job-78"
	f := newNativeFixture(t, lead)
	f.chars.chars["ally"] = map15Hero("ally")
	f.startNativeParty(t, dungeon.NativeMap15ID, 1, 2, 6)
	f.setFloor(4, 2, 2)
	f.setVitality(t, "ally", 0, 0)
	f.moveOK(t, dungeon.DirectionNorth)
	if len(f.run.Boxes) != 2 {
		t.Fatalf("chests %+v", f.run.Boxes)
	}
}

// A closed wall refunds the round, but the pre-move reset has already revived
// a fallen member through item 188 (vs_dungeon.cgi:93–96, _1.cgi:30–37).
func TestNativeMap15_ClosedWallStillRunsPreMoveReset(t *testing.T) {
	f := newNativeFixture(t, map15Hero("lead"))
	f.chars.chars["mover"] = map15Hero("mover")
	f.items["mover"] = []string{"item-188"}
	if err := f.open(t, dungeon.NativeMap15ID, 1, "lead", "mover"); err != nil {
		t.Fatal(err)
	}
	f.run.Round = 5
	f.setVitality(t, "lead", 0, 0)
	f.setFloor(2, 0, 4)
	f.rng.floats = []float64{0.49} // the revival roll succeeds
	if err := f.move("mover", dungeon.DirectionSouth); err != nil {
		t.Fatal(err)
	}
	if r := f.run; r.PosX != 0 || r.PosY != 4 || r.Round != 5 || f.member(t, "lead").HP <= 0 {
		t.Fatalf("closed wall: (%d,%d) round %d, lead HP %d", r.PosX, r.PosY, r.Round, f.member(t, "lead").HP)
	}
}

// _2 (map/15/_2.cgi): z (2,1), Y (2,3), walls d (1,4), (3,4), treasures j (1,5),
// k (3,5), bosses J (1,7), K (3,7), landing (2,8):
//
//	11111
//	11z11
//	11011
//	10Y01
//	1d1d1
//	1j1k1
//	10101
//	1J1K1
//	10001
func TestNativeMap15_SouthBranch(t *testing.T) {
	f := newMap15Fixture(t, "south")
	clear := func() {
		t.Helper()
		f.clearEncounter()
		f.setVitality(t, "south", 1_000_000, 900)
	}
	step := func(dir dungeon.Direction, floats []float64) {
		t.Helper()
		f.rng.floats, f.rng.intCalls, f.rng.floatCalls = floats, 0, 0
		f.moveOK(t, dir)
	}
	f.walkMap14(t, "SSW") // Start → stairs 4 → _2 (1,8)
	if f.run.MapVariant != 3 || f.run.RoundLimit != 50 {
		t.Fatalf("not on _2: %+v", f.run)
	}
	// J first: kill k (0.5), walls stay shut (0.5), group 2 (0.49, 0.5).
	step(dungeon.DirectionNorth, []float64{0.5, 0.5, 0.49, 0.5})
	jRound := f.run.Round
	if f.map15State(t) != (map15TestState{Killed: "k"}) || !slices.Equal(f.spawnedIDs(), []string{"nm15-inferno-2-a", "nm15-blaze-2", "nm15-inferno-2-b"}) {
		t.Fatalf("J: flags %+v enemies %v", f.map15State(t), f.spawnedIDs())
	}
	clear()
	step(dungeon.DirectionNorth, nil)
	if step(dungeon.DirectionNorth, nil); len(f.run.Boxes) == 0 { // live j
		t.Fatalf("live j %+v", f.run)
	}
	clear()
	if step(dungeon.DirectionNorth, nil); f.run.PosY != 5 || f.run.Round != jRound+2 {
		t.Fatalf("closed wall let the party through: %+v", f.run)
	}
	f.setFloor(3, 3, 6)
	if view := f.observe("south"); view.Map.Tiles[0][1] != "□" || view.Map.Tiles[2][1] != "◎" {
		t.Fatalf("killed k / unused K view %+v", view.Map)
	}
	// K second: no kill draw, walls open without a draw, group 4 (0.5, 0.5).
	f.setFloor(3, 3, 8)
	step(dungeon.DirectionNorth, []float64{0.5, 0.5})
	if f.map15State(t) != (map15TestState{Killed: "k", SouthOpen: true}) || !slices.Equal(f.spawnedIDs(), []string{"nm15-sky-slaughter-2"}) {
		t.Fatalf("K: flags %+v enemies %v", f.map15State(t), f.spawnedIDs())
	}
	clear()
	step(dungeon.DirectionNorth, nil)
	if step(dungeon.DirectionNorth, nil); len(f.run.Boxes) != 0 || f.run.PosY != 5 {
		t.Fatalf("killed k fired: %+v", f.run)
	}
	if step(dungeon.DirectionNorth, nil); f.run.PosY != 4 {
		t.Fatalf("open wall blocked: %+v", f.run)
	}
	step(dungeon.DirectionNorth, nil)
	step(dungeon.DirectionWest, nil)
	if f.map15State(t) != (map15TestState{Killed: "k", SouthOpen: true}) || !slices.Equal(f.spawnedIDs(), []string{"nm15-triangle-shield-2-a", "nm15-devil-panzer", "nm15-triangle-shield-2-b"}) {
		t.Fatalf("Y: flags %+v enemies %v", f.map15State(t), f.spawnedIDs())
	}
	clear()
	step(dungeon.DirectionNorth, nil)
	if step(dungeon.DirectionNorth, nil); len(f.run.Boxes) == 0 { // z
		t.Fatalf("z %+v", f.run)
	}
}

// The first boss event's draws: which treasure dies, whether the walls open,
// and the group, in legacy order.
func TestNativeMap15_FirstCrossBossDraws(t *testing.T) {
	for _, tc := range []struct {
		floats   []float64
		state    map15TestState
		monsters []string
	}{
		{[]float64{0.49, 0.49, 0.49, 0.49}, map15TestState{Killed: "j", SouthOpen: true}, []string{"nm15-gia-hollow-a", "nm15-grand-hazard-2", "nm15-gia-hollow-b"}},
		{[]float64{0.5, 0.5, 0.5, 0.49}, map15TestState{Killed: "k"}, []string{"nm15-private-a", "nm15-private-b", "nm15-cyber-armor-2-b", "nm15-private-c", "nm15-private-d"}},
	} {
		f := newMap15Fixture(t, "cross")
		f.setFloor(3, 3, 8)
		f.rng.floats = tc.floats
		f.moveOK(t, dungeon.DirectionNorth)
		if st := f.map15State(t); st != tc.state || !slices.Equal(f.spawnedIDs(), tc.monsters) {
			t.Fatalf("draws %v: state %+v enemies %v", tc.floats, st, f.spawnedIDs())
		}
	}
}

// map15TestState mirrors the saved map15 run state apart from its outcomes.
type map15TestState struct {
	Killed    string `json:"killed"`
	SouthOpen bool   `json:"south_open"`
}

func (f *nativeFixture) map15State(t *testing.T) map15TestState {
	t.Helper()
	var st map15TestState
	if len(f.run.MapState) > 0 {
		if err := json.Unmarshal(f.run.MapState, &st); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func (f *nativeFixture) map15Outcomes(t *testing.T) []int {
	t.Helper()
	var st struct {
		Outcomes []int `json:"outcomes"`
	}
	if err := json.Unmarshal(f.run.MapState, &st); err != nil {
		t.Fatal(err)
	}
	return st.Outcomes
}
