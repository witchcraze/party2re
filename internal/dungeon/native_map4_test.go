package dungeon_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

func map4Hero(id string, maxHP int) corecharacter.Character {
	c := createTestChar(id, 30, maxHP, 900, 900)
	c.JobLevel, c.JobID = 9, "job-01"
	return c
}

func TestNativeMap4_CatalogTranscribesLayouts(t *testing.T) {
	d := mapDef(t, dungeon.NativeMap4ID)
	if d.RoundLimit != 70 || d.LeaderJobLevel != 9 || len(d.Variants) != 7 {
		t.Fatalf("map4 catalog %+v", d)
	}
	for i, f := range d.Variants {
		// The start's only exit is the message cell.
		if f.Width != 11 || f.Height != 10 || f.StartX != 0 || f.StartY != 0 || f.Grid[0][1] != 'M' || f.Grid[1][0] != '1' {
			t.Fatalf("variant %d layout %+v", i+1, f)
		}
	}
}

// event_0 replaces the base spawn: the mover loses int(MaxHP × 0.02 + 0.5)
// without an encounter or an RNG draw (map/4/1.cgi:24).
func TestNativeMap4_AttritionBoundaries(t *testing.T) {
	for _, tc := range []struct{ maxHP, loss int }{{24, 0}, {25, 1}, {74, 1}, {75, 2}} {
		t.Run(fmt.Sprint(tc.maxHP), func(t *testing.T) {
			f := newNativeFixture(t, map4Hero("walker", tc.maxHP))
			f.placeNative(t, dungeon.NativeMap4ID, "walker", 1, 2, 0, 2)
			f.moveOK(t, dungeon.DirectionEast)
			if len(f.run.Enemies) != 0 || len(f.run.Boxes) != 0 || f.rng.calls() != 0 {
				t.Fatalf("passage %+v rng=%d", f.run, f.rng.calls())
			}
			if got := f.member(t, "walker").HP; got != tc.maxHP-tc.loss {
				t.Fatalf("HP %d, want loss %d", got, tc.loss)
			}
		})
	}
}

// Non-passage cells cost nothing; M is a once-only message.
func TestNativeMap4_MessageCostsNothing(t *testing.T) {
	f := newNativeFixture(t, map4Hero("reader", 500))
	f.placeNative(t, dungeon.NativeMap4ID, "reader", 1, 2, 0, 2)
	for range 2 {
		f.moveOK(t, dungeon.DirectionWest)
		f.moveTo(2, 0)
	}
	if f.member(t, "reader").HP != 500 || !slices.Equal(f.run.ConsumedEvents, []string{"M"}) || f.rng.calls() != 0 {
		t.Fatalf("message %+v", f.run)
	}
}

// Only the mover pays; a fallen mover stops while the living ally continues,
// and an all-fallen party keeps the room.
func TestNativeMap4_ActorOnlyDeathAndContinuation(t *testing.T) {
	f := newNativeFixture(t, map4Hero("lead", 100))
	f.chars.chars["ally"] = map4Hero("ally", 100)
	f.startNativeParty(t, dungeon.NativeMap4ID, 1, 2, 0)
	f.setVitality(t, "lead", 1, 0)
	f.moveOK(t, dungeon.DirectionEast)
	if f.member(t, "lead").HP != 0 || f.member(t, "ally").HP != 100 {
		t.Fatalf("after fall %+v", f.run.Battle.Actors)
	}
	if err := f.move("lead", dungeon.DirectionEast); !errors.Is(err, dungeon.ErrActorFallen) {
		t.Fatalf("fallen mover err=%v", err)
	}
	if err := f.move("ally", dungeon.DirectionEast); err != nil {
		t.Fatal(err)
	}
	if f.member(t, "ally").HP != 98 || f.member(t, "lead").HP != 0 {
		t.Fatalf("ally move %+v", f.run.Battle.Actors)
	}
	f.setVitality(t, "ally", 1, 0)
	if err := f.move("ally", dungeon.DirectionWest); err != nil {
		t.Fatal(err)
	}
	if f.member(t, "ally").HP != 0 || len(f.moves("lead")) != 4 {
		t.Fatalf("all fallen %+v", f.run.Battle.Actors)
	}
}

// H: rand(2) < 1 heals HP base 40, else MP base 40 +1, on a uniform roster
// member; one flag covers every H cell (variant 4 has two).
func TestNativeMap4_RecoveryBranchesAndOnce(t *testing.T) {
	for _, tc := range []struct {
		name           string
		branch         float64
		wantHP, wantMP int
	}{{"hp", 0.4, 136, 10}, {"mp", 0.5, 100, 47}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeFixture(t, map4Hero("healer", 500))
			f.placeNative(t, dungeon.NativeMap4ID, "healer", 4, 4, 4, 2)
			f.setVitality(t, "healer", 100, 10)
			f.member(t, "healer").MaxMP = 200
			// Branch, roster pick, then the amount roll at its 0.9 floor.
			f.rng.floats = []float64{tc.branch, 0, 0}
			f.moveOK(t, dungeon.DirectionEast)
			m := *f.member(t, "healer")
			if m.HP != tc.wantHP || m.MP != tc.wantMP {
				t.Fatalf("HP %d MP %d, want %d/%d", m.HP, m.MP, tc.wantHP, tc.wantMP)
			}
			// The second H cell (7,7) does nothing and draws nothing.
			f.moveTo(7, 6)
			f.moveOK(t, dungeon.DirectionSouth)
			if again := f.member(t, "healer"); again.HP != m.HP || again.MP != m.MP || f.rng.calls() != 0 {
				t.Fatalf("second H applied: %+v rng=%d", again, f.rng.calls())
			}
		})
	}
}

// A fallen pick heals the actor instead (_skill.cgi:9635–9638).
func TestNativeMap4_RecoveryRedirectsFallenPickToActor(t *testing.T) {
	f := newNativeFixture(t, map4Hero("lead", 500))
	f.chars.chars["ally"] = map4Hero("ally", 500)
	f.startNativeParty(t, dungeon.NativeMap4ID, 4, 4, 4)
	f.setVitality(t, "lead", 100, 0)
	f.setVitality(t, "ally", 0, 0)
	f.rng.floats = []float64{0, 0.75, 0} // HP branch, pick the fallen ally
	f.moveOK(t, dungeon.DirectionEast)
	if f.member(t, "lead").HP != 136 || f.member(t, "ally").HP != 0 {
		t.Fatalf("redirect %+v", f.run.Battle.Actors)
	}
}

// B (base event) and b (map event) are independent once-only bosses.
func TestNativeMap4_BossesAreIndependentAndOnce(t *testing.T) {
	f := newNativeFixture(t, map4Hero("hunter", 50000))
	f.placeNative(t, dungeon.NativeMap4ID, "hunter", 1, 7, 0, 2)
	for range 2 {
		f.moveOK(t, dungeon.DirectionEast)
		if len(f.spawned()) == 0 {
			t.Fatalf("boss %+v", f.run)
		}
		f.defeatEnemies()
	}
	f.moveTo(8, 0)
	f.moveOK(t, dungeon.DirectionEast)
	if len(f.spawned()) != 0 {
		t.Fatalf("B revisit %+v", f.run)
	}
}
