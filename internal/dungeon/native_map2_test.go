package dungeon_test

import (
	"errors"
	"slices"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

func map2Hero(id string, hp int) corecharacter.Character {
	c := createTestChar(id, 30, hp, 900, 900)
	c.JobLevel = 5
	return c
}

// placeMap2 opens variant 1, then sets floor, position, round and flags.
func (f *nativeFixture) placeMap2(t *testing.T, id string, variant, x, y, round int, consumed ...string) {
	t.Helper()
	f.placeNative(t, dungeon.NativeMap2ID, id, 1, x, y, round)
	f.run.MapVariant, f.run.RoundLimit, f.run.ConsumedEvents = variant, []int{30, 30, 30, 40, 40, 40, 40, 50, 50, 50, 50}[variant-1], consumed
}

func TestNativeMap2_CatalogAndInitialFloors(t *testing.T) {
	d := mapDef(t, dungeon.NativeMap2ID)
	if d.RoundLimit != 30 || d.LeaderJobLevel != 5 || len(d.Variants) != 11 {
		t.Fatalf("limit=%d job=%d variants=%d", d.RoundLimit, d.LeaderJobLevel, len(d.Variants))
	}
	// Entry skips files with "_": only 1.cgi–3.cgi open a room.
	f := newNativeFixture(t, map2Hero("start", 5000))
	f.rng.ints = []int{5} // 5 % 3 = 2
	if err := f.openRaw(dungeon.NativeMap2ID, "start"); err != nil {
		t.Fatal(err)
	}
	if r := f.run; r.MapVariant != 3 || r.PosX != 2 || r.PosY != 4 || r.Round != 0 || r.RoundLimit != 30 {
		t.Fatalf("open %+v", r)
	}
}

// Floor 1 F (event_F: _1–_3, never _4) keeps position and round; floor 2's limit is 40.
func TestNativeMap2_RouteCarriesPositionAndRound(t *testing.T) {
	f := newNativeFixture(t, map2Hero("route", 5000))
	f.placeMap2(t, "route", 1, 1, 0, 5, "7")
	if view := f.observe("route"); view.Floor != 1 || view.FloorName != "落穴の塔１階" {
		t.Fatalf("floor 1 view %+v", view)
	}
	f.rng.ints = []int{2}
	f.moveOK(t, dungeon.DirectionWest)
	if r := f.run; len(r.Enemies) != 0 || r.MapVariant != 6 || r.PosX != 0 || r.PosY != 0 || r.Round != 6 || r.RoundLimit != 40 ||
		len(r.Boxes) != 0 || !slices.Equal(r.ConsumedEvents, []string{"7"}) || f.rng.intCalls != 1 || f.rng.floatCalls != 0 {
		t.Fatalf("route %+v draws=%d/%d", r, f.rng.intCalls, f.rng.floatCalls)
	}
	if view := f.observe("route"); view.Floor != 2 || view.FloorName != "落穴の塔２階" || view.Round != 6 || view.RoundLimit != 40 {
		t.Fatalf("view %+v", view)
	}

	// Third floor F leads to the vault (___1–___3); second floor F always to __1.
	for _, tc := range []struct {
		from, x, y, draw, want, floorNo int
		floorName                       string
	}{
		{4, 2, 3, 0, 8, 3, "落穴の塔３階"},
		{8, 1, 1, 1, 10, 4, "落穴の塔４階[宝物庫]"},
	} {
		g := newNativeFixture(t, map2Hero("up", 5000))
		g.placeMap2(t, "up", tc.from, tc.x, tc.y, 10, "8", "B:1:1")
		g.rng.ints = []int{tc.draw}
		dir := dungeon.DirectionSouth
		if tc.from == 8 {
			dir = dungeon.DirectionNorth
		}
		g.moveOK(t, dir)
		if g.run.MapVariant != tc.want || g.run.RoundLimit != 50 {
			t.Fatalf("from %d: %+v", tc.from, g.run)
		}
		if v := g.observe("up"); v.Floor != tc.floorNo || v.FloorName != tc.floorName {
			t.Fatalf("from %d view %+v", tc.from, v)
		}
	}
}

// T draws the destination, then int(base × (0.9 + rand(0.3))) per member.
func TestNativeMap2_PitfallDamageBasesAndDestinations(t *testing.T) {
	for _, tc := range []struct {
		name                string
		variant, x, y, draw int
		dir                 dungeon.Direction
		tx, ty              int
		float               float64
		wantVariant, damage int
	}{
		{"floor2 min", 4, 2, 2, 1, dungeon.DirectionSouth, 2, 3, 0, 2, 27},
		{"floor2 max", 5, 0, 2, 0, dungeon.DirectionSouth, 0, 3, 0.9999, 1, 35},
		{"floor3", 8, 1, 3, 3, dungeon.DirectionNorth, 1, 2, 0.5, 7, 73},
		{"floor3 max", 8, 0, 2, 0, dungeon.DirectionEast, 1, 2, 0.9999, 4, 83},
		{"vault", 10, 1, 3, 0, dungeon.DirectionSouth, 1, 4, 0, 8, 36},
		{"vault max", 9, 0, 2, 0, dungeon.DirectionSouth, 0, 3, 0.9999, 8, 47},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeFixture(t, map2Hero("pit", 5000))
			f.placeMap2(t, "pit", tc.variant, tc.x, tc.y, 10)
			f.rng.ints, f.rng.floats = []int{tc.draw}, []float64{tc.float}
			f.moveOK(t, tc.dir)
			if r := f.run; r.MapVariant != tc.wantVariant || r.PosX != tc.tx || r.PosY != tc.ty || r.Round != 11 ||
				f.member(t, "pit").HP != 5000-tc.damage || len(r.Enemies) != 0 || len(r.Boxes) != 0 || len(r.ConsumedEvents) != 0 {
				t.Fatalf("pitfall %+v hp=%d", r, f.member(t, "pit").HP)
			}
		})
	}
}

// _1/_3 T at (2,3) drops into floor 1 variant 3's wall cell; the party walks out.
func TestNativeMap2_PitfallMayLandInAWall(t *testing.T) {
	f := newNativeFixture(t, map2Hero("wall", 5000))
	f.placeMap2(t, "wall", 4, 2, 2, 10)
	f.rng.ints = []int{2}
	f.moveOK(t, dungeon.DirectionSouth)
	if f.run.MapVariant != 3 || f.run.PosX != 2 || f.run.PosY != 3 {
		t.Fatalf("landing %+v", f.run)
	}
	if err := f.move("wall", dungeon.DirectionNorth); err != nil {
		t.Fatalf("leaving the wall cell: %v", err)
	}
}

// ___3 T at (1,2) lands on __1's own T, which stays untriggered until entered again.
func TestNativeMap2_PitfallLandingDispatchesNothingAndRepeats(t *testing.T) {
	f := newNativeFixture(t, map2Hero("again", 5000))
	f.placeMap2(t, "again", 11, 1, 1, 10)
	f.rng.ints, f.rng.floats = []int{0}, []float64{0}
	f.moveOK(t, dungeon.DirectionSouth)
	if f.run.MapVariant != 8 || f.run.PosX != 1 || f.run.PosY != 2 || f.rng.intCalls != 1 || f.rng.floatCalls != 1 {
		t.Fatalf("landing %+v draws=%d/%d", f.run, f.rng.intCalls, f.rng.floatCalls)
	}
	// Q is a quiet passage: no spawn draw.
	f.rng.intCalls, f.rng.floatCalls = 0, 0
	if err := f.move("again", dungeon.DirectionWest); err != nil || f.rng.calls() != 0 {
		t.Fatalf("Q err=%v draws=%d", err, f.rng.calls())
	}
	f.rng.ints, f.rng.floats = []int{0}, []float64{0}
	f.moveOK(t, dungeon.DirectionEast)
	if f.run.MapVariant != 4 || f.run.Round != 13 {
		t.Fatalf("repeat %+v", f.run)
	}
}

// A pitfall to a lower-limit floor can leave the round above the limit.
func TestNativeMap2_PitfallAboveTheLowerLimitExhaustsMovement(t *testing.T) {
	f := newNativeFixture(t, map2Hero("late", 5000))
	f.placeMap2(t, "late", 4, 2, 2, 34)
	f.rng.ints = []int{0}
	f.moveOK(t, dungeon.DirectionSouth)
	if f.run.Round != 35 || f.run.RoundLimit != 30 {
		t.Fatalf("after pitfall %+v", f.run)
	}
	if err := f.move("late", dungeon.DirectionNorth); !errors.Is(err, dungeon.ErrMovementExhausted) {
		t.Fatalf("move err=%v", err)
	}
	if view := f.observe("late"); view.Round != 35 || view.RoundLimit != 30 || view.Floor != 1 {
		t.Fatalf("view %+v", view)
	}
}

func TestNativeMap2_PitfallHitsEveryMember(t *testing.T) {
	f := newNativeFixture(t, map2Hero("lead", 5000))
	f.chars.chars["ally"] = map2Hero("ally", 5000)
	if err := f.open(t, dungeon.NativeMap2ID, 1, "lead", "ally"); err != nil {
		t.Fatal(err)
	}
	f.run.MapVariant, f.run.RoundLimit, f.run.PosX, f.run.PosY, f.run.Round = 4, 40, 2, 2, 1
	f.rng.ints, f.rng.floats = []int{0}, []float64{0, 0.9999}
	f.moveOK(t, dungeon.DirectionSouth)
	if lead, ally := f.member(t, "lead").HP, f.member(t, "ally").HP; lead != 5000-27 || ally != 5000-35 {
		t.Fatalf("hp lead=%d ally=%d", lead, ally)
	}
}

// A pitfall that fells the whole roster keeps the room (legacy _trap_d never
// ends the quest); the fallen can no longer move.
func TestNativeMap2_PitfallFellsThePartyWithoutEndingTheRoom(t *testing.T) {
	f := newNativeFixture(t, map2Hero("frail", 20))
	f.placeMap2(t, "frail", 4, 2, 2, 10)
	f.rng.ints = []int{0}
	f.moveOK(t, dungeon.DirectionSouth)
	if f.member(t, "frail").HP != 0 || f.run.Round != 11 {
		t.Fatalf("pitfall %+v", f.run)
	}
	if err := f.move("frail", dungeon.DirectionNorth); !errors.Is(err, dungeon.ErrActorFallen) {
		t.Fatalf("fallen move err=%v", err)
	}
}

// 7 (two cells, stage 3 boss) and 8 (stage 4 boss) are once per run across floors.
func TestNativeMap2_FloorBossesAreOncePerRun(t *testing.T) {
	f := newNativeFixture(t, map2Hero("boss", 5000))
	f.placeMap2(t, "boss", 1, 0, 2, 3)
	f.moveOK(t, dungeon.DirectionNorth)
	if got := f.spawnedIDs(); !slices.Equal(got, []string{"ordinary-03-boss-10", "ordinary-03-boss-28"}) {
		t.Fatalf("7 %v", got)
	}
	if !slices.Contains(f.run.ConsumedEvents, "7") {
		t.Fatalf("7 not consumed %+v", f.run.ConsumedEvents)
	}
	f.defeatEnemies()
	f.moveTo(2, 0)
	f.moveOK(t, dungeon.DirectionWest)
	if len(f.spawned()) != 0 || f.rng.calls() != 0 {
		t.Fatalf("second 7 %+v rng=%d", f.run, f.rng.calls())
	}

	g := newNativeFixture(t, map2Hero("golem", 5000))
	g.placeMap2(t, "golem", 4, 0, 4, 3)
	g.moveOK(t, dungeon.DirectionEast)
	if got := g.spawned(); len(got) == 0 || got[0] != "ゴーレム" {
		t.Fatalf("8 %v", got)
	}
}

// Floor 1 loads stage 2, 3 or 4 per spawning request (int(rand(3)+2)).
func TestNativeMap2_PassageDrawsTheFloorStage(t *testing.T) {
	f := newNativeFixture(t, map2Hero("spawn", 5000))
	f.placeMap2(t, "spawn", 1, 0, 2, 3)
	f.rng.floats, f.rng.ints = []float64{0.5}, []int{1, 3}
	f.moveOK(t, dungeon.DirectionEast)
	if got := f.spawned(); len(got) == 0 || got[0] != "メイジバットA" {
		t.Fatalf("spawn %v", got)
	}
}

func TestNativeMap2_VaultTreasureAndMarks(t *testing.T) {
	f := newNativeFixture(t, map2Hero("vault", 5000))
	f.placeMap2(t, "vault", 9, 1, 2, 10)
	tiles := func() []string { return f.observe("vault").Map.Tiles[2] }
	if got := tiles(); !slices.Equal(got, []string{"□", "宝", "□"}) {
		t.Fatalf("row below %v", got)
	}
	f.moveOK(t, dungeon.DirectionSouth)
	if len(f.run.Boxes) == 0 || !slices.Equal(f.run.ConsumedEvents, []string{"2"}) {
		t.Fatalf("after 2 %+v", f.run)
	}
	f.openBoxes()
	f.run.PosY = 2
	if got := tiles(); !slices.Equal(got, []string{"□", "□", "□"}) {
		t.Fatalf("opened row %v", got)
	}

	// The third floor shows F, an unbeaten B, and blank Q/T.
	g := newNativeFixture(t, map2Hero("third", 5000))
	g.placeMap2(t, "third", 8, 1, 1, 10)
	if v := g.observe("third"); !slices.Equal(v.Map.Tiles[0], []string{"■", "凸", "■"}) || !slices.Equal(v.Map.Tiles[2], []string{"　", "　", "　"}) {
		t.Fatalf("third floor %v", v.Map.Tiles)
	}
	g.moveTo(1, 2)
	if v := g.observe("third"); v.Map.Tiles[0][1] != "◎" {
		t.Fatalf("boss mark %v", v.Map.Tiles)
	}
	g.run.ConsumedEvents = []string{"B:1:1"}
	if v := g.observe("third"); v.Map.Tiles[0][1] != "□" {
		t.Fatalf("beaten boss mark %v", v.Map.Tiles)
	}
}
