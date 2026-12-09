package dungeon_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"math/bits"
	"slices"
	"strings"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// Main floor (map/13/1.cgi), x across, y down: channels R (2,2), W (6,2),
// B (2,6), Y (6,6); reroll C (4,4); altar A (4,6) above the start S (4,7).
// Channel bits: B 8, Y 4, R 2, W 1; a target draw i is the mask i+1.
func map13Hero(id string) corecharacter.Character {
	c := createTestChar(id, 90, 1_000_000, 1, 900) // survives and never wins
	c.JobLevel, c.JobID, c.Stats.MaxMP = 80, "job-01", 5000
	return c
}

// newMap13Fixture opens map13 for id at its start after the first advance.
func newMap13Fixture(t *testing.T, id string) *nativeFixture {
	t.Helper()
	f := newNativeFixture(t, map13Hero(id))
	if err := f.open(t, dungeon.NativeMap13ID, 1, id); err != nil {
		t.Fatal(err)
	}
	f.run.Round = 1
	f.rng.ints, f.rng.floats, f.rng.intCalls, f.rng.floatCalls = nil, nil, 0, 0
	return f
}

type map13StateView struct {
	Channels  int  `json:"channels"`
	Target    int  `json:"target"`
	Activated bool `json:"activated"`
	Disclosed int  `json:"disclosed"`
	Rerolled  bool `json:"rerolled"`
}

func (f *nativeFixture) map13State(t *testing.T) (st map13StateView) {
	t.Helper()
	if len(f.run.MapState) > 0 {
		if err := json.Unmarshal(f.run.MapState, &st); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

// enterMap13 moves the leader from the approach cell into a main-floor event cell.
func (f *nativeFixture) enterMap13(t *testing.T, from [2]int, dir dungeon.Direction) {
	t.Helper()
	f.moveTo(from[0], from[1])
	if err := f.move(f.run.LeaderID, dir); err != nil || len(f.run.Enemies) != 0 || len(f.run.Boxes) != 0 {
		t.Fatalf("enter from %v: %+v err=%v", from, f.run, err)
	}
}

var (
	map13FromB     = [2]int{3, 6}
	map13FromC     = [2]int{3, 4}
	map13FromAltar = [2]int{4, 7}
)

func TestNativeMap13_ListedAndLayouts(t *testing.T) {
	for _, level := range []int{79, 80} {
		listed := slices.ContainsFunc(listAt(t, level), func(d dungeon.Dungeon) bool { return d.ID == dungeon.NativeMap13ID })
		if listed != (level == 80) {
			t.Fatalf("job level %d: listed=%t", level, listed)
		}
	}
	hero := map13Hero("gate")
	hero.JobLevel = 79
	f := newNativeFixture(t, hero)
	if err := f.openRaw(dungeon.NativeMap13ID, hero.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.room.AdmitMemberForTest(t.Context(), f.run, hero.ID); !errors.Is(err, dungeon.ErrJobLevelRequired) {
		t.Fatalf("leader at job level 79: %v", err)
	}
	hero.JobLevel = 80
	f.chars.chars[hero.ID] = hero
	if err := f.room.AdmitMemberForTest(t.Context(), f.run, hero.ID); err != nil || f.run.Round != 0 || f.run.MapVariant != 1 {
		t.Fatalf("leader at job level 80: round %d floor %d err=%v", f.run.Round, f.run.MapVariant, err)
	}

	d := mapDef(t, dungeon.NativeMap13ID)
	if d.RoundLimit != 80 || d.LeaderJobLevel != 80 || d.Initial != 1 || len(d.Variants) != 3 {
		t.Fatalf("map13 %+v", d)
	}
	legacy := [3]string{
		// 1.cgi:9–17
		"1,1,1,1,1,1,1,1,1|1,1,1,1,0,1,1,1,1|1,1,R,0,0,0,W,1,1|1,1,0,0,0,0,0,1,1|1,0,0,0,C,0,0,0,1|1,1,0,0,0,0,0,1,1|1,1,B,0,A,0,Y,1,1|1,1,1,1,S,1,1,1,1|1,1,1,1,1,1,1,1,1",
		// _1.cgi:9–17
		"1,1,1,1,h,1,1,1,1|1,1,1,f,e,g,1,1,1|1,1,1,c,d,b,1,1,1|1,1,1,1,V,1,1,1,1|1,1,1,1,Q,1,1,1,1|1,1,1,1,Z,1,1,1,1|1,1,1,1,0,1,1,1,1|1,1,1,1,1,1,1,1,1|1,1,1,1,1,1,1,1,1",
		// _EX.cgi:9–17
		"1,1,1,1,h,1,1,1,1|1,1,1,f,e,g,1,1,1|1,1,1,c,d,b,1,1,1|1,1,1,1,V,1,1,1,1|1,1,1,1,Q,1,1,1,1|1,1,1,1,0,1,1,1,1|1,1,1,1,0,1,1,1,1|1,1,1,1,1,1,1,1,1|1,1,1,1,1,1,1,1,1",
	}
	for i, fl := range d.Variants {
		if got := strings.Join(fl.Grid, "|"); got != strings.ReplaceAll(legacy[i], ",", "") {
			t.Fatalf("variant %d grid %s", i+1, got)
		}
		if fl.Width != 9 || fl.Height != 9 || d.Variants[i].RoundLimit != 0 {
			t.Fatalf("variant %d geometry %+v", i+1, fl)
		}
		if i > 0 && fl.Grid[6][4] != '0' {
			t.Fatalf("altar coordinate is not a passage on variant %d", i+1)
		}
	}
	if main := d.Variants[0]; main.StartX != 4 || main.StartY != 7 {
		t.Fatalf("start (%d,%d)", main.StartX, main.StartY)
	}
}

// Channels toggle with no draw and no once flag; observation shows the
// active ones by color and draws nothing.
func TestNativeMap13_ChannelsToggle(t *testing.T) {
	f := newMap13Fixture(t, "toggle")
	tile := func() string {
		t.Helper()
		v := f.observe("toggle")
		if v.Map == nil || v.ChannelTarget != nil {
			t.Fatalf("observe %+v", v)
		}
		return v.Map.Tiles[1][0] // B west of (3,6)
	}
	for i, want := range []int{8, 0, 8} {
		f.enterMap13(t, map13FromB, dungeon.DirectionWest)
		if st := f.map13State(t); st.Channels != want || len(f.run.ConsumedEvents) != 0 || f.rng.calls() != 0 {
			t.Fatalf("entry %d: state %+v, flags %v, draws %d", i+1, st, f.run.ConsumedEvents, f.rng.calls())
		}
		f.moveTo(map13FromB[0], map13FromB[1])
		wantTile := "☆"
		if want != 0 {
			wantTile = "青"
		}
		if got := tile(); got != wantTile || f.rng.calls() != 0 {
			t.Fatalf("entry %d: B shows %q, draws %d", i+1, got, f.rng.calls())
		}
	}
	f.moveTo(4, 5)
	if v := f.observe("toggle"); v.Map.Tiles[0][1] != "灰" || v.Map.Tiles[2][1] != "★" {
		t.Fatalf("reroll/altar marks %v", v.Map.Tiles)
	}
}

func newMap13Party(t *testing.T, x, y int) *nativeFixture {
	t.Helper()
	f := newNativeFixture(t, map13Hero("lead"))
	f.chars.chars["ally"] = map13Hero("ally")
	f.startNativeParty(t, dungeon.NativeMap13ID, 1, x, y)
	return f
}

// The first altar visit draws at both bounds and discloses on mismatch; later
// visits never redraw; a reroll always redraws and flags a disclosed target.
func TestNativeMap13_AltarAndReroll(t *testing.T) {
	for _, tc := range []struct {
		draw, target int
	}{{0, 1}, {14, 15}} {
		f := newMap13Fixture(t, "altar")
		f.rng.ints = []int{tc.draw}
		f.enterMap13(t, map13FromAltar, dungeon.DirectionNorth)
		if st := f.map13State(t); st != (map13StateView{Target: tc.target, Activated: true, Disclosed: tc.target}) || f.run.MapVariant != 1 || f.rng.intCalls != 1 {
			t.Fatalf("draw %d: state %+v variant %d draws %d", tc.draw, st, f.run.MapVariant, f.rng.intCalls)
		}
		f.rng.ints, f.rng.intCalls = []int{3}, 0
		if f.enterMap13(t, map13FromAltar, dungeon.DirectionNorth); f.map13State(t).Target != tc.target || f.rng.intCalls != 0 {
			t.Fatalf("revisit redrew: %+v", f.map13State(t))
		}
	}

	// A reroll before activation is superseded by the altar's first draw.
	f := newMap13Fixture(t, "reroll")
	f.rng.ints = []int{4}
	f.enterMap13(t, map13FromC, dungeon.DirectionEast)
	if st := f.map13State(t); st != (map13StateView{Target: 5}) || f.rng.intCalls != 1 || len(f.run.ConsumedEvents) != 0 {
		t.Fatalf("pre-activation reroll %+v", st)
	}
	if v := f.observe("reroll"); v.ChannelTarget != nil {
		t.Fatalf("undisclosed target observed: %+v", v.ChannelTarget)
	}
	f.rng.ints, f.rng.intCalls = []int{9}, 0
	f.enterMap13(t, map13FromAltar, dungeon.DirectionNorth)
	if st := f.map13State(t); st != (map13StateView{Target: 10, Activated: true, Disclosed: 10}) {
		t.Fatalf("altar after reroll %+v", st)
	}
	f.rng.ints = []int{1}
	f.enterMap13(t, map13FromC, dungeon.DirectionEast)
	if st := f.map13State(t); st != (map13StateView{Target: 2, Activated: true, Disclosed: 10, Rerolled: true}) {
		t.Fatalf("post-disclosure reroll %+v", st)
	}
	f.rng.ints = nil
	f.enterMap13(t, map13FromAltar, dungeon.DirectionNorth)
	if st := f.map13State(t); st != (map13StateView{Target: 2, Activated: true, Disclosed: 2}) {
		t.Fatalf("second disclosure %+v", st)
	}
}

// Every member observes the same disclosure, and observation never mutates.
func TestNativeMap13_DisclosureSharedByMembers(t *testing.T) {
	f := newMap13Party(t, map13FromAltar[0], map13FromAltar[1])
	f.rng.ints = []int{9} // B+R: 1010
	f.enterMap13(t, map13FromAltar, dungeon.DirectionNorth)
	f.rng.ints = []int{0}
	f.enterMap13(t, map13FromC, dungeon.DirectionEast)
	before := f.snapshot(t)
	f.rng.intCalls, f.rng.floatCalls = 0, 0
	for _, id := range []string{"lead", "ally"} {
		v := f.observe(id)
		if v.ChannelTarget == nil || !slices.Equal(v.ChannelTarget.Channels, []string{"blue", "red"}) || !v.ChannelTarget.RerolledSince {
			t.Fatalf("%s observes %+v", id, v.ChannelTarget)
		}
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), "white") {
			t.Fatalf("%s observation leaks the rerolled target: %s", id, raw)
		}
	}
	if !bytes.Equal(before, f.snapshot(t)) || f.rng.calls() != 0 {
		t.Fatalf("observation mutated the run or drew %d", f.rng.calls())
	}
}

// _is_EX: solo k = 1..3 normal without a draw and k = 4 EX; rosters of 2–4
// take EX when 5r ≤ k; n ≥ 5 always EX.
func TestNativeMap13_RouteBoundaries(t *testing.T) {
	const normal, ex = 2, 3
	for k := 1; k <= 4; k++ {
		rng := &scriptedRNG{}
		want := normal
		if k == 4 {
			want = ex
		}
		if got := dungeon.Map13Route(k, 1, rng); got != want || rng.calls() != 0 {
			t.Fatalf("solo k=%d: route %d, draws %d", k, got, rng.calls())
		}
		if got := dungeon.Map13Route(k, 5, rng); got != ex || rng.calls() != 0 {
			t.Fatalf("n=5 k=%d: route %d, draws %d", k, got, rng.calls())
		}
	}
	for n := 2; n <= 4; n++ {
		for k := 1; k <= 3; k++ {
			at := float64(k) / 5
			for _, tc := range []struct {
				r    float64
				want int
			}{{at, ex}, {math.Nextafter(at, 1), normal}} {
				rng := &scriptedRNG{floats: []float64{tc.r}}
				if got := dungeon.Map13Route(k, n, rng); got != tc.want || rng.floatCalls != 1 {
					t.Fatalf("n=%d k=%d r=%v: route %d, draws %d", n, k, tc.r, got, rng.floatCalls)
				}
			}
		}
		rng := &scriptedRNG{}
		if got := dungeon.Map13Route(4, n, rng); got != ex || rng.calls() != 0 {
			t.Fatalf("n=%d k=4: route %d, draws %d", n, got, rng.calls())
		}
	}
}

// A match transfers at the altar coordinate, spending its round under the
// same limit.
func TestNativeMap13_TransferCarry(t *testing.T) {
	f := newMap13Fixture(t, "carry")
	f.enterMap13(t, map13FromB, dungeon.DirectionWest) // B on: target 8 is draw 7
	f.run.Round = 78
	f.rng.ints = []int{7}
	f.enterMap13(t, map13FromAltar, dungeon.DirectionNorth)
	if r := f.run; r.MapVariant != 2 || r.PosX != 4 || r.PosY != 6 || r.Round != 79 || r.RoundLimit != 80 || f.rng.calls() != 1 {
		t.Fatalf("transfer %+v, draws %d", r, f.rng.calls())
	}
	if st := f.map13State(t); st != (map13StateView{Channels: 8, Target: 8, Activated: true}) {
		t.Fatalf("transferred state %+v", st)
	}
	if v := f.observe("carry"); v.Floor != 2 || v.FloorName != "幻魔の広間" || v.ChannelTarget != nil {
		t.Fatalf("destination view %+v", v)
	}

	// A spent Z is a passage that draws nothing.
	f.consume("Z")
	f.moveOK(t, dungeon.DirectionNorth)
	if len(f.run.Enemies) != 0 || f.rng.calls() != 0 || f.run.Round != 80 || !slices.Equal(f.run.ConsumedEvents, []string{"Z"}) {
		t.Fatalf("Z cell %+v draws %d", f.run, f.rng.calls())
	}
	f.rng.intCalls, f.rng.floatCalls = 0, 0
	before := f.snapshot(t)
	if err := f.move("carry", dungeon.DirectionSouth); !errors.Is(err, dungeon.ErrMovementExhausted) || f.rng.calls() != 0 {
		t.Fatalf("round 80 move err=%v draws %d", err, f.rng.calls())
	}
	if !bytes.Equal(before, f.snapshot(t)) {
		t.Fatalf("exhausted run changed: %+v", f.run)
	}
}

// A two-member match draws the route: 5r ≤ k is EX.
func TestNativeMap13_PartyMatchDrawsRoute(t *testing.T) {
	for _, tc := range []struct {
		r    float64
		want int
	}{{0.2, 3}, {math.Nextafter(0.2, 1), 2}} {
		f := newMap13Party(t, map13FromB[0], map13FromB[1])
		f.enterMap13(t, map13FromB, dungeon.DirectionWest)
		f.rng.ints, f.rng.floats = []int{7}, []float64{tc.r}
		if f.enterMap13(t, map13FromAltar, dungeon.DirectionNorth); f.run.MapVariant != tc.want || f.rng.intCalls != 1 || f.rng.floatCalls != 1 {
			t.Fatalf("r=%v: variant %d, draws %d/%d", tc.r, f.run.MapVariant, f.rng.intCalls, f.rng.floatCalls)
		}
	}
}

// Passages spawn from each floor's pool: _data.cgi's weights on the main
// floor and _data_EX.cgi's single monster on EX.
func TestNativeMap13_PassagePools(t *testing.T) {
	f := newMap13Fixture(t, "pool")
	f.moveTo(4, 5)
	f.rng.floats, f.rng.ints = []float64{0.5, 0}, []int{20}
	f.moveOK(t, dungeon.DirectionWest)
	if ids := f.spawnedIDs(); !slices.Equal(ids, []string{"nm13-crocter"}) {
		t.Fatalf("main passage %v", ids)
	}
	f.clearEncounter()
	f.setFloor(3, 4, 6)
	f.rng.floats, f.rng.ints = []float64{0.5, 0}, nil
	f.moveOK(t, dungeon.DirectionNorth)
	if ids := f.spawnedIDs(); !slices.Equal(ids, []string{"nm13-phantom-envoy"}) {
		t.Fatalf("EX passage %v", ids)
	}
}

// Normal destination (map/13/_1.cgi): Z (4,5), Q (4,4), V (4,3); treasures
// d (4,2), c (3,2), b (5,2), e (4,1), f (3,1), g (5,1), h (4,0).
// arriveMap13 puts the run on the normal destination with channels frozen.
func (f *nativeFixture) arriveMap13(t *testing.T, channels uint8, x, y int, consumed ...string) {
	t.Helper()
	raw, err := json.Marshal(map13StateView{Channels: int(channels), Target: int(channels), Activated: true})
	if err != nil {
		t.Fatal(err)
	}
	f.clearEncounter()
	f.run.MapVariant, f.run.RoundLimit, f.run.PosX, f.run.PosY, f.run.MapState = 2, 80, x, y, raw
	f.run.ConsumedEvents = consumed
	f.rng.ints, f.rng.floats, f.rng.intCalls, f.rng.floatCalls = nil, nil, 0, 0
}

// map13Mask is W, W+R, W+R+Y for k = 1..3.
var map13Mask = [4]uint8{0, 1, 3, 7}

// Z spawns the first boss iff rand(10) > L − 1 with L = 3 + k, so
// P = (8 − k)/10, once; a spent Z never redraws it.
func TestNativeMap13_AlternateBoss(t *testing.T) {
	for k := 1; k <= 3; k++ {
		at := float64(2+k) / 10
		for _, tc := range []struct {
			r    float64
			want string
		}{{at, "nm13-evil-king-chick"}, {math.Nextafter(at, 1), "nm13-phantom-angel"}} {
			f := newMap13Fixture(t, "alt")
			f.arriveMap13(t, map13Mask[k], 4, 6)
			f.rng.floats = []float64{tc.r}
			f.moveOK(t, dungeon.DirectionNorth)
			if ids := f.spawnedIDs(); !slices.Equal(ids, []string{tc.want}) {
				t.Fatalf("k=%d r=%v: monsters %v", k, tc.r, ids)
			}
			if !slices.Equal(f.run.ConsumedEvents, []string{"Z"}) {
				t.Fatalf("k=%d: consumed %v", k, f.run.ConsumedEvents)
			}
			f.consume()
			f.moveTo(4, 6)
			f.moveOK(t, dungeon.DirectionNorth)
			if len(f.run.Enemies) != 0 || f.rng.calls() != 0 {
				t.Fatalf("k=%d: spent Z %+v draws %d", k, f.run, f.rng.calls())
			}
		}
	}
}

// Q heals HP then MP, each from its own (rand(20) + 25) × L draw with L = 4 + k
// after Z. A fallen member gets nothing; its share goes to the actor. Once only.
func TestNativeMap13_Recovery(t *testing.T) {
	for _, r := range []float64{0, math.Nextafter(1, 0)} {
		f := newMap13Party(t, 4, 5)
		f.arriveMap13(t, map13Mask[2], 4, 5, "Z")
		f.setVitality(t, "lead", 1, 0)
		f.setVitality(t, "ally", 0, 0)
		f.rng.floats = slices.Repeat([]float64{r}, 8)
		f.moveOK(t, dungeon.DirectionNorth)
		if len(f.run.Enemies) != 0 {
			t.Fatalf("r=%v: %+v", r, f.run)
		}
		base := (20*r + 25) * 6
		heal := int(base * (0.9 + 0.3*r))
		lead, ally := *f.member(t, "lead"), *f.member(t, "ally")
		if lead.HP != 1+2*heal || lead.MP != 2*(heal+1) || ally.HP != 0 || ally.MP != 0 || !slices.Equal(f.run.ConsumedEvents, []string{"Z", "Q"}) {
			t.Fatalf("r=%v: lead %d/%d ally %d/%d (heal %d) consumed %v", r, lead.HP, lead.MP, ally.HP, ally.MP, heal, f.run.ConsumedEvents)
		}
		f.moveTo(4, 5)
		if err := f.move("lead", dungeon.DirectionNorth); err != nil || f.rng.calls() != 0 || f.member(t, "lead").HP != lead.HP {
			t.Fatalf("r=%v: spent Q healed again (draws %d) err=%v", r, f.rng.calls(), err)
		}
	}
}

// Treasures need W (d), R (c), B (b), Y (e), k > 1 (f), k > 2 (g) and k > 3
// (h, unreachable: k = 4 always routes to EX). An unavailable cell is a
// passage with no flag or mark; an available one shows 宝 and opens once.
func TestNativeMap13_TreasureGating(t *testing.T) {
	cells := []struct {
		sym       byte
		from      [2]int
		dir       dungeon.Direction
		available func(uint8) bool
	}{
		{'d', [2]int{4, 3}, dungeon.DirectionNorth, func(m uint8) bool { return m&1 != 0 }},
		{'c', [2]int{4, 2}, dungeon.DirectionWest, func(m uint8) bool { return m&2 != 0 }},
		{'b', [2]int{4, 2}, dungeon.DirectionEast, func(m uint8) bool { return m&8 != 0 }},
		{'e', [2]int{4, 2}, dungeon.DirectionNorth, func(m uint8) bool { return m&4 != 0 }},
		{'f', [2]int{3, 2}, dungeon.DirectionNorth, func(m uint8) bool { return bits.OnesCount8(m) > 1 }},
		{'g', [2]int{5, 2}, dungeon.DirectionNorth, func(m uint8) bool { return bits.OnesCount8(m) > 2 }},
		{'h', [2]int{4, 1}, dungeon.DirectionNorth, func(m uint8) bool { return bits.OnesCount8(m) > 3 }},
	}
	// Each channel alone, k = 2 and 3, and the EX-only k = 4 for h's gate.
	for _, mask := range []uint8{1, 2, 4, 8, 3, 13, 15} {
		f := newMap13Fixture(t, "chest")
		f.arriveMap13(t, mask, 4, 1, "Z", "Q", "V")
		tiles := f.observe("chest").Map.Tiles // centred on e (4,1)
		f.moveTo(4, 2)
		center := f.observe("chest")
		shown := map[byte]string{'h': tiles[0][1], 'f': tiles[1][0], 'g': tiles[1][2], 'c': tiles[2][0], 'd': tiles[2][1], 'b': tiles[2][2], 'e': center.Map.Tiles[0][1]}
		for _, c := range cells {
			want, tile := c.available(mask), "□"
			if want {
				tile = "宝"
			}
			if shown[c.sym] != tile {
				t.Fatalf("mask %04b: %c shows %q, want %q", mask, c.sym, shown[c.sym], tile)
			}
			for entry := range 2 {
				f.moveTo(c.from[0], c.from[1])
				err := f.move("chest", c.dir)
				treasure := want && entry == 0
				if err != nil || (len(f.run.Boxes) != 0) != treasure || slices.Contains(f.run.ConsumedEvents, string(c.sym)) != want {
					t.Fatalf("mask %04b entry %d: %c boxes %d consumed %v err=%v", mask, entry, c.sym, len(f.run.Boxes), f.run.ConsumedEvents, err)
				}
				f.consume()
			}
		}
	}
}

// Z, Q and V show their marks only until spent.
func TestNativeMap13_DestinationMarks(t *testing.T) {
	f := newMap13Fixture(t, "marks")
	tiles := func(consumed ...string) []string {
		t.Helper()
		f.arriveMap13(t, 1, 4, 4, consumed...)
		v := f.observe("marks")
		f.moveTo(4, 5)
		q := f.observe("marks")
		if f.rng.calls() != 0 {
			t.Fatalf("observe draws %d", f.rng.calls())
		}
		return []string{v.Map.Tiles[0][1], q.Map.Tiles[0][1], v.Map.Tiles[2][1]}
	}
	if got := tiles(); !slices.Equal(got, []string{"◎", "○", "◎"}) {
		t.Fatalf("unspent V/Q/Z %v", got)
	}
	if got := tiles("Z", "Q", "V"); !slices.Equal(got, []string{"□", "□", "□"}) {
		t.Fatalf("spent V/Q/Z %v", got)
	}
}
