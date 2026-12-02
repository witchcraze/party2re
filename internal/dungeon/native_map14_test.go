package dungeon_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// Main floor (map/14/1.cgi), x across, y down; points A (8,8), B (1,1),
// C (1,8), D (4,1), E (9,4):
//
//	11010001101
//	0B01D000000
//	10011100001
//	01000000001
//	011010100E0
//	00010S00110
//	00110000100
//	00000101100
//	0C010000A00
//	00000110000
func map14Hero(id string) corecharacter.Character {
	c := createTestChar(id, 40, 1_000_000, 1, 900) // survives and never wins
	c.JobLevel, c.JobID = 30, "job-01"
	return c
}

// startMap14 opens a solo room whose allocation draws are allot (after the
// variant draw), at the start after the first advance.
func (f *nativeFixture) startMap14(t *testing.T, id string, allot ...int) {
	t.Helper()
	f.rng.ints = allot
	if err := f.open(t, dungeon.NativeMap14ID, 1, id); err != nil {
		t.Fatal(err)
	}
	f.run.Round = 1
	f.rng.ints, f.rng.intCalls, f.rng.floatCalls = nil, 0, 0
}

func TestNativeMap14_CatalogAndLeaderAdmission(t *testing.T) {
	ctx := context.Background()
	hero := map14Hero("lead")
	hero.JobLevel = 29
	f := newNativeFixture(t, hero)
	d := mapDef(t, dungeon.NativeMap14ID)
	if d.RoundLimit != 200 || d.LeaderJobLevel != 30 || len(d.Variants) != 4 || d.Initial != 1 {
		t.Fatalf("map14 %+v", d)
	}
	if !reflect.DeepEqual(d.Variants[0].Pools, d.Variants[3].Pools) {
		t.Fatal("treasure ship does not use the main floor encounter pool")
	}
	for _, level := range []int{29, 30} {
		listed := slices.ContainsFunc(listAt(t, level), func(d dungeon.Dungeon) bool { return d.ID == dungeon.NativeMap14ID })
		if listed != (level == 30) {
			t.Fatalf("job level %d: listed=%t", level, listed)
		}
	}
	ally := map14Hero("ally")
	ally.JobLevel = 1
	f.chars.chars[ally.ID] = ally
	admit := func(roster ...string) error {
		t.Helper()
		if err := f.openRaw(dungeon.NativeMap14ID, roster...); err != nil {
			t.Fatal(err)
		}
		for _, id := range roster {
			if err := f.room.AdmitMemberForTest(ctx, f.run, id); err != nil {
				return err
			}
		}
		return nil
	}
	if err := admit(hero.ID); !errors.Is(err, dungeon.ErrJobLevelRequired) {
		t.Fatalf("solo open at job level 29: %v", err)
	}
	if err := admit(hero.ID, ally.ID); !errors.Is(err, dungeon.ErrJobLevelRequired) {
		t.Fatalf("party at leader job level 29: %v", err)
	}
	hero.JobLevel = 30
	f.chars.chars[hero.ID] = hero
	if err := admit(hero.ID, ally.ID); err != nil {
		t.Fatalf("party at leader job level 30 with a level-1 joiner: %v", err)
	}
}

// Opening draws three of A–E without replacement; the run never redraws
// them, and the observation never shows them.
func TestNativeMap14_StartAllotsThreePoints(t *testing.T) {
	for _, tc := range []struct {
		allot  []int
		active string // their marks, in grid order: B, D, E, C, A
	}{{[]int{0, 0, 0}, "ABC"}, {[]int{4, 3, 2}, "EDC"}} {
		f := newNativeFixture(t, map14Hero("allot"))
		f.startMap14(t, "allot", tc.allot...)
		raw, err := json.Marshal(f.observe("allot"))
		if err != nil || strings.Contains(string(raw), `"active"`) || strings.Contains(string(raw), `"dest"`) {
			t.Fatalf("observation leaks map state %s err=%v", raw, err)
		}
		for _, p := range []struct {
			sym  byte
			x, y int
		}{{'A', 8, 8}, {'B', 1, 1}, {'C', 1, 8}, {'D', 4, 1}, {'E', 9, 4}} {
			f.setFloor(1, p.x-1, p.y)
			if p.sym == 'B' || p.sym == 'C' {
				f.setFloor(1, p.x+1, p.y)
			}
			v := f.observe("allot")
			if v.Map == nil {
				t.Fatalf("observe %+v", v)
			}
			col := 2
			if p.sym == 'B' || p.sym == 'C' {
				col = 0
			}
			want := "□"
			if strings.IndexByte(tc.active, p.sym) >= 0 {
				want = "★"
			}
			if got := v.Map.Tiles[1][col]; got != want {
				t.Fatalf("allot %v: %c shows %q, want %q", tc.allot, p.sym, got, want)
			}
		}
		if f.rng.calls() != 0 {
			t.Fatalf("observation drew %d", f.rng.calls())
		}
	}
}

var map14Directions = map[byte]dungeon.Direction{
	'N': dungeon.DirectionNorth, 'S': dungeon.DirectionSouth, 'E': dungeon.DirectionEast, 'W': dungeon.DirectionWest,
}

// walkMap14 walks path, each step spawning nothing.
func (f *nativeFixture) walkMap14(t *testing.T, path string) {
	t.Helper()
	for i := range len(path) {
		if err := f.move(f.run.LeaderID, map14Directions[path[i]]); err != nil || len(f.run.Enemies) != 0 || len(f.run.Boxes) != 0 {
			t.Fatalf("walk %s, step %d: %+v err=%v", path, i+1, f.run, err)
		}
	}
}

// Each active point's first entry assigns a destination no point holds yet;
// R returns at the same coordinate; re-entry reuses the destination.
func TestNativeMap14_PointsRouteAndReturn(t *testing.T) {
	f := newNativeFixture(t, map14Hero("route"))
	f.startMap14(t, "route", 0, 0, 0) // A, B, C active
	enter := func(path string, draws []int, variant, x, y, wantFloor int, wantName string) {
		t.Helper()
		last := len(path) - 1
		f.walkMap14(t, path[:last])
		round := f.run.Round
		f.rng.ints, f.rng.intCalls, f.rng.floatCalls = draws, 0, 0
		f.walkMap14(t, path[last:])
		if r := f.run; r.MapVariant != variant || r.PosX != x || r.PosY != y || r.Round != round+1 || f.rng.intCalls != len(draws) || f.rng.floatCalls != 0 {
			t.Fatalf("enter %s: variant %d at (%d,%d), round %d, draws %d/%d", path, r.MapVariant, r.PosX, r.PosY, r.Round, f.rng.intCalls, f.rng.floatCalls)
		}
		if view := f.observe("route"); view.Floor != wantFloor || view.FloorName != wantName {
			t.Fatalf("enter %s floor %d/%q, want %d/%q", path, view.Floor, view.FloorName, wantFloor, wantName)
		}
	}
	if view := f.observe("route"); view.Floor != 1 || view.FloorName != "沈没の海峡" {
		t.Fatalf("main floor %+v", view)
	}
	enter("ESSSEE", []int{1}, 3, 8, 8, 2, "深海峡谷最深部") // A → _K
	enter("EENNWWWWWWWNN", []int{0}, 1, 3, 4, 1, "沈没の海峡")
	enter("NWNWN", []int{1, 0, 9, 0, 7, 0}, 4, 1, 1, 2, "宝船") // B → _T, then disable sites
	firstShip := slices.Clone(f.run.MapState)
	var route struct {
		Disabled string `json:"disabled_treasure"`
	}
	if err := json.Unmarshal(firstShip, &route); err != nil || route.Disabled != "codne" {
		t.Fatalf("first ship state %s, err=%v", firstShip, err)
	}
	enter("SSSS", []int{0}, 1, 1, 5, 1, "沈没の海峡")
	if enter("SSEEENENNNWWWNWN", nil, 4, 1, 1, 2, "宝船"); !bytes.Equal(f.run.MapState, firstShip) {
		t.Fatalf("ship re-entry changed route state to %s", f.run.MapState)
	}
	enter("SSSS", []int{0}, 1, 1, 5, 1, "沈没の海峡")
	enter("SSS", []int{0}, 2, 1, 8, 2, "海賊船") // C → _P
	enter("NNEEEESSS", []int{0}, 1, 5, 9, 1, "沈没の海峡")
	enter("NEEE", nil, 3, 8, 8, 2, "深海峡谷最深部") // A again
}

func TestNativeMap14_TreasureSites(t *testing.T) {
	f := newNativeFixture(t, map14Hero("sites"))
	f.startMap14(t, "sites", 0, 0, 0)
	f.setFloor(1, 7, 8)
	f.rng.ints = []int{2, 0, 9, 0, 7, 0} // _T; disable c, o, d, n, e
	f.walkMap14(t, "E")
	ship := mapDef(t, dungeon.NativeMap14ID).Variants[3]
	mark := func(pos, from [2]int) string {
		t.Helper()
		view := f.observe("sites")
		if view.Map == nil {
			t.Fatalf("observe %+v", view)
		}
		return view.Map.Tiles[1+pos[1]-from[1]][1+pos[0]-from[0]]
	}
	for i := range len("cdefghijklno") {
		site := "cdefghijklno"[i]
		pos := cellOf(ship, site)[0]
		from, _ := approach(ship, pos)
		f.setFloor(4, from[0], from[1])
		want := "宝"
		if strings.IndexByte("codne", site) >= 0 {
			want = "□"
		}
		if got := mark(pos, from); got != want || f.rng.calls() != 0 {
			t.Fatalf("initial mark for %c = %q (want %q), draws=%d", site, got, want, f.rng.calls())
		}
	}
	for _, tc := range []struct {
		site     byte
		draws    []float64
		treasure bool
		monsters []string
	}{
		{'c', []float64{0}, false, nil},
		{'k', []float64{0.49, 0.99}, true, nil},
		{'f', []float64{0.5, 0.49}, false, []string{"nm14-ship-mimic"}},
		{'h', []float64{0.5, 0.5}, false, []string{"nm14-man-eater", "nm14-group-mimic", "nm14-armored-chest"}},
	} {
		pos := cellOf(ship, tc.site)[0]
		from, dir := approach(ship, pos)
		f.setFloor(4, from[0], from[1])
		flags, mapState := slices.Clone(f.run.ConsumedEvents), slices.Clone(f.run.MapState)
		f.rng.floats = tc.draws
		if err := f.move("sites", dir); err != nil {
			t.Fatalf("site %c: err=%v", tc.site, err)
		}
		if tc.treasure || tc.monsters != nil {
			flags = append(flags, string(tc.site))
		}
		if !slices.Equal(f.run.ConsumedEvents, flags) || !bytes.Equal(f.run.MapState, mapState) || f.run.PosX != pos[0] || f.run.PosY != pos[1] {
			t.Fatalf("site %c persisted flags %v, map state %s", tc.site, f.run.ConsumedEvents, f.run.MapState)
		}
		switch {
		case tc.treasure:
			if len(f.run.Boxes) != 1 || len(f.run.Enemies) != 0 {
				t.Fatalf("site %c chests %+v", tc.site, f.run.Boxes)
			}
		case tc.monsters != nil:
			if ids := f.spawnedIDs(); !slices.Equal(ids, tc.monsters) || len(f.run.Enemies) != len(tc.monsters) {
				t.Fatalf("site %c enemies %v", tc.site, ids)
			}
		default:
			if len(f.run.Enemies) != 0 || len(f.run.Boxes) != 0 || f.rng.calls() != 0 {
				t.Fatalf("disabled site dispatched: %+v draws %d", f.run, f.rng.calls())
			}
		}
		f.clearEncounter()
		f.moveTo(from[0], from[1]) // revisit after clearing the encounter
		if got := mark(pos, from); got != "□" {
			t.Fatalf("site %c after visit is marked %q", tc.site, got)
		}
		f.rng.floats, f.rng.intCalls, f.rng.floatCalls = []float64{0}, 0, 0
		if err := f.move("sites", dir); err != nil || len(f.run.Enemies) != 0 || len(f.run.Boxes) != 0 || f.rng.calls() != 0 {
			t.Fatalf("site %c repeated: %+v draws=%d err=%v", tc.site, f.run, f.rng.calls(), err)
		}
		f.rng.floats = nil
	}
}

// An inactive point is a passage: rand(2) <= 1 spawns from the main pool.
func TestNativeMap14_InactivePointIsAPassage(t *testing.T) {
	f := newNativeFixture(t, map14Hero("idle"))
	f.startMap14(t, "idle", 0, 0, 0) // D inactive
	f.setFloor(1, 5, 1)
	f.rng.floats = []float64{0.99}
	f.moveOK(t, dungeon.DirectionWest)
	if len(f.run.Enemies) != 0 || f.run.MapVariant != 1 || f.run.PosX != 4 {
		t.Fatalf("inactive point moved floors %+v", f.run)
	}
	f.setFloor(1, 5, 1)
	f.rng.floats, f.rng.ints = []float64{0.5}, []int{14}
	f.moveOK(t, dungeon.DirectionWest)
	if ids := f.spawnedIDs(); !slices.Contains(ids, "nm14-turtle-warrior") {
		t.Fatalf("spawn %v", ids)
	}
}

// The lower exits from _P and _T land on a main-floor wall; the party walks out.
func TestNativeMap14_ReturnIntoAWall(t *testing.T) {
	for _, tc := range []struct {
		name           string
		variant, fromY int
		exit           dungeon.Direction
		landingX       int
	}{
		{"_P", 2, 8, dungeon.DirectionSouth, 5},
		{"_T", 4, 9, dungeon.DirectionEast, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeFixture(t, map14Hero("wall"))
			f.startMap14(t, "wall", 0, 0, 0)
			f.setFloor(tc.variant, 5, tc.fromY)
			f.moveOK(t, tc.exit)
			if f.run.MapVariant != 1 || f.run.PosX != tc.landingX || f.run.PosY != 9 {
				t.Fatalf("landing %+v", f.run)
			}
			if err := f.move("wall", dungeon.DirectionNorth); err != nil {
				t.Fatalf("walk out err=%v", err)
			}
		})
	}
}

// _P's and _K's bosses and treasure fire once per run across revisits.
func TestNativeMap14_DestinationEventsOnce(t *testing.T) {
	for _, tc := range []struct {
		name          string
		variant, x, y int
		dir           dungeon.Direction
		treasure      bool
	}{
		{"P", 2, 6, 1, dungeon.DirectionEast, false},
		{"a", 2, 8, 1, dungeon.DirectionSouth, true},
		{"K", 3, 5, 6, dungeon.DirectionNorth, false},
		{"t", 3, 7, 2, dungeon.DirectionNorth, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeFixture(t, map14Hero("once"))
			f.startMap14(t, "once", 0, 0, 0)
			f.setFloor(tc.variant, tc.x, tc.y)
			f.moveOK(t, tc.dir)
			if tc.treasure != (len(f.run.Boxes) != 0) || tc.treasure == (len(f.spawned()) != 0) {
				t.Fatalf("first %+v", f.run)
			}
			f.clearEncounter()
			f.setFloor(1, 0, 0)
			f.setFloor(tc.variant, tc.x, tc.y) // a later visit
			f.rng.floats = []float64{0.99}
			f.moveOK(t, tc.dir)
			if len(f.run.Enemies) != 0 || len(f.run.Boxes) != 0 {
				t.Fatalf("repeat %+v", f.run)
			}
		})
	}
}

// Map-owned enemies keep their legacy held item (ite) like stage enemies do.
func TestNativeMap14_CleioHoldsItem148(t *testing.T) {
	for _, m := range mapDef(t, dungeon.NativeMap14ID).Variants[2].Pools[0].Monsters {
		if m.ID == "nm14-cleio" {
			if items := m.EnemyCombatForTest().ItemDefinitionIDs; !slices.Equal(items, []string{"item-148"}) {
				t.Fatalf("cleio items %v", items)
			}
			return
		}
	}
	t.Fatal("cleio missing from the _K pool")
}
