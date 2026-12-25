package dungeon_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Map17 main floor (map/17/1.cgi), x across, y down. Start S (11,16); B (7,14)
// below b (7,13); switch 7 (9,4) beside a 9 at (10,4); stairs U at (3,16) and
// (16,16); hidden stairs 2 (9,14) below door z (9,12).
func map17Hero(id string) corecharacter.Character {
	c := createTestChar(id, 60, 1_000_000, 1, 900) // survives and never wins
	c.JobLevel, c.JobID, c.Stats.MaxMP, c.Stats.MP = 40, "job-01", 900, 900
	return c
}

// newMap17Fixture opens map17 for id at its start after the first advance.
func newMap17Fixture(t *testing.T, id string) *nativeFixture {
	t.Helper()
	f := newNativeFixture(t, map17Hero(id))
	if err := f.open(t, dungeon.NativeMap17ID, 1, id); err != nil {
		t.Fatal(err)
	}
	f.run.Round = 1
	f.rng.ints, f.rng.floats, f.rng.intCalls, f.rng.floatCalls = nil, nil, 0, 0
	return f
}

func TestNativeMap17PharaohResponse(t *testing.T) {
	ctx := t.Context()
	f := newRunFixture(t, 1)
	f.cfg.Dungeons = nil
	f.restart(t)
	c := f.character(t, 0)
	c.JobLevel = 40
	if err := f.chars.Update(ctx, c); err != nil {
		t.Fatal(err)
	}
	a := runhost.Admission{ActorID: c.ID, Name: "delve", StageID: dungeon.NativeMap17ID, Speed: 3}
	entry, err := f.svc.Enroll(ctx, c.PlayerID, "start-"+c.ID, a)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	if receipt, err := f.svc.ReplaySolo(ctx, c.PlayerID, "start-"+c.ID, a); err != nil || receipt == nil || receipt.Command.RunID != runID {
		t.Fatalf("committed enrollment replay: %+v, %v", receipt, err)
	}
	f.send(t, runID, 0, "advance", "")
	f.stage(t, runID, func(r *dungeon.Run) { r.PosX, r.PosY = 9, 11 })
	f.send(t, runID, 0, "north", "")
	f.stage(t, runID, func(r *dungeon.Run) {
		toughen(r.Actor(c.ID))
		f.hold(r, r.Enemies[0])
	})
	f.reseed(t, drawRNG{f: .2}) // normal attack, then curse
	f.send(t, runID, 0, "defend", "")
	r := f.run(t, runID)
	npc := enemyAt(t, r, 0)
	if npc.Jobs.JobID != "job-505" || !r.LastActions[npc.ID].Equal(f.clock.Now()) || npc.Curse != 3 {
		t.Fatalf("Pharaoh response: %+v", npc)
	}
	f.reseed(t, drawRNG{f: .5})
	f.send(t, runID, 0, "defend", "")
	if got := f.run(t, runID).Actor(npc.ID); got.Curse != 0 || got.MP != npc.MP-99 {
		t.Fatalf("response after reload: %+v", got)
	}
}

func (f *nativeFixture) map17State(t *testing.T) (st struct {
	Under  int  `json:"under"`
	Raised bool `json:"raised"`
}) {
	t.Helper()
	if len(f.run.MapState) > 0 {
		if err := json.Unmarshal(f.run.MapState, &st); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

// Map17 is listed for leader job level 40.
func TestNativeMap17_CatalogAndFloorLimits(t *testing.T) {
	hero := map17Hero("lead")
	hero.JobLevel = 39
	f := newNativeFixture(t, hero)
	for _, level := range []int{39, 40} {
		maps, err := f.room.ListDungeons(t.Context(), corecharacter.Character{ID: hero.ID, JobLevel: level})
		if err != nil || slices.ContainsFunc(maps, func(d dungeon.Dungeon) bool { return d.ID == dungeon.NativeMap17ID }) != (level == 40) {
			t.Fatalf("job level %d: got %d maps, err=%v", level, len(maps), err)
		}
	}
	if err := f.openRaw(dungeon.NativeMap17ID, "lead"); err != nil {
		t.Fatal(err)
	}
	if err := f.room.AdmitMemberForTest(t.Context(), f.run, "lead"); !errors.Is(err, dungeon.ErrJobLevelRequired) {
		t.Fatalf("leader at job level 39: %v", err)
	}
	d := mapDef(t, dungeon.NativeMap17ID)
	if d.RoundLimit != 200 || d.LeaderJobLevel != 40 || d.Initial != 1 || len(d.Variants) != 5 {
		t.Fatalf("map17 %+v", d)
	}
	if main := d.Variants[0]; main.StartX != 11 || main.StartY != 16 || main.Width != 20 || main.Height != 20 {
		t.Fatalf("main floor geometry %+v", main)
	}
	// Every main-floor stair lands on the underground stair at its coordinate.
	for y, row := range d.Variants[0].Grid {
		for x := range len(row) {
			if row[x] != 'U' {
				continue
			}
			for v := 1; v <= 3; v++ {
				if got := d.Variants[v].Grid[y][x]; got != 'u' || d.Variants[v].RoundLimit != 0 {
					t.Fatalf("floor %d at (%d,%d): %q", v+1, x, y, got)
				}
			}
		}
	}
}

// Encounters fire when 5r ≤ t: t = 1 + visited j/k, or 0 with the key; b
// switches the pool; 9 never spawns.
func TestNativeMap17_EncounterRate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		consumed []string
		r        float64
		monster  string
	}{
		{"t=1 boundary", nil, 0.2, "nm17-blood-hand"},
		{"t=1 above", nil, 0.2001, ""},
		{"t=2", []string{"j"}, 0.4, "nm17-blood-hand"},
		{"t=3", []string{"j", "k"}, 0.6, "nm17-blood-hand"},
		{"t=3 above", []string{"j", "k"}, 0.6001, ""},
		{"key", []string{"j", "k", "Y"}, 0.0001, ""},
		{"after b", []string{"b"}, 0.2, "nm17-sphinx-a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newMap17Fixture(t, "rate")
			f.consume(tc.consumed...)
			f.rng.floats, f.rng.ints = []float64{tc.r}, []int{0}
			f.moveOK(t, dungeon.DirectionEast)
			ids := f.spawnedIDs()
			if tc.monster == "" {
				if len(ids) != 0 {
					t.Fatalf("spawned %v", ids)
				}
				return
			}
			if !slices.Contains(ids, tc.monster) {
				t.Fatalf("enemies %v, want %s", ids, tc.monster)
			}
		})
	}
	f := newMap17Fixture(t, "nine")
	f.moveTo(10, 3) // (10,4) below is a 9
	f.rng.floats = []float64{0}
	if err := f.move("nine", dungeon.DirectionSouth); err != nil || f.rng.calls() != 0 || len(f.run.Enemies) != 0 {
		t.Fatalf("9 drew %d or spawned: %v", f.rng.calls(), err)
	}
}

// B fights once; b installs den; afterwards B turns the party back north and
// spends the round.
func TestNativeMap17_SealingGate(t *testing.T) {
	f := newMap17Fixture(t, "gate")
	f.moveTo(7, 15)
	f.moveOK(t, dungeon.DirectionNorth)
	if ids := f.spawnedIDs(); !slices.Equal(ids, []string{"nm17-golem-a", "nm17-sphinx-guard-a", "nm17-sphinx-guard-b", "nm17-golem-b"}) || !slices.Contains(f.run.ConsumedEvents, "B") {
		t.Fatalf("B enemies %v consumed %v", ids, f.run.ConsumedEvents)
	}
	f.consume()
	f.moveOK(t, dungeon.DirectionNorth)
	if !slices.Contains(f.run.ConsumedEvents, "b") || f.run.PosY != 13 || len(f.run.Enemies) != 0 {
		t.Fatalf("b state %s consumed %v y %d", f.run.MapState, f.run.ConsumedEvents, f.run.PosY)
	}
	round := f.run.Round
	// The wall draws only the bumped face (1.cgi:123–126).
	if f.moveOK(t, dungeon.DirectionSouth); len(f.run.Enemies) != 0 || f.rng.calls() != 1 || f.member(t, "gate").Face != "＞＜" {
		t.Fatalf("sealed B: %+v draws %d", f.run, f.rng.calls())
	}
	if f.run.PosX != 7 || f.run.PosY != 13 || f.run.Round != round+1 {
		t.Fatalf("sealed B: (%d,%d) round %d/%d", f.run.PosX, f.run.PosY, f.run.Round, round)
	}
	if view := f.observe("gate"); view.Map.Tiles[2][1] != "■" {
		t.Fatalf("B after b shows %q", view.Map.Tiles[2][1])
	}
}

// The first stair draws the floor; every later stair reuses it, and u returns
// to the same coordinate.
func TestNativeMap17_UndergroundDrawnOnce(t *testing.T) {
	for draw := range 3 {
		f := newMap17Fixture(t, "under")
		f.moveTo(4, 16)
		round := f.run.Round
		f.rng.ints = []int{draw}
		f.moveOK(t, dungeon.DirectionWest)
		down := slices.Clone(f.run.MapState)
		if r := f.run; r.MapVariant != draw+2 || r.PosX != 3 || r.PosY != 16 || r.Round != round+1 || r.RoundLimit != 200 || f.map17State(t).Under != draw+1 {
			t.Fatalf("draw %d: variant %d at (%d,%d) round %d state %s", draw, r.MapVariant, r.PosX, r.PosY, r.Round, r.MapState)
		}
		if view := f.observe("under"); view.Floor != 2 {
			t.Fatalf("underground floor %+v", view)
		}
		// Step off the landing and back onto u.
		f.rng.floats = []float64{0.99}
		f.moveOK(t, dungeon.DirectionEast)
		f.moveOK(t, dungeon.DirectionWest)
		if r := f.run; r.MapVariant != 1 || r.PosX != 3 || r.PosY != 16 {
			t.Fatalf("u: variant %d at (%d,%d)", r.MapVariant, r.PosX, r.PosY)
		}
		if view := f.observe("under"); view.Floor != 1 {
			t.Fatalf("return main floor %+v", view)
		}
		f.moveTo(15, 16)
		f.rng.ints, f.rng.intCalls = []int{(draw + 1) % 3}, 0
		f.moveOK(t, dungeon.DirectionEast)
		if f.run.MapVariant != draw+2 || f.rng.intCalls != 0 || string(f.run.MapState) != string(down) {
			t.Fatalf("second stair: variant %d draws %d state %s", f.run.MapVariant, f.rng.intCalls, f.run.MapState)
		}
	}
}

// Switch 7 at (9,4) warps to (4,10); its branches depend on the raised walls.
func TestNativeMap17_Switches(t *testing.T) {
	for _, tc := range []struct {
		name   string
		raised bool
		floats []float64
		want   string // lowered, nothing, raised, warp, treasure
	}{
		{"nothing", false, []float64{0.33}, "nothing"},
		{"raise", false, []float64{0.34, 0.24}, "raised"},
		{"warp", false, []float64{0.34, 0.25, 0.49}, "warp"},
		{"treasure", false, []float64{0.34, 0.25, 0.5}, "treasure"},
		{"lower", true, []float64{0.49}, "lowered"},
		{"raised nothing", true, []float64{0.5, 0.33}, "nothing"},
		{"raised warp", true, []float64{0.5, 0.34, 0.49}, "warp"},
		{"raised treasure", true, []float64{0.5, 0.34, 0.5}, "treasure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newMap17Fixture(t, "switch")
			if tc.raised {
				f.run.MapState = json.RawMessage(`{"raised":true}`)
			}
			f.moveTo(8, 4)
			round := f.run.Round
			f.rng.floats = tc.floats
			f.moveOK(t, dungeon.DirectionEast)
			raised := f.map17State(t).Raised
			x, y := f.run.PosX, f.run.PosY
			if f.rng.floatCalls != len(tc.floats) || !slices.Contains(f.run.ConsumedEvents, "7") {
				t.Fatalf("draws %d consumed %v", f.rng.floatCalls, f.run.ConsumedEvents)
			}
			switch tc.want {
			case "lowered", "nothing", "raised":
				if raised != (tc.want == "raised" || tc.want == "nothing" && tc.raised) || x != 9 || y != 4 || len(f.run.Boxes) != 0 {
					t.Fatalf("%s: raised %t at (%d,%d) %+v", tc.want, raised, x, y, f.run)
				}
			case "warp":
				if raised != tc.raised || x != 4 || y != 10 || len(f.run.Boxes) != 0 || f.run.Round != round+1 {
					t.Fatalf("warp: raised %t at (%d,%d) round %d", raised, x, y, f.run.Round)
				}
				return
			case "treasure":
				if raised != tc.raised || x != 9 || y != 4 || len(f.run.Boxes) == 0 {
					t.Fatalf("treasure: raised %t at (%d,%d) %+v", raised, x, y, f.run)
				}
				return
			}
			after := slices.Clone(f.run.MapState)
			// The switch is spent, and the 9 beside it follows the walls.
			f.moveTo(8, 4)
			f.rng.floats = nil
			if err := f.move("switch", dungeon.DirectionEast); err != nil || f.rng.calls() != 0 {
				t.Fatalf("spent switch drew %d err=%v", f.rng.calls(), err)
			}
			if string(f.run.MapState) != string(after) {
				t.Fatal("spent switch changed state")
			}
			if view := f.observe("switch"); (view.Map.Tiles[1][2] == "■") != raised || view.Map.Tiles[1][1] != "●" {
				t.Fatalf("9 shows %q with raised=%t", view.Map.Tiles[1][2], raised)
			}
			round = f.run.Round
			err := f.move("switch", dungeon.DirectionEast)
			if raised {
				if err != nil || f.run.Round != round || f.run.PosX != 9 || f.member(t, "switch").Face != "＞＜" {
					t.Fatalf("raised 9: err=%v round %d/%d x %d", err, f.run.Round, round, f.run.PosX)
				}
			} else if err != nil || f.run.PosX != 10 {
				t.Fatalf("lowered 9: err=%v x %d", err, f.run.PosX)
			}
		})
	}
}

// Observation shows the marks and hides the hidden stairs and the drawn floor.
func TestNativeMap17_Observation(t *testing.T) {
	f := newMap17Fixture(t, "view")
	f.moveTo(9, 13)
	if got := f.observe("view").Map.Tiles; got[0][1] != "扉" || got[2][1] != "■" || got[1][2] != "□" {
		t.Fatalf("around z/2: %v", got)
	}
	f.moveTo(9, 3)
	if view := f.observe("view"); view.Map.Tiles[2][1] != "◇" {
		t.Fatalf("switch 7 shows %v", view.Map.Tiles)
	}
	f.moveTo(4, 16)
	f.rng.ints = []int{1}
	f.moveOK(t, dungeon.DirectionWest)
	raw, err := json.Marshal(f.observe("view"))
	if err != nil || strings.Contains(string(raw), "under") {
		t.Fatalf("observation leaks map state %s err=%v", raw, err)
	}
}

// Underground floor _1 (variant 2), x across, y down: J (3,14) below j (3,13);
// K (5,4) west of k (6,4); V (16,6) above v (16,7); centre x (10–12,13), rest
// n (9,11) above (9,12), key Y (9,10).
func newMap17Party(t *testing.T) *nativeFixture {
	t.Helper()
	f := newNativeFixture(t, map17Hero("lead"))
	f.chars.chars["ally"] = map17Hero("ally")
	f.startNativeParty(t, dungeon.NativeMap17ID, 1, 11, 16)
	return f
}

// The first of a pair is a treasure when rand(2) < 1, else the box; either way
// the visit counts, and the partner is then always a treasure.
func TestNativeMap17_TreasurePairs(t *testing.T) {
	for _, tc := range []struct {
		r        float64
		treasure bool
	}{{0.49, true}, {0.5, false}} {
		f := newMap17Fixture(t, "pair")
		f.setFloor(2, 3, 14)
		f.consume("J")
		f.rng.floats = []float64{tc.r}
		f.moveOK(t, dungeon.DirectionNorth)
		if tc.treasure != (len(f.run.Boxes) != 0) || !slices.Contains(f.run.ConsumedEvents, "j") || !tc.treasure && !slices.Contains(f.spawnedIDs(), "nm17-calamity-box") {
			t.Fatalf("j at r=%v: %+v", tc.r, f.run)
		}
		f.setFloor(2, 5, 4)
		f.consume("K")
		f.rng.floats = []float64{0.99}
		if f.moveOK(t, dungeon.DirectionEast); len(f.run.Boxes) == 0 {
			t.Fatalf("partner k: %+v", f.run)
		}
	}
}

// J fights once; a spent ambush is a plain passage.
func TestNativeMap17_RobberAmbushOnce(t *testing.T) {
	f := newMap17Fixture(t, "rob")
	f.setFloor(2, 3, 15)
	f.moveOK(t, dungeon.DirectionNorth)
	if !slices.Contains(f.spawnedIDs(), "nm17-robber-chief") || !slices.Contains(f.run.ConsumedEvents, "J") {
		t.Fatalf("J enemies %v consumed %v", f.spawnedIDs(), f.run.ConsumedEvents)
	}
	f.consume()
	f.setFloor(2, 3, 15)
	f.rng.floats = []float64{0.99}
	if f.moveOK(t, dungeon.DirectionNorth); len(f.run.Enemies) != 0 {
		t.Fatalf("spent J: %+v", f.run)
	}
}

// v spawns on every entry after its 1/2 trap draw; the trap lands before the
// spawn, so a member it fells starts the fight fallen. V marks once.
func TestNativeMap17_CorridorAmbush(t *testing.T) {
	for i, floats := range [][]float64{{0.49, 0, 0}, {0.5}} {
		f := newMap17Party(t)
		f.setFloor(2, 16, 5)
		f.moveOK(t, dungeon.DirectionSouth)
		if !slices.Contains(f.run.ConsumedEvents, "V") {
			t.Fatalf("V not spent: %v", f.run.ConsumedEvents)
		}
		f.rng.floats = floats
		f.moveOK(t, dungeon.DirectionSouth)
		loss := 0
		if i == 0 {
			loss = 90
		}
		if lead, ally := f.member(t, "lead").HP, f.member(t, "ally").HP; lead != 1_000_000-loss || ally != 1_000_000-loss {
			t.Fatalf("v trap: lead %d ally %d, want loss %d", lead, ally, loss)
		}
		if !slices.Contains(f.spawnedIDs(), "nm17-mask") || slices.Contains(f.run.ConsumedEvents, "v") {
			t.Fatalf("v enemies %v consumed %v", f.spawnedIDs(), f.run.ConsumedEvents)
		}
		// v has no once-key: the next entry spawns again, and its trap can
		// fell a weak member first.
		f.consume()
		f.moveTo(16, 6)
		f.setVitality(t, "ally", 50, 0)
		f.rng.floats = []float64{0.49, 0, 0}
		f.moveOK(t, dungeon.DirectionSouth)
		if !slices.Contains(f.spawnedIDs(), "nm17-mask") || f.member(t, "ally").HP != 0 {
			t.Fatalf("v again: enemies %v ally HP %d", f.spawnedIDs(), f.member(t, "ally").HP)
		}
	}
}

// x and X stay inert without the key; with it every x spawns after its 1/4
// trap draw, which lands first.
func TestNativeMap17_KeyArmsCentre(t *testing.T) {
	f := newMap17Fixture(t, "x")
	f.setFloor(2, 11, 13)
	if f.moveOK(t, dungeon.DirectionEast); len(f.run.Enemies) != 0 || f.rng.calls() != 0 || f.member(t, "x").HP != 1_000_000 {
		t.Fatalf("x without key: %+v draws %d", f.run, f.rng.calls())
	}
	for i, floats := range [][]float64{{0.24, 0}, {0.25}} {
		f.consume("Y")
		f.moveTo(11, 13)
		f.setVitality(t, "x", 1_000_000, 900)
		f.rng.floats = floats
		f.moveOK(t, dungeon.DirectionEast)
		loss := 0
		if i == 0 {
			loss = 90
		}
		if f.member(t, "x").HP != 1_000_000-loss || !slices.Contains(f.spawnedIDs(), "nm17-great-mask") {
			t.Fatalf("x with key: HP %d enemies %v", f.member(t, "x").HP, f.spawnedIDs())
		}
	}
}

// An exact-lethal ambush trap leaves the party fallen and the untouched boss
// in the room, which stays open.
func TestNativeMap17_AllFallenTrapKeepsAmbush(t *testing.T) {
	f := newMap17Fixture(t, "fall")
	f.consume("Y")
	f.setFloor(2, 11, 13)
	f.setVitality(t, "fall", 90, 0)
	round := f.run.Round
	f.rng.floats = []float64{0.24, 0}
	f.moveOK(t, dungeon.DirectionEast)
	if f.run.PosX != 12 || f.run.PosY != 13 || f.run.Round != round+1 || f.member(t, "fall").HP != 0 {
		t.Fatalf("after lethal ambush: %+v", f.run)
	}
	if ids := f.spawnedIDs(); len(ids) != 1 || ids[0] != "nm17-great-mask" {
		t.Fatalf("after lethal ambush enemies %v", ids)
	}
	if boss := f.run.Actor(f.run.Enemies[0]); boss.HP != boss.MaxHP && boss.MaxHP != 0 {
		t.Fatalf("boss touched: %+v", boss)
	}

	// Party v ambush where the last living member falls to the trap.
	party := newMap17Party(t)
	party.setFloor(2, 16, 6)
	party.setVitality(t, "lead", 90, 0)
	party.setVitality(t, "ally", 0, 0)
	party.rng.floats = []float64{0.49, 0, 0}
	party.moveOK(t, dungeon.DirectionSouth)
	if party.member(t, "lead").HP != 0 || !slices.Equal(party.spawnedIDs(), []string{"nm17-mask"}) {
		t.Fatalf("party v after: %+v", party.run)
	}
}

// The key opens main-floor z on every entry; without it z returns the party
// and spends the round.
func TestNativeMap17_KeyDoor(t *testing.T) {
	f := newMap17Fixture(t, "z")
	f.moveTo(9, 13)
	round := f.run.Round
	if f.moveOK(t, dungeon.DirectionNorth); f.run.PosY != 13 || f.run.Round != round+1 {
		t.Fatalf("locked z: y %d round %d/%d", f.run.PosY, f.run.Round, round)
	}
	// Y is picked up underground, then the door passes every time.
	f.setFloor(2, 9, 9)
	if f.moveOK(t, dungeon.DirectionSouth); !slices.Contains(f.run.ConsumedEvents, "Y") {
		t.Fatalf("Y not taken: %v", f.run.ConsumedEvents)
	}
	f.setFloor(1, 9, 13)
	for range 2 {
		if f.moveOK(t, dungeon.DirectionNorth); f.run.PosY != 12 {
			t.Fatalf("keyed z: y %d", f.run.PosY)
		}
		f.moveTo(9, 13)
		if mark := f.observe("z").Map.Tiles[0][1]; mark != "扉" || slices.Contains(f.run.ConsumedEvents, "z") {
			t.Fatalf("keyed z shows %q, events %v", mark, f.run.ConsumedEvents)
		}
	}
}

// n heals once: MP goes to living members only, by the 0.9–1.2 roll, capped.
func TestNativeMap17_Rest(t *testing.T) {
	for _, tc := range []struct {
		leadMP, want int
	}{{100, 339}, {800, 900}} {
		f := newMap17Party(t)
		f.setFloor(2, 9, 12)
		f.setVitality(t, "lead", 1_000_000, tc.leadMP)
		f.setVitality(t, "ally", 0, 10)
		f.moveOK(t, dungeon.DirectionNorth)
		if lead, ally := f.member(t, "lead"), f.member(t, "ally"); lead.MP != tc.want || ally.MP != 10 || !slices.Contains(f.run.ConsumedEvents, "n") {
			t.Fatalf("rest: lead MP %d (want %d) ally MP %d consumed %v", lead.MP, tc.want, ally.MP, f.run.ConsumedEvents)
		}
		f.moveTo(9, 12)
		f.setVitality(t, "lead", 1_000_000, 0)
		if err := f.move("lead", dungeon.DirectionNorth); err != nil || f.member(t, "lead").MP != 0 {
			t.Fatalf("spent rest healed again: %v", err)
		}
	}
}

// Underground marks; ambush cells look like passages.
func TestNativeMap17_UndergroundMarks(t *testing.T) {
	f := newMap17Fixture(t, "marks")
	f.setFloor(2, 16, 5)
	if view := f.observe("marks"); view.Map.Tiles[2][1] != "◇" {
		t.Fatalf("V %v", view.Map.Tiles)
	}
	f.setFloor(2, 11, 13)
	if view := f.observe("marks"); view.Map.Tiles[1][0] != "□" || view.Map.Tiles[1][2] != "□" {
		t.Fatalf("x cells %v", view.Map.Tiles)
	}
	f.setFloor(2, 9, 12)
	if view := f.observe("marks"); view.Map.Tiles[0][1] != "☆" {
		t.Fatalf("n %v", view.Map.Tiles)
	}
}

// Hidden stairs 2 lead to the closet on every entry; its U returns to (9,14)
// and its rest N heals once.
func TestNativeMap17_HiddenStairs(t *testing.T) {
	f := newMap17Fixture(t, "two")
	for range 2 {
		f.moveTo(9, 13)
		if f.moveOK(t, dungeon.DirectionSouth); f.run.MapVariant != 5 || f.run.PosX != 9 || f.run.PosY != 14 || f.run.RoundLimit != 200 {
			t.Fatalf("2: variant %d at (%d,%d)", f.run.MapVariant, f.run.PosX, f.run.PosY)
		}
		for _, dir := range []dungeon.Direction{dungeon.DirectionSouth, dungeon.DirectionSouth, dungeon.DirectionNorth, dungeon.DirectionNorth} {
			f.moveOK(t, dir)
		}
		if r := f.run; r.MapVariant != 1 || r.PosX != 9 || r.PosY != 14 || !slices.Contains(r.ConsumedEvents, "N") {
			t.Fatalf("closet U: variant %d at (%d,%d) consumed %v", r.MapVariant, r.PosX, r.PosY, r.ConsumedEvents)
		}
	}
}

// Z fights once; w does nothing before it, then saves its boss and the move
// to the secret room in one step. The boss keeps max HP 12000 over HP 6000.
func TestNativeMap17_Ascent(t *testing.T) {
	f := newMap17Fixture(t, "up")
	f.moveTo(10, 9)
	if f.moveOK(t, dungeon.DirectionWest); f.run.MapVariant != 1 || len(f.run.Enemies) != 0 {
		t.Fatalf("w before Z: %+v", f.run)
	}
	f.moveTo(9, 11)
	f.moveOK(t, dungeon.DirectionNorth)
	if ids := f.spawnedIDs(); !slices.Equal(ids, []string{"nm17-cobra-a", "nm17-pharaoh", "nm17-cobra-b"}) || !slices.Contains(f.run.ConsumedEvents, "Z") {
		t.Fatalf("Z enemies %v consumed %v", ids, f.run.ConsumedEvents)
	}
	f.consume()
	f.moveTo(10, 9)
	if view := f.observe("up"); view.Map.Tiles[1][0] != "凸" {
		t.Fatalf("w after Z shows %v", view.Map.Tiles)
	}
	f.moveOK(t, dungeon.DirectionWest)
	if r := f.run; r.MapVariant != 5 || r.PosX != 9 || r.PosY != 9 || r.RoundLimit != 200 || len(r.Enemies) != 1 || !slices.Contains(f.spawnedIDs(), "nm17-necro-pharaoh") {
		t.Fatalf("w: %+v enemies %v", r, f.spawnedIDs())
	}
	// 6000 × (0.9 + 0.3 × 0.99 − 0.1), solo
	if boss := f.run.Actor(f.run.Enemies[0]); boss.MaxHP != 12000 || boss.HP != 6582 {
		t.Fatalf("w boss HP %d/%d, want 6582/12000", boss.HP, boss.MaxHP)
	}
}

// Secret-room treasures by visited j/k: L opens at 1; M shows at 1 but opens
// at 2; Q and O show at 2 and never open. D holds fixed chests.
func TestNativeMap17_VaultThresholds(t *testing.T) {
	cells := []struct {
		name     byte
		from     [2]int
		dir      dungeon.Direction
		open     int
		viewFrom [2]int
		row, col int
	}{
		{'L', [2]int{9, 9}, dungeon.DirectionWest, 1, [2]int{9, 9}, 1, 0},
		{'M', [2]int{10, 10}, dungeon.DirectionEast, 2, [2]int{10, 10}, 1, 2},
		{'Q', [2]int{9, 10}, dungeon.DirectionSouth, 3, [2]int{10, 10}, 2, 0},
		{'O', [2]int{10, 9}, dungeon.DirectionNorth, 4, [2]int{9, 9}, 0, 2},
	}
	shows := map[byte]int{'L': 1, 'M': 1, 'Q': 2, 'O': 2}
	for visits, keys := range [][]string{nil, {"j"}, {"j", "k"}} {
		for _, c := range cells {
			f := newMap17Fixture(t, "vault")
			f.consume(keys...)
			f.setFloor(5, c.viewFrom[0], c.viewFrom[1])
			if view := f.observe("vault"); (view.Map.Tiles[c.row][c.col] == "宝") != (visits >= shows[c.name]) {
				t.Fatalf("%c at %d visits shows %q", c.name, visits, view.Map.Tiles[c.row][c.col])
			}
			f.moveTo(c.from[0], c.from[1])
			err := f.move("vault", c.dir)
			opened := err == nil && len(f.run.Boxes) != 0
			spent := slices.Contains(f.run.ConsumedEvents, string(c.name))
			if err != nil || opened != (visits >= c.open) || spent != opened {
				t.Fatalf("%c at %d visits: opened %t spent %t err=%v", c.name, visits, opened, spent, err)
			}
		}
	}
	f := newMap17Fixture(t, "vault")
	f.setFloor(5, 9, 8)
	if f.moveOK(t, dungeon.DirectionWest); len(f.run.Boxes) != 1 {
		t.Fatalf("D: %+v", f.run.Boxes)
	}
}

func TestNativeMap17_FloorNames(t *testing.T) {
	f := newMap17Fixture(t, "title")
	for _, tc := range []struct {
		variant   int
		wantFloor int
		wantName  string
	}{
		{1, 1, "王墓"},
		{2, 2, "王墓"},
		{3, 2, "王墓"},
		{4, 2, "王墓"},
		{5, 2, "王墓の秘室"},
	} {
		f.setFloor(tc.variant, 9, 9)
		if view := f.observe("title"); view.Floor != tc.wantFloor || view.FloorName != tc.wantName {
			t.Fatalf("variant %d floor %+v", tc.variant, view)
		}
	}
}
