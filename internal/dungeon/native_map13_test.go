package dungeon_test

import (
	"context"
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

func newMap13Fixture(t *testing.T, store dungeon.ActiveExpeditionStore, id string) *nativeFixture {
	t.Helper()
	catalog := append(dungeon.DefaultDungeonCatalog(), dungeon.NativeMap13())
	f := newNativeFixtureOn(t, store, map13Hero(id), dungeon.WithCustomDungeons(catalog))
	if _, err := f.svc.StartExpedition(context.Background(), id, dungeon.NativeMap13ID); err != nil {
		t.Fatal(err)
	}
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

func map13StateOf(t *testing.T, exp dungeon.ActiveExpedition) (st map13StateView) {
	t.Helper()
	if len(exp.MapState) > 0 {
		if err := json.Unmarshal(exp.MapState, &st); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

// enter moves from the approach cell into a main-floor event cell.
func (f *nativeFixture) enterMap13(t *testing.T, id string, from [2]int, dir dungeon.Direction) dungeon.ActiveExpedition {
	t.Helper()
	f.moveTo(t, id, from[0], from[1])
	if res, err := f.svc.Move(context.Background(), id, dir); err != nil || res.EventType != dungeon.EventMove {
		t.Fatalf("enter from %v: event %s err=%v", from, res.EventType, err)
	}
	return f.reload(t, id)
}

var (
	map13FromB     = [2]int{3, 6}
	map13FromC     = [2]int{3, 4}
	map13FromAltar = [2]int{4, 7}
)

func TestNativeMap13_UnlistedAndLayouts(t *testing.T) {
	for _, d := range dungeon.DefaultDungeonCatalog() {
		if d.ID == dungeon.NativeMap13ID {
			t.Fatal("map13 listed before its destination events")
		}
	}
	f := newNativeFixture(t, map13Hero("unlisted"))
	if _, err := f.svc.StartExpedition(context.Background(), "unlisted", dungeon.NativeMap13ID); !errors.Is(err, dungeon.ErrDungeonNotFound) {
		t.Fatalf("start err=%v", err)
	}
	if exp, err := f.svc.GetActiveExpedition(context.Background(), "unlisted"); err != nil || exp != nil {
		t.Fatalf("rejected start created %+v err=%v", exp, err)
	}

	d := dungeon.NativeMap13()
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
	ctx := context.Background()
	f := newMap13Fixture(t, memStore(), "toggle")
	tile := func() string {
		t.Helper()
		v, err := f.svc.ObserveExpedition(ctx, "toggle")
		if err != nil || v.Map == nil || v.ChannelTarget != nil {
			t.Fatalf("observe %+v err=%v", v, err)
		}
		return v.Map.Tiles[1][0] // B west of (3,6)
	}
	for i, want := range []int{8, 0, 8} {
		exp := f.enterMap13(t, "toggle", map13FromB, dungeon.DirectionWest)
		if st := map13StateOf(t, exp); st.Channels != want || len(exp.ConsumedEvents) != 0 || f.rng.calls() != 0 {
			t.Fatalf("entry %d: state %+v, flags %v, draws %d", i+1, st, exp.ConsumedEvents, f.rng.calls())
		}
		f.moveTo(t, "toggle", map13FromB[0], map13FromB[1])
		wantTile := "☆"
		if want != 0 {
			wantTile = "青"
		}
		if got := tile(); got != wantTile || f.rng.calls() != 0 {
			t.Fatalf("entry %d: B shows %q, draws %d", i+1, got, f.rng.calls())
		}
	}
	f.moveTo(t, "toggle", 4, 5)
	v, err := f.svc.ObserveExpedition(ctx, "toggle")
	if err != nil || v.Map.Tiles[0][1] != "灰" || v.Map.Tiles[2][1] != "★" {
		t.Fatalf("reroll/altar marks %v err=%v", v.Map.Tiles, err)
	}
}

func memStore() dungeon.ActiveExpeditionStore { return dungeon.NewMemoryExpeditionRepository() }

func newMap13Party(t *testing.T, x, y int) *nativeFixture {
	t.Helper()
	f := newNativeFixtureOn(t, memStore(), map13Hero("lead"), dungeon.WithCustomDungeons(append(dungeon.DefaultDungeonCatalog(), dungeon.NativeMap13())))
	f.chars.chars["ally"] = map13Hero("ally")
	f.startNativeParty(t, dungeon.NativeMap13ID, 1, x, y)
	return f
}

// The first altar visit draws at both bounds and discloses on mismatch; later
// visits never redraw; a reroll always redraws and flags a disclosed target.
func TestNativeMap13_AltarAndReroll(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		draw, target int
	}{{0, 1}, {14, 15}} {
		f := newMap13Fixture(t, memStore(), "altar")
		f.rng.ints = []int{tc.draw}
		exp := f.enterMap13(t, "altar", map13FromAltar, dungeon.DirectionNorth)
		if st := map13StateOf(t, exp); st != (map13StateView{Target: tc.target, Activated: true, Disclosed: tc.target}) || exp.MapVariant != 1 || f.rng.intCalls != 1 {
			t.Fatalf("draw %d: state %+v variant %d draws %d", tc.draw, st, exp.MapVariant, f.rng.intCalls)
		}
		f.rng.ints, f.rng.intCalls = []int{3}, 0
		if exp = f.enterMap13(t, "altar", map13FromAltar, dungeon.DirectionNorth); map13StateOf(t, exp).Target != tc.target || f.rng.intCalls != 0 {
			t.Fatalf("revisit redrew: %+v", map13StateOf(t, exp))
		}
	}

	// A reroll before activation is superseded by the altar's first draw.
	f := newMap13Fixture(t, memStore(), "reroll")
	f.rng.ints = []int{4}
	exp := f.enterMap13(t, "reroll", map13FromC, dungeon.DirectionEast)
	if st := map13StateOf(t, exp); st != (map13StateView{Target: 5}) || f.rng.intCalls != 1 || len(exp.ConsumedEvents) != 0 {
		t.Fatalf("pre-activation reroll %+v", st)
	}
	if v, err := f.svc.ObserveExpedition(ctx, "reroll"); err != nil || v.ChannelTarget != nil {
		t.Fatalf("undisclosed target observed: %+v err=%v", v.ChannelTarget, err)
	}
	f.rng.ints, f.rng.intCalls = []int{9}, 0
	exp = f.enterMap13(t, "reroll", map13FromAltar, dungeon.DirectionNorth)
	if st := map13StateOf(t, exp); st != (map13StateView{Target: 10, Activated: true, Disclosed: 10}) {
		t.Fatalf("altar after reroll %+v", st)
	}
	f.rng.ints = []int{1}
	exp = f.enterMap13(t, "reroll", map13FromC, dungeon.DirectionEast)
	if st := map13StateOf(t, exp); st != (map13StateView{Target: 2, Activated: true, Disclosed: 10, Rerolled: true}) {
		t.Fatalf("post-disclosure reroll %+v", st)
	}
	f.rng.ints = nil
	exp = f.enterMap13(t, "reroll", map13FromAltar, dungeon.DirectionNorth)
	if st := map13StateOf(t, exp); st != (map13StateView{Target: 2, Activated: true, Disclosed: 2}) {
		t.Fatalf("second disclosure %+v", st)
	}
}

// Every member observes the same disclosure, and observation never mutates.
func TestNativeMap13_DisclosureSharedByMembers(t *testing.T) {
	ctx := context.Background()
	f := newMap13Party(t, map13FromAltar[0], map13FromAltar[1])
	f.rng.ints = []int{9} // B+R: 1010
	f.enterMap13(t, "lead", map13FromAltar, dungeon.DirectionNorth)
	f.rng.ints = []int{0}
	before := f.enterMap13(t, "lead", map13FromC, dungeon.DirectionEast)
	f.rng.intCalls, f.rng.floatCalls = 0, 0
	for _, id := range []string{"lead", "ally"} {
		v, err := f.svc.ObserveExpedition(ctx, id)
		if err != nil || v.ChannelTarget == nil || !slices.Equal(v.ChannelTarget.Channels, []string{"blue", "red"}) || !v.ChannelTarget.RerolledSince {
			t.Fatalf("%s observes %+v err=%v", id, v.ChannelTarget, err)
		}
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), "white") {
			t.Fatalf("%s observation leaks the rerolled target: %s", id, raw)
		}
	}
	if after := f.reload(t, "lead"); after.Revision != before.Revision || f.rng.calls() != 0 {
		t.Fatalf("observation mutated: revision %d→%d, draws %d", before.Revision, after.Revision, f.rng.calls())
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
// same limit; stale competing steps never replace the accepted route.
func TestNativeMap13_TransferCarry(t *testing.T) {
	testMap14Stores(t, func(t *testing.T, store dungeon.ActiveExpeditionStore, id string) {
		f := newMap13Fixture(t, store, id)
		f.enterMap13(t, id, map13FromB, dungeon.DirectionWest) // B on: target 8 is draw 7
		exp := f.reload(t, id)
		exp.Round = 78
		if err := store.SaveActiveExpedition(context.Background(), exp); err != nil {
			t.Fatal(err)
		}
		f.moveTo(t, id, map13FromAltar[0], map13FromAltar[1])
		before := f.reload(t, id)
		f.rng.ints = []int{7}
		after := f.enterMap13(t, id, map13FromAltar, dungeon.DirectionNorth)
		if after.MapVariant != 2 || after.PosX != 4 || after.PosY != 6 || after.Round != 79 || after.RoundLimit != 80 || f.rng.calls() != 1 {
			t.Fatalf("transfer %+v, draws %d", after, f.rng.calls())
		}
		if st := map13StateOf(t, after); st != (map13StateView{Channels: 8, Target: 8, Activated: true}) {
			t.Fatalf("transferred state %+v", st)
		}
		if v, err := f.svc.ObserveExpedition(context.Background(), id); err != nil || v.Floor != 2 || v.FloorName != "幻魔の広間" || v.ChannelTarget != nil {
			t.Fatalf("destination view %+v err=%v", v, err)
		}
		f.rejectStaleMap14Step(t, id, before, after)

		// A spent Z is a passage that draws nothing.
		f.consume(t, id, "Z")
		if res, err := f.svc.Move(context.Background(), id, dungeon.DirectionNorth); err != nil || res.EventType != dungeon.EventMove || f.rng.calls() != 0 {
			t.Fatalf("Z cell: %+v draws %d err=%v", res.EventType, f.rng.calls(), err)
		}
		exhausted := f.reload(t, id)
		if exhausted.Round != 80 || !slices.Equal(exhausted.ConsumedEvents, []string{"Z"}) {
			t.Fatalf("round %d flags %v", exhausted.Round, exhausted.ConsumedEvents)
		}
		f.rng.intCalls, f.rng.floatCalls = 0, 0
		if _, err := f.svc.Move(context.Background(), id, dungeon.DirectionSouth); !errors.Is(err, dungeon.ErrMovementExhausted) || f.rng.calls() != 0 {
			t.Fatalf("round 80 move err=%v draws %d", err, f.rng.calls())
		}
		if got := f.reload(t, id); got.Revision != exhausted.Revision || !got.Controls(id).CanEscape {
			t.Fatalf("exhausted run changed or lost Escape: %+v", got)
		}
	})
}

// A two-member match draws the route: 5r ≤ k is EX.
func TestNativeMap13_PartyMatchDrawsRoute(t *testing.T) {
	for _, tc := range []struct {
		r    float64
		want int
	}{{0.2, 3}, {math.Nextafter(0.2, 1), 2}} {
		f := newMap13Party(t, map13FromB[0], map13FromB[1])
		f.enterMap13(t, "lead", map13FromB, dungeon.DirectionWest)
		f.moveTo(t, "lead", map13FromAltar[0], map13FromAltar[1])
		f.rng.ints, f.rng.floats = []int{7}, []float64{tc.r}
		if exp := f.enterMap13(t, "lead", map13FromAltar, dungeon.DirectionNorth); exp.MapVariant != tc.want || f.rng.intCalls != 1 || f.rng.floatCalls != 1 {
			t.Fatalf("r=%v: variant %d, draws %d/%d", tc.r, exp.MapVariant, f.rng.intCalls, f.rng.floatCalls)
		}
	}
}

// Passages spawn from each floor's pool: _data.cgi's weights on the main
// floor and _data_EX.cgi's single monster on EX.
func TestNativeMap13_PassagePools(t *testing.T) {
	ctx := context.Background()
	f := newMap13Fixture(t, memStore(), "pool")
	f.moveTo(t, "pool", 4, 5)
	f.rng.floats, f.rng.ints = []float64{0.5, 0}, []int{20}
	res, err := f.svc.Move(ctx, "pool", dungeon.DirectionWest)
	if err != nil || res.EventType != dungeon.EventBattle || !slices.Equal(monsterIDs(res.Monsters), []string{"nm13-crocter"}) {
		t.Fatalf("main passage %+v err=%v", res.Monsters, err)
	}
	f.setFloor(t, "pool", 3, 4, 6)
	exp := f.reload(t, "pool")
	exp.Encounter = nil
	if err := f.store.SaveActiveExpedition(ctx, exp); err != nil {
		t.Fatal(err)
	}
	f.rng.floats, f.rng.ints = []float64{0.5, 0}, nil
	res, err = f.svc.Move(ctx, "pool", dungeon.DirectionNorth)
	if err != nil || res.EventType != dungeon.EventBattle || !slices.Equal(monsterIDs(res.Monsters), []string{"nm13-phantom-envoy"}) {
		t.Fatalf("EX passage %+v err=%v", res.Monsters, err)
	}
}

// Normal destination (map/13/_1.cgi): Z (4,5), Q (4,4), V (4,3); treasures
// d (4,2), c (3,2), b (5,2), e (4,1), f (3,1), g (5,1), h (4,0).
// arriveMap13 puts the run on the normal destination with channels frozen.
func (f *nativeFixture) arriveMap13(t *testing.T, id string, channels uint8, x, y int, consumed ...string) {
	t.Helper()
	exp := f.reload(t, id)
	raw, err := json.Marshal(map13StateView{Channels: int(channels), Target: int(channels), Activated: true})
	if err != nil {
		t.Fatal(err)
	}
	exp.MapVariant, exp.RoundLimit, exp.PosX, exp.PosY, exp.MapState = 2, 80, x, y, raw
	exp.ConsumedEvents, exp.Encounter = consumed, nil
	if err := f.store.SaveActiveExpedition(context.Background(), exp); err != nil {
		t.Fatal(err)
	}
	f.rng.ints, f.rng.floats, f.rng.intCalls, f.rng.floatCalls = nil, nil, 0, 0
}

// map13Mask is W, W+R, W+R+Y for k = 1..3.
var map13Mask = [4]uint8{0, 1, 3, 7}

func TestNativeMap13_AlternateBoss(t *testing.T) {
	testMap14Stores(t, alternateBoss)
}

// Z spawns the first boss iff rand(10) > L − 1 with L = 3 + k, so
// P = (8 − k)/10, once; a stale step or reload never redraws it.
func alternateBoss(t *testing.T, store dungeon.ActiveExpeditionStore, id string) {
	ctx := context.Background()
	for k := 1; k <= 3; k++ {
		at := float64(2+k) / 10
		for _, tc := range []struct {
			r    float64
			want string
		}{{at, "nm13-evil-king-chick"}, {math.Nextafter(at, 1), "nm13-phantom-angel"}} {
			f := newMap13Fixture(t, store, id)
			f.arriveMap13(t, id, map13Mask[k], 4, 6)
			before := f.reload(t, id)
			f.rng.floats = []float64{tc.r}
			res, err := f.svc.Move(ctx, id, dungeon.DirectionNorth)
			if err != nil || res.EventType != dungeon.EventBoss || !slices.Equal(monsterIDs(res.Monsters), []string{tc.want}) {
				t.Fatalf("k=%d r=%v: event %s monsters %v err=%v", k, tc.r, res.EventType, monsterIDs(res.Monsters), err)
			}
			after := f.reload(t, id)
			if !slices.Equal(after.ConsumedEvents, []string{"Z"}) {
				t.Fatalf("k=%d: consumed %v", k, after.ConsumedEvents)
			}
			f.rejectStaleMap14Step(t, id, before, after)
			f.consume(t, id)
			f.moveTo(t, id, 4, 6)
			if res, err := f.svc.Move(ctx, id, dungeon.DirectionNorth); err != nil || res.EventType != dungeon.EventMove || f.rng.calls() != 0 {
				t.Fatalf("k=%d: spent Z event %s draws %d err=%v", k, res.EventType, f.rng.calls(), err)
			}
			if _, err := f.svc.Escape(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Q heals HP then MP, each from its own (rand(20) + 25) × L draw with L = 4 + k
// after Z. A fallen member gets nothing; its share goes to the actor. Once only.
func TestNativeMap13_Recovery(t *testing.T) {
	ctx := context.Background()
	for _, r := range []float64{0, math.Nextafter(1, 0)} {
		f := newMap13Party(t, 4, 5)
		f.arriveMap13(t, "lead", map13Mask[2], 4, 5, "Z")
		f.setVitality(t, "lead", "lead", 1, 0)
		f.setVitality(t, "lead", "ally", 0, 0)
		f.rng.floats = slices.Repeat([]float64{r}, 8)
		if res, err := f.svc.Move(ctx, "lead", dungeon.DirectionNorth); err != nil || res.EventType != dungeon.EventMove {
			t.Fatalf("r=%v: event %s err=%v", r, res.EventType, err)
		}
		base := (20*r + 25) * 6
		heal := int(base * (0.9 + 0.3*r))
		exp := f.reload(t, "lead")
		lead, ally := memberOf(t, exp, "lead"), memberOf(t, exp, "ally")
		if lead.CurrentHP != 1+2*heal || lead.CurrentMP != 2*(heal+1) || ally.CurrentHP != 0 || ally.CurrentMP != 0 || !slices.Equal(exp.ConsumedEvents, []string{"Z", "Q"}) {
			t.Fatalf("r=%v: lead %d/%d ally %d/%d (heal %d) consumed %v", r, lead.CurrentHP, lead.CurrentMP, ally.CurrentHP, ally.CurrentMP, heal, exp.ConsumedEvents)
		}
		f.moveTo(t, "lead", 4, 5)
		if _, err := f.svc.Move(ctx, "lead", dungeon.DirectionNorth); err != nil || f.rng.calls() != 0 || memberOf(t, f.reload(t, "lead"), "lead").CurrentHP != lead.CurrentHP {
			t.Fatalf("r=%v: spent Q healed again (draws %d) err=%v", r, f.rng.calls(), err)
		}
	}
}

// Treasures need W (d), R (c), B (b), Y (e), k > 1 (f), k > 2 (g) and k > 3
// (h, unreachable: k = 4 always routes to EX). An unavailable cell is a
// passage with no flag or mark; an available one shows 宝 and opens once.
func TestNativeMap13_TreasureGating(t *testing.T) {
	ctx := context.Background()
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
		f := newMap13Fixture(t, memStore(), "chest")
		f.arriveMap13(t, "chest", mask, 4, 1, "Z", "Q", "V")
		view, err := f.svc.ObserveExpedition(ctx, "chest")
		if err != nil {
			t.Fatal(err)
		}
		tiles := view.Map.Tiles // centred on e (4,1)
		f.moveTo(t, "chest", 4, 2)
		center, err := f.svc.ObserveExpedition(ctx, "chest")
		if err != nil {
			t.Fatal(err)
		}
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
				f.moveTo(t, "chest", c.from[0], c.from[1])
				res, err := f.svc.Move(ctx, "chest", c.dir)
				event := dungeon.EventMove
				if want && entry == 0 {
					event = dungeon.EventTreasure
				}
				exp := f.reload(t, "chest")
				if err != nil || res.EventType != event || slices.Contains(exp.ConsumedEvents, string(c.sym)) != want {
					t.Fatalf("mask %04b entry %d: %c event %s consumed %v err=%v", mask, entry, c.sym, res.EventType, exp.ConsumedEvents, err)
				}
				f.consume(t, "chest")
			}
		}
	}
}

// Z, Q and V show their marks only until spent.
func TestNativeMap13_DestinationMarks(t *testing.T) {
	ctx := context.Background()
	f := newMap13Fixture(t, memStore(), "marks")
	tiles := func(consumed ...string) []string {
		t.Helper()
		f.arriveMap13(t, "marks", 1, 4, 4, consumed...)
		v, err := f.svc.ObserveExpedition(ctx, "marks")
		if err != nil {
			t.Fatal(err)
		}
		f.moveTo(t, "marks", 4, 5)
		q, err := f.svc.ObserveExpedition(ctx, "marks")
		if err != nil || f.rng.calls() != 0 {
			t.Fatalf("observe err=%v draws %d", err, f.rng.calls())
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
