package dungeon_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// Map16 main floor (map/16/1.cgi), x across, y down: S (3,6); D (3,1) above
// d (3,2); C (7,3) above c (7,4); B (6,8) below b (6,7); X (1,4) above stairs
// 2 (1,5). Spring floor _1 (variant 2): landing (1,5) west of Y (2,5); springs
// R at (4,0), (7,5), (3,8); E (4,3) west of e (5,3).
func map16Hero(id string) corecharacter.Character {
	c := createTestChar(id, 60, 1_000_000, 1, 900) // survives and never wins
	c.JobID, c.Stats.MaxMP = "job-01", 900
	return c
}

// map16Monday is a Monday in JST.
var map16Monday = time.Date(2026, 11, 30, 12, 0, 0, 0, timer.JST)

// newMap16Fixture opens map16 for id at its start after the
// first advance, with the room clock at now and a fresh once quota.
func newMap16Fixture(t *testing.T, id string, now time.Time) *nativeFixture {
	t.Helper()
	f := newNativeFixture(t, map16Hero(id), withQuota, func(c *dungeon.RunConfig) { c.Clock = clockAt(now) })
	if err := f.open(t, dungeon.NativeMap16ID, 1, id); err != nil {
		t.Fatal(err)
	}
	f.run.Round = 1
	f.rng.ints, f.rng.floats, f.rng.intCalls, f.rng.floatCalls = nil, nil, 0, 0
	return f
}

type map16State struct {
	Site       string   `json:"site,omitempty"`
	SpringUsed bool     `json:"spring_used,omitempty"`
	Kinds      []string `json:"kinds,omitempty"`
	Depleted   []string `json:"depleted,omitempty"`
	Gate       bool     `json:"gate,omitempty"`
}

func (f *nativeFixture) map16State(t *testing.T) (st map16State) {
	t.Helper()
	if len(f.run.MapState) > 0 {
		if err := json.Unmarshal(f.run.MapState, &st); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func (f *nativeFixture) setMap16State(t *testing.T, st map16State, round int) {
	t.Helper()
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	f.run.MapState, f.run.Round = raw, round
}

// Map16 is listed at any job level while the viewer's once quota is free
// (quest.cgi:1224–1228), and a lobby on it claims the quota; every floor of
// the transcription is 8×9 and the first two are fully reachable.
func TestNativeMap16_ListedOnceAndLayout(t *testing.T) {
	hero := map16Hero("lead")
	f := newNativeFixture(t, hero, withQuota)
	listed := func() bool {
		t.Helper()
		maps, err := f.room.ListDungeons(t.Context(), hero)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(maps, func(d dungeon.Dungeon) bool { return d.ID == dungeon.NativeMap16ID })
	}
	if !listed() {
		t.Fatal("map16 hidden at job level 0 with a free quota")
	}
	if d, err := f.room.AdmitLeader(dungeon.NativeMap16ID, hero); err != nil || !d.Once {
		t.Fatalf("lobby admission once=%v err=%v", d.Once, err)
	}
	if err := f.openRaw(dungeon.NativeMap16ID, hero.ID); err != nil {
		t.Fatal(err)
	}
	if listed() {
		t.Fatal("map16 listed after its start claimed the quota")
	}
	d := mapDef(t, dungeon.NativeMap16ID)
	if d.RoundLimit != 150 || d.Initial != 1 || d.LeaderJobLevel != 0 || len(d.Variants) != 4 {
		t.Fatalf("map16 %+v", d)
	}
	for i, fl := range d.Variants {
		if fl.Width != 8 || fl.Height != 9 || fl.RoundLimit != 0 {
			t.Fatalf("floor %d geometry %dx%d limit %d", i+1, fl.Width, fl.Height, fl.RoundLimit)
		}
	}
	main, spring := d.Variants[0], d.Variants[1]
	if main.StartX != 3 || main.StartY != 6 || spring.Grid[5][1] != '0' {
		t.Fatalf("start (%d,%d), _1 landing %q", main.StartX, main.StartY, spring.Grid[5][1])
	}
	spring.StartX, spring.StartY = 1, 5
	for _, fl := range []dungeon.Floor{main, spring} {
		seen := reachable(fl, true)
		for y, row := range fl.Grid {
			for x := range len(row) {
				if row[x] != '1' && !seen[[2]int{x, y}] {
					t.Fatalf("(%d,%d) %q unreachable", x, y, row[x])
				}
			}
		}
	}
}

// Main-floor 0 and the approaches spawn at 1/2 from _data.cgi; X spawns an
// ordinary crystal-rock group once.
func TestNativeMap16_MainFloorEncounters(t *testing.T) {
	for _, tc := range []struct {
		name      string
		from      [2]int
		dir       dungeon.Direction
		r         float64
		wantSpawn bool
	}{
		{"0 boundary", [2]int{3, 6}, dungeon.DirectionNorth, 0.5, true},
		{"0 above", [2]int{3, 6}, dungeon.DirectionNorth, 0.5001, false},
		{"b boundary", [2]int{5, 7}, dungeon.DirectionEast, 0.5, true},
		{"d above", [2]int{3, 3}, dungeon.DirectionNorth, 0.5001, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newMap16Fixture(t, "main", map16Monday)
			f.moveTo(tc.from[0], tc.from[1])
			f.rng.floats, f.rng.ints = []float64{tc.r}, []int{0}
			f.moveOK(t, tc.dir)
			if ids := f.spawnedIDs(); (len(ids) > 0) != tc.wantSpawn || len(ids) > 0 && ids[0] != "nm16-night-bat" {
				t.Fatalf("spawned %v, want spawn %t", ids, tc.wantSpawn)
			}
		})
	}
	f := newMap16Fixture(t, "x", map16Monday)
	f.moveTo(2, 4)
	f.rng.floats = []float64{0.99, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0} // size int(0.99 × 3.1) + 1 = 4
	f.moveOK(t, dungeon.DirectionWest)
	if ids := f.spawnedIDs(); len(ids) != 4 || !slices.Contains(f.run.ConsumedEvents, "X") {
		t.Fatalf("X: enemies %v consumed %v", ids, f.run.ConsumedEvents)
	}
	for _, id := range f.spawnedIDs() {
		if id != "nm16-crystal-rock" {
			t.Fatalf("X spawned %s", id)
		}
	}
	f.consume()
	f.moveTo(2, 4)
	f.rng.floats = []float64{0}
	if f.moveOK(t, dungeon.DirectionWest); len(f.run.Enemies) != 0 || f.rng.calls() != 0 {
		t.Fatalf("spent X drew %d: %+v", f.rng.calls(), f.run)
	}
	// The stairs below X lead to _1 at the same coordinate, dispatching nothing.
	round := f.run.Round
	if f.moveOK(t, dungeon.DirectionSouth); f.run.MapVariant != 2 || f.run.PosX != 1 || f.run.PosY != 5 || f.run.Round != round+1 || len(f.run.Enemies) != 0 || f.run.RoundLimit != 150 {
		t.Fatalf("stairs: %+v", f.run)
	}
	if err := f.move("x", dungeon.DirectionWest); err != nil || f.run.PosX != 1 || f.run.Round != round+1 {
		t.Fatalf("landing west err=%v", err)
	}
}

// Entering a site activates it and its approach clears it, on both floors.
func TestNativeMap16_SiteFlag(t *testing.T) {
	f := newMap16Fixture(t, "site", map16Monday)
	if st := f.map16State(t); st.Site != "" {
		t.Fatalf("site at open %q", st.Site)
	}
	f.moveTo(6, 7)
	if f.moveOK(t, dungeon.DirectionSouth); f.map16State(t).Site != "B" || len(f.run.Enemies) != 0 {
		t.Fatalf("B: state %s %+v", f.run.MapState, f.run)
	}
	if f.moveOK(t, dungeon.DirectionNorth); f.map16State(t).Site != "" {
		t.Fatal("b kept the site")
	}
	f.setFloor(2, 5, 3)
	if f.moveOK(t, dungeon.DirectionWest); f.map16State(t).Site != "E" {
		t.Fatal("E did not activate")
	}
	if f.moveOK(t, dungeon.DirectionEast); f.map16State(t).Site != "" {
		t.Fatal("e kept the site")
	}
}

// _1's 0 spawns at 1/3 before Y; after Y, at 1/6 a gem boss of an unrecorded
// kind, an ordinary group once all are recorded, else a spawn at 1/3.
func TestNativeMap16_SpringFloorField(t *testing.T) {
	all := []string{"i", "j", "k", "l", "m", "n"}
	for _, tc := range []struct {
		name   string
		y      bool
		kinds  []string
		floats []float64
		ints   []int
		want   string
		after  []string // nil: the kinds stay as given
	}{
		{"before Y boundary", false, nil, []float64{0.3333}, []int{0}, "nm16-black-dragon", nil},
		{"before Y above", false, nil, []float64{0.3334}, nil, "", nil},
		{"gem boss", true, nil, []float64{0.1666}, []int{3}, "nm16-emerald-demon", []string{"l"}},
		{"gem boss skips recorded", true, []string{"i", "j", "k", "l", "m"}, []float64{0}, []int{4}, "nm16-amethyst-demon", all},
		{"all recorded", true, all, []float64{0}, []int{0}, "nm16-black-dragon", all},
		{"after Y group", true, nil, []float64{0.1667, 0.3333}, []int{0}, "nm16-black-dragon", nil},
		{"after Y none", true, nil, []float64{0.1667, 0.3334}, nil, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newMap16Fixture(t, "field", map16Monday)
			f.setFloor(2, 2, 4)
			if tc.y {
				f.consume("Y")
			}
			f.setMap16State(t, map16State{Kinds: tc.kinds}, 10)
			f.rng.floats, f.rng.ints = tc.floats, tc.ints
			f.moveOK(t, dungeon.DirectionNorth)
			ids := f.spawnedIDs()
			if tc.want == "" {
				if len(ids) != 0 {
					t.Fatalf("spawned %v", ids)
				}
				return
			}
			if len(ids) == 0 || ids[0] != tc.want {
				t.Fatalf("enemies %v, want %s", ids, tc.want)
			}
			want := tc.after
			if want == nil {
				want = tc.kinds
			}
			if got := f.map16State(t).Kinds; !slices.Equal(got, want) {
				t.Fatalf("kinds %v, want %v", got, want)
			}
		})
	}
}

// One use empties all three springs; a _1 step landing on a multiple of 20
// refills them before the spring check; a wall hit never refills.
func TestNativeMap16_Springs(t *testing.T) {
	f := newNativeFixture(t, map16Hero("lead"), withQuota)
	f.chars.chars["ally"] = map16Hero("ally")
	f.startNativeParty(t, dungeon.NativeMap16ID, 1, 3, 6)
	drink := func(round int, from [2]int, dir dungeon.Direction) (healed bool) {
		t.Helper()
		f.setFloor(2, from[0], from[1])
		f.setMap16State(t, f.map16State(t), round)
		f.setVitality(t, "ally", 500, 0)
		f.moveOK(t, dir)
		if !f.map16State(t).SpringUsed {
			t.Fatalf("round %d: springs full after entering", round+1)
		}
		return f.member(t, "ally").MP > 0
	}
	if !drink(10, [2]int{6, 5}, dungeon.DirectionEast) {
		t.Fatal("full spring did not heal")
	}
	if drink(11, [2]int{3, 7}, dungeon.DirectionSouth) {
		t.Fatal("another spring healed after one use")
	}
	// A wall hit beside the spring spends no round and refills nothing.
	f.setFloor(2, 7, 5)
	f.setMap16State(t, f.map16State(t), 39)
	if err := f.move("lead", dungeon.DirectionEast); err != nil || f.run.Round != 39 || !f.map16State(t).SpringUsed {
		t.Fatalf("wall hit: err=%v state %s", err, f.run.MapState)
	}
	if !drink(39, [2]int{6, 5}, dungeon.DirectionEast) {
		t.Fatal("round-40 entry did not refill and heal")
	}
	// Any _1 event landing on round 60 refills, without drinking.
	f.setFloor(2, 2, 4)
	f.setMap16State(t, f.map16State(t), 59)
	f.rng.floats = []float64{0.99}
	if f.moveOK(t, dungeon.DirectionNorth); f.map16State(t).SpringUsed {
		t.Fatal("round-60 step did not refill")
	}
}

// Y fires once with the JST weekday's gem boss; a Sunday draw of 0 spawns
// __data.cgi's knights and records no kind.
func TestNativeMap16_WeekdayHerald(t *testing.T) {
	type tc struct {
		name  string
		now   time.Time
		ints  []int
		want  string
		kinds []string
	}
	cases := []tc{
		{"Sunday 0", map16Monday.AddDate(0, 0, 6), []int{0}, "nm16-white-knight-A", nil},
		{"Sunday 1", map16Monday.AddDate(0, 0, 6), []int{1}, "nm16-gibeon-demon", []string{"i"}},
		{"Sunday 5", map16Monday.AddDate(0, 0, 6), []int{5}, "nm16-topaz-demon", []string{"m"}},
		// 23:30 UTC on Sunday is Monday in JST.
		{"JST Monday", time.Date(2026, 12, 6, 23, 30, 0, 0, time.UTC), nil, "nm16-gibeon-demon", []string{"i"}},
	}
	for i, boss := range []string{"gibeon", "ruby", "sapphire", "emerald", "topaz", "amethyst"} {
		cases = append(cases, tc{"weekday " + boss, map16Monday.AddDate(0, 0, i), nil, "nm16-" + boss + "-demon", []string{string(rune('i' + i))}})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newMap16Fixture(t, "herald", c.now)
			f.setFloor(2, 1, 5)
			f.rng.ints = c.ints
			f.moveOK(t, dungeon.DirectionEast)
			if ids := f.spawnedIDs(); len(ids) == 0 || ids[0] != c.want || !slices.Contains(f.run.ConsumedEvents, "Y") {
				t.Fatalf("Y: enemies %v consumed %v", ids, f.run.ConsumedEvents)
			}
			if got := f.map16State(t).Kinds; !slices.Equal(got, c.kinds) {
				t.Fatalf("kinds %v, want %v", got, c.kinds)
			}
			f.consume()
			f.setFloor(2, 1, 5)
			if f.moveOK(t, dungeon.DirectionEast); len(f.run.Enemies) != 0 || !slices.Equal(f.map16State(t).Kinds, c.kinds) {
				t.Fatalf("spent Y: %+v state %s", f.run, f.run.MapState)
			}
		})
	}
}

// Observation shows the marks and never the recorded kinds or the springs' flag.
func TestNativeMap16_Observation(t *testing.T) {
	f := newMap16Fixture(t, "view", map16Monday)
	tiles := func(variant, x, y int) [][]string {
		t.Helper()
		f.setFloor(variant, x, y)
		return f.observe("view").Map.Tiles
	}
	if got := tiles(1, 2, 4); got[1][0] != "◎" || got[2][0] != "凸" {
		t.Fatalf("X and stairs %v", got)
	}
	if got := tiles(1, 6, 7); got[2][1] != "★" {
		t.Fatalf("B %v", got)
	}
	if got := tiles(2, 2, 4); got[2][1] != "◎" {
		t.Fatalf("Y %v", got)
	}
	if got := tiles(2, 6, 5); got[1][2] != "○" {
		t.Fatalf("spring %v", got)
	}
	f.consume("X", "Y")
	f.setMap16State(t, map16State{SpringUsed: true, Kinds: []string{"i"}}, 1)
	if got := tiles(2, 6, 5); got[1][2] != "□" {
		t.Fatalf("used spring %v", got)
	}
	if got := tiles(2, 2, 4); got[2][1] != "□" {
		t.Fatalf("spent Y %v", got)
	}
	if got := tiles(1, 2, 4); got[1][0] != "□" {
		t.Fatalf("spent X %v", got)
	}
	raw, err := json.Marshal(f.observe("view"))
	if err != nil || strings.Contains(string(raw), "kinds") || strings.Contains(string(raw), "spring") {
		t.Fatalf("observation leaks map state %s err=%v", raw, err)
	}
}
