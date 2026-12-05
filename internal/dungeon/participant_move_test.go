package dungeon_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// startMap1Party opens lead+ally on map1 variant 1 beside its locked door (4,0).
func startMap1Party(t *testing.T, allyJob string) *nativeFixture {
	t.Helper()
	f := newNativeFixture(t, map1Hero("lead", "job-01"))
	f.chars.chars["ally"] = map1Hero("ally", allyJob)
	f.startNativeParty(t, dungeon.NativeMap1ID, 1, 4, 0)
	return f
}

// Legacy registers the directions for every member (vs_dungeon.cgi:37–44) and
// the map event acts through the mover: the ally's job 9 opens the door.
func TestMove_LivingMemberMovesAsTheActor(t *testing.T) {
	f := startMap1Party(t, "job-09")
	if moves := f.moves("ally"); len(moves) != 4 {
		t.Fatalf("member moves %v", moves)
	}
	if err := f.move("ally", dungeon.DirectionWest); err != nil {
		t.Fatal(err)
	}
	if f.run.PosX != 3 || f.run.Round != 2 || !slices.Equal(f.run.ConsumedEvents, []string{"D"}) {
		t.Fatalf("member move %+v", f.run)
	}
}

// A fallen character cannot move (_battle.cgi:654–663); living members continue.
func TestMove_FallenActorIsRejected(t *testing.T) {
	f := startMap1Party(t, "job-01")
	f.setVitality(t, "lead", 0, 0)
	before := f.snapshot(t)
	if err := f.move("lead", dungeon.DirectionWest); !errors.Is(err, dungeon.ErrActorFallen) {
		t.Fatalf("fallen leader err=%v", err)
	}
	if !bytes.Equal(before, f.snapshot(t)) || f.rng.calls() != 0 {
		t.Fatalf("rejected move changed %+v rng=%d", f.run, f.rng.calls())
	}
	if err := f.move("ally", dungeon.DirectionWest); err != nil {
		t.Fatalf("living member err=%v", err)
	}
}

// startItem188PartyAt opens memberIDs on mapID's variant with holders
// carrying item 188, places them and fells fallenIDs.
func startItem188PartyAt(t *testing.T, chars map[string]corecharacter.Character, holders []string, mapID string, variant, x, y, round int, memberIDs, fallenIDs []string) *nativeFixture {
	t.Helper()
	f := newNativeFixture(t, chars[memberIDs[0]])
	for id, c := range chars {
		f.chars.chars[id] = c
	}
	for _, id := range holders {
		f.items[id] = []string{"item-188"}
	}
	if err := f.open(t, mapID, variant, memberIDs...); err != nil {
		t.Fatal(err)
	}
	f.run.PosX, f.run.PosY, f.run.Round = x, y, round
	for _, id := range fallenIDs {
		f.setVitality(t, id, 0, 0)
	}
	f.rng.ints, f.rng.floats, f.rng.intCalls, f.rng.floatCalls = nil, nil, 0, 0
	return f
}

func TestMove_Item188RevivesFallenMembersOnMove(t *testing.T) {
	chars := map[string]corecharacter.Character{
		"lead":   map4Hero("lead", 101),
		"mover":  map4Hero("mover", 500),
		"h2":     map4Hero("h2", 100),
		"stayed": map4Hero("stayed", 100),
	}
	f := startItem188PartyAt(t, chars, []string{"mover", "h2"}, dungeon.NativeMap4ID, 1, 1, 0, 2, []string{"lead", "mover", "h2", "stayed"}, []string{"lead", "stayed"})

	// First living holder triggers one draw per fallen member; second holder does not repeat.
	f.rng.floats = []float64{0.49, 0.5}
	if err := f.move("mover", dungeon.DirectionEast); err != nil {
		t.Fatal(err)
	}
	if f.rng.calls() != 2 {
		t.Fatalf("rng calls=%d, want 2 (single holder pass)", f.rng.calls())
	}
	if f.run.Round != 3 || f.run.PosX != 2 || f.run.PosY != 0 {
		t.Fatalf("step %+v", f.run)
	}
	if got := f.member(t, "lead").HP; got != 50 {
		t.Fatalf("revived leader HP=%d, want 50", got)
	}
	if got := f.member(t, "stayed").HP; got != 0 {
		t.Fatalf("unrevived member HP=%d, want 0", got)
	}
	// map4 passage attrition charges only the mover: int(500 * 0.02 + 0.5) = 10.
	if got := f.member(t, "mover").HP; got != 490 {
		t.Fatalf("mover HP=%d, want 490", got)
	}
}

func TestMove_Item188SkipsWhenNoHolderOrHolderFallen(t *testing.T) {
	for _, tc := range []struct {
		name    string
		holders []string
	}{
		{name: "no holder", holders: nil},
		{name: "holder fallen", holders: []string{"lead"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chars := map[string]corecharacter.Character{"lead": map4Hero("lead", 100), "ally": map4Hero("ally", 100)}
			f := startItem188PartyAt(t, chars, tc.holders, dungeon.NativeMap4ID, 1, 0, 0, 2, []string{"lead", "ally"}, []string{"lead"})
			f.rng.floats = []float64{0}
			if err := f.move("ally", dungeon.DirectionEast); err != nil {
				t.Fatal(err)
			}
			if f.member(t, "lead").HP != 0 || f.rng.calls() != 0 {
				t.Fatalf("unexpected revival or RNG draw: %+v rng=%d", f.run.Battle.Actors, f.rng.calls())
			}
		})
	}
}

func TestMove_WallHitsAndLimitRejectionDoNotRevive(t *testing.T) {
	t.Run("impassable wall", func(t *testing.T) {
		chars := map[string]corecharacter.Character{"lead": strongHero("lead"), "holder": strongHero("holder")}
		f := startItem188PartyAt(t, chars, []string{"holder"}, dungeon.NativeMap0ID, 1, 3, 0, 2, []string{"lead", "holder"}, []string{"lead"})
		f.rng.floats = []float64{0}
		before := f.snapshot(t)
		if err := f.move("holder", dungeon.DirectionSouth); err != nil {
			t.Fatalf("wall err=%v", err)
		}
		holder := f.member(t, "holder")
		if holder.Face != "＞＜" || f.rng.intCalls != 1 || f.rng.floatCalls != 0 {
			t.Fatalf("wall face %q, draws %d/%d", holder.Face, f.rng.intCalls, f.rng.floatCalls)
		}
		holder.Face = ""
		if !bytes.Equal(before, f.snapshot(t)) {
			t.Fatalf("wall changed state: %+v rng=%d", f.run, f.rng.calls())
		}
	})

	t.Run("map8 scatter wall", func(t *testing.T) {
		cLead := createTestChar("lead", 30, 100, 900, 900)
		cLead.JobLevel = 17
		cHolder := createTestChar("holder", 30, 100, 900, 900)
		cHolder.JobLevel = 17
		f := startItem188PartyAt(t, map[string]corecharacter.Character{"lead": cLead, "holder": cHolder}, []string{"holder"}, dungeon.NativeMap8ID, 1, 2, 0, 2, []string{"lead", "holder"}, []string{"lead"})
		f.rng.ints, f.rng.floats = []int{8, 1, 2}, []float64{0}
		if err := f.move("holder", dungeon.DirectionNorth); err != nil {
			t.Fatal(err)
		}
		if f.run.PosX != 5 || f.run.PosY != 4 || f.member(t, "holder").Face != "‾□‾;" ||
			f.member(t, "lead").HP != 0 || f.rng.floatCalls != 0 || f.rng.intCalls != 3 {
			t.Fatalf("scatter wall revived or drew float RNG: %+v int=%d float=%d", f.run, f.rng.intCalls, f.rng.floatCalls)
		}
	})

	t.Run("round limit", func(t *testing.T) {
		chars := map[string]corecharacter.Character{"lead": strongHero("lead"), "holder": strongHero("holder")}
		f := startItem188PartyAt(t, chars, []string{"holder"}, dungeon.NativeMap0ID, 1, 2, 4, 20, []string{"lead", "holder"}, []string{"lead"})
		f.rng.floats = []float64{0}
		before := f.snapshot(t)
		if err := f.move("holder", dungeon.DirectionWest); !errors.Is(err, dungeon.ErrMovementExhausted) {
			t.Fatalf("limit err=%v", err)
		}
		if !bytes.Equal(before, f.snapshot(t)) || f.rng.calls() != 0 {
			t.Fatalf("limit changed state: %+v rng=%d", f.run, f.rng.calls())
		}
	})
}

func TestMove_Item188RevivalPrecedesDestinationEvent(t *testing.T) {
	t.Run("treasure counts revived member", func(t *testing.T) {
		chars := map[string]corecharacter.Character{"lead": createTestChar("lead", 30, 100, 900, 900), "holder": createTestChar("holder", 30, 100, 900, 900)}
		f := startItem188PartyAt(t, chars, []string{"holder"}, dungeon.NativeMap0ID, 1, 3, 0, 2, []string{"lead", "holder"}, []string{"lead"})
		f.rng.floats = []float64{0}
		if err := f.move("holder", dungeon.DirectionEast); err != nil {
			t.Fatal(err)
		}
		if len(f.run.Boxes) != 2 || f.member(t, "lead").HP != 50 {
			t.Fatalf("treasure %+v, want 2 chests counting revived member", f.run)
		}
	})

	t.Run("boss meets the revived member", func(t *testing.T) {
		chars := map[string]corecharacter.Character{"lead": createTestChar("lead", 30, 101, 900, 900), "holder": createTestChar("holder", 30, 500, 900, 900)}
		f := startItem188PartyAt(t, chars, []string{"holder"}, dungeon.NativeMap0ID, 1, 2, 2, 2, []string{"lead", "holder"}, []string{"lead"})
		f.rng.floats = []float64{0, 0, 0, 0, 0, 0, 0} // revival, then the boss roll at its low bound
		if err := f.move("holder", dungeon.DirectionNorth); err != nil {
			t.Fatal(err)
		}
		boss := mapDef(t, dungeon.NativeMap0ID).Variants[0].Pools[0].Bosses[0]
		if got := f.spawned(); !slices.Equal(got, []string{boss.Name}) || f.member(t, "lead").HP != 50 {
			t.Fatalf("boss %v, lead HP %d", got, f.member(t, "lead").HP)
		}
	})
}
