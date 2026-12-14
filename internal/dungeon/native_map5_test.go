package dungeon_test

import (
	"slices"
	"strings"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// Variant 1 (map/5/1.cgi):
//
//	S0000IT140t
//	0111t111110
//	01000000010
//	01011101010
//	0I01L101000
//	01010001101
//	0T01I111100
//	0101I12100I
//	0001IIB1H13
func map5Hero(id, job string, hp int) corecharacter.Character {
	c := createTestChar(id, 30, hp, 900, 900)
	c.JobLevel, c.JobID, c.Stats.MaxMP = 11, job, 80
	return c
}

func TestNativeMap5_CatalogTranscribesLayouts(t *testing.T) {
	d := mapDef(t, dungeon.NativeMap5ID)
	if d.RoundLimit != 60 || d.LeaderJobLevel != 11 || len(d.Variants) != 4 {
		t.Fatalf("map5 catalog %+v", d)
	}
	starts := [][2]int{{0, 0}, {0, 0}, {2, 2}, {2, 2}}
	for i, f := range d.Variants {
		all := strings.Join(f.Grid, "")
		if f.Width != 11 || f.Height != 9 || f.StartX != starts[i][0] || f.StartY != starts[i][1] {
			t.Fatalf("variant %d geometry %+v", i+1, f)
		}
		for _, sym := range []string{"L", "B", "H"} {
			if strings.Count(all, sym) != 1 {
				t.Fatalf("variant %d has %d %s cells", i+1, strings.Count(all, sym), sym)
			}
		}
	}
}

// L is a once-only boss; its flag turns every I from wall to passage in view,
// while ★ stays (map/5/1.cgi:18–20,38–47). I is traversable either way.
func TestNativeMap5_LeverBossOnceAndReveal(t *testing.T) {
	f := newNativeFixture(t, map5Hero("lever", "job-01", 50000))
	f.placeNative(t, dungeon.NativeMap5ID, "lever", 1, 4, 5, 2) // south of L, north of I (4,6)
	view := func() [][]string {
		v := f.observe("lever")
		if v.Map == nil {
			t.Fatalf("observe %+v", v)
		}
		return v.Map.Tiles
	}
	if tiles := view(); tiles[0][1] != "★" || tiles[2][1] != "■" {
		t.Fatalf("before lever %v", tiles)
	}
	// The hidden passage is walkable before the lever and changes no state.
	f.moveOK(t, dungeon.DirectionSouth)
	if len(f.run.Enemies) != 0 || f.rng.calls() != 0 {
		t.Fatalf("I before lever %+v rng=%d", f.run, f.rng.calls())
	}
	f.moveOK(t, dungeon.DirectionNorth)
	f.moveOK(t, dungeon.DirectionNorth)
	if len(f.spawned()) == 0 || !slices.Equal(f.run.ConsumedEvents, []string{"L"}) {
		t.Fatalf("lever %+v", f.run)
	}
	f.defeatEnemies()
	f.moveOK(t, dungeon.DirectionSouth)
	if tiles := view(); tiles[0][1] != "★" || tiles[2][1] != "□" {
		t.Fatalf("after lever %v", tiles)
	}
	f.rng.intCalls, f.rng.floatCalls = 0, 0
	f.moveOK(t, dungeon.DirectionNorth)
	// A pulled lever draws only its line (map/5/1.cgi:49–51).
	if len(f.spawned()) != 0 || f.rng.calls() != 1 {
		t.Fatalf("lever replay %+v rng=%d", f.run, f.rng.calls())
	}
}

// T poisons the party for the ensuing encounter on every entry (map/5/1.cgi:24).
func TestNativeMap5_PoisonGasPrecedesEncounter(t *testing.T) {
	f := newNativeFixture(t, map5Hero("gas", "job-01", 100_000))
	f.placeNative(t, dungeon.NativeMap5ID, "gas", 1, 0, 6, 2) // west of T at (1,6)
	for range 2 {
		f.moveOK(t, dungeon.DirectionEast)
		if len(f.spawned()) == 0 || f.member(t, "gas").Status != corebattle.StatusDeadlyPoison {
			t.Fatalf("gas %+v", f.run)
		}
		f.defeatEnemies()
		f.rng.floats = []float64{0.99}
		f.moveOK(t, dungeon.DirectionWest)
	}
	if len(f.run.ConsumedEvents) != 0 {
		t.Fatalf("gas must not be once-only: %v", f.run.ConsumedEvents)
	}
}

// t hits every member with int(80 × (0.9 + rand(0.3))) on every entry; the
// fallen stay at 0 (map/5/1.cgi:25, vs_dungeon.cgi _trap_d).
func TestNativeMap5_ArrowTrapHitsEveryMember(t *testing.T) {
	f := newNativeFixture(t, map5Hero("lead", "job-01", 500))
	f.chars.chars["ally"] = map5Hero("ally", "job-01", 500)
	f.startNativeParty(t, dungeon.NativeMap5ID, 1, 4, 0) // north of t at (4,1)
	for _, tc := range []struct {
		floats             []float64
		wantLead, wantAlly int
	}{{[]float64{0, 0.99}, 428, 405}, {[]float64{0.99, 0}, 333, 333}} {
		f.rng.floats = tc.floats
		f.moveOK(t, dungeon.DirectionSouth)
		if f.member(t, "lead").HP != tc.wantLead || f.member(t, "ally").HP != tc.wantAlly || len(f.run.ConsumedEvents) != 0 {
			t.Fatalf("trap %+v", f.run.Battle.Actors)
		}
		f.rng.floats = []float64{0.99}
		f.moveOK(t, dungeon.DirectionNorth)
	}
	f.setVitality(t, "ally", 0, 0)
	f.rng.floats = []float64{0, 0}
	f.moveOK(t, dungeon.DirectionSouth)
	if f.member(t, "ally").HP != 0 || f.member(t, "lead").HP != 333-72 {
		t.Fatalf("fallen trap %+v", f.run.Battle.Actors)
	}
}

// H needs the acting character's job 43; another member's job does nothing.
// Success restores every member, reviving the fallen, once (map/5/1.cgi:26–37).
func TestNativeMap5_RemedyNeedsActingJob43AndRevives(t *testing.T) {
	f := newNativeFixture(t, map5Hero("lead", "job-01", 500))
	f.chars.chars["ally"] = map5Hero("ally", "job-43", 300)
	f.startNativeParty(t, dungeon.NativeMap5ID, 1, 8, 7) // north of H at (8,8)
	f.setVitality(t, "lead", 10, 0)
	f.setVitality(t, "ally", 20, 5)

	f.moveOK(t, dungeon.DirectionSouth)
	if f.member(t, "lead").HP != 10 || f.member(t, "ally").HP != 20 || len(f.run.ConsumedEvents) != 0 {
		t.Fatalf("non-qualifying actor %+v %v", f.run.Battle.Actors, f.run.ConsumedEvents)
	}

	f.setVitality(t, "lead", 0, 0)
	f.rng.floats = []float64{0.99}
	if err := f.move("ally", dungeon.DirectionNorth); err != nil {
		t.Fatal(err)
	}
	if err := f.move("ally", dungeon.DirectionSouth); err != nil {
		t.Fatal(err)
	}
	lead, ally := f.member(t, "lead"), f.member(t, "ally")
	if lead.HP != 500 || lead.MP != 80 || ally.HP != 300 || ally.MP != 80 || !slices.Equal(f.run.ConsumedEvents, []string{"H"}) {
		t.Fatalf("remedy %+v flags %v", f.run.Battle.Actors, f.run.ConsumedEvents)
	}

	f.setVitality(t, "ally", 1, 0)
	f.rng.floats = []float64{0.99}
	if err := f.move("ally", dungeon.DirectionNorth); err != nil {
		t.Fatal(err)
	}
	if err := f.move("ally", dungeon.DirectionSouth); err != nil {
		t.Fatal(err)
	}
	if ally := f.member(t, "ally"); ally.HP != 1 {
		t.Fatalf("remedy repeated %+v", ally)
	}
}
