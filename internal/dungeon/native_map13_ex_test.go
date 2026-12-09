package dungeon_test

import (
	"math"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
)

// EX destination (map/13/_EX.cgi): passages (4,6) and (4,5), Q (4,4), V (4,3);
// treasures d (4,2), c (3,2), b (5,2), e (4,1), f (3,1), g (5,1), fixed h (4,0).
func (f *nativeFixture) arriveMap13EX(t *testing.T, channels uint8, x, y int, consumed ...string) {
	t.Helper()
	f.arriveMap13(t, channels, x, y, consumed...)
	f.run.MapVariant = 3
}

// Q is EX's first event, so L = 3 + k: HP then MP from independent
// (rand(20) + 25) × L draws, the fallen member's share to the actor, once.
func TestNativeMap13_EXRecovery(t *testing.T) {
	for k := 1; k <= 4; k++ {
		for _, r := range []float64{0, math.Nextafter(1, 0)} {
			f := newMap13Party(t, 4, 5)
			f.arriveMap13EX(t, uint8(1<<k-1), 4, 5)
			f.setVitality(t, "lead", 1, 0)
			f.setVitality(t, "ally", 0, 0)
			f.rng.floats = slices.Repeat([]float64{r}, 8)
			f.moveOK(t, dungeon.DirectionNorth)
			heal := int((20*r + 25) * float64(3+k) * (0.9 + 0.3*r))
			lead, ally := *f.member(t, "lead"), *f.member(t, "ally")
			if lead.HP != 1+2*heal || lead.MP != 2*(heal+1) || ally.HP != 0 || len(f.run.Enemies) != 0 || !slices.Equal(f.run.ConsumedEvents, []string{"Q"}) {
				t.Fatalf("k=%d r=%v: lead %d/%d ally %d (heal %d) consumed %v", k, r, lead.HP, lead.MP, ally.HP, heal, f.run.ConsumedEvents)
			}
			f.moveTo(4, 5)
			if err := f.move("lead", dungeon.DirectionNorth); err != nil || f.rng.calls() != 0 || f.member(t, "lead").HP != lead.HP {
				t.Fatalf("k=%d r=%v: spent Q healed again (draws %d) err=%v", k, r, f.rng.calls(), err)
			}
		}
	}
}

// V installs the phantom default field, spawns the lord between its phantoms
// and names them for the redirect, then applies the special boss field; once.
func TestNativeMap13_EXMainBoss(t *testing.T) {
	f := newMap13Fixture(t, "ex")
	f.arriveMap13EX(t, 15, 4, 4, "Q")
	f.moveOK(t, dungeon.DirectionNorth)
	want := []string{"nm13-discuis-phantom-a", "nm13-discuis", "nm13-discuis-phantom-b"}
	if ids := f.spawnedIDs(); !slices.Equal(ids, want) {
		t.Fatalf("EX bosses %v", ids)
	}
	e := f.run.Enemies
	if p := f.run.Phantom; p == nil || p.Target != e[1] || !slices.Equal(p.Copies, []string{e[0], e[2]}) {
		t.Fatalf("phantom roster %+v for %v", p, e)
	}
	if fl := f.run.Battle.Fields; fl.Default != "phantom" || fl.Temporary != "" || !f.run.Battle.SpecialBossField || !slices.Equal(f.run.ConsumedEvents, []string{"Q", "V"}) {
		t.Fatalf("fields %+v special %v consumed %v", fl, f.run.Battle.SpecialBossField, f.run.ConsumedEvents)
	}
	f.run.DiscardEncounter()
	if f.run.Phantom != nil {
		t.Fatal("discarded encounter kept its phantom roster")
	}
	f.moveTo(4, 4)
	f.moveOK(t, dungeon.DirectionNorth)
	if len(f.run.Enemies) != 0 || f.rng.calls() != 0 || f.run.Battle.Fields.Default != "phantom" {
		t.Fatalf("spent V %+v draws %d", f.run, f.rng.calls())
	}
}

// The normal V records no phantom roster and leaves the default field alone.
func TestNativeMap13_NormalMainBossHasNoPhantom(t *testing.T) {
	f := newMap13Fixture(t, "normal")
	f.arriveMap13(t, 1, 4, 4, "Z", "Q")
	f.moveOK(t, dungeon.DirectionNorth)
	if len(f.run.Enemies) != 3 || f.run.Phantom != nil || f.run.Battle.Fields.Default != "" {
		t.Fatalf("normal V: enemies %v phantom %+v fields %+v", f.run.Enemies, f.run.Phantom, f.run.Battle.Fields)
	}
}

// EX's ordinary treasures open for any channel set, once each, and show 宝
// until spent; h's fixed chests count every player, fallen included, but no
// allied NPC (_npc_action.cgi:555–598).
func TestNativeMap13_EXTreasureUngated(t *testing.T) {
	cells := []struct {
		sym  byte
		from [2]int
		dir  dungeon.Direction
	}{
		{'d', [2]int{4, 3}, dungeon.DirectionNorth},
		{'c', [2]int{4, 2}, dungeon.DirectionWest},
		{'b', [2]int{4, 2}, dungeon.DirectionEast},
		{'e', [2]int{4, 2}, dungeon.DirectionNorth},
		{'f', [2]int{3, 2}, dungeon.DirectionNorth},
		{'g', [2]int{5, 2}, dungeon.DirectionNorth},
	}
	for _, mask := range []uint8{1, 15} {
		f := newMap13Party(t, 4, 2)
		f.arriveMap13EX(t, mask, 4, 2, "Q", "V")
		if v := f.observe("lead"); v.Map.Tiles[1][0] != "宝" || v.Map.Tiles[1][2] != "宝" || v.Map.Tiles[0][1] != "宝" {
			t.Fatalf("mask %04b: marks %v", mask, v.Map.Tiles)
		}
		for _, c := range cells {
			for entry := range 2 {
				f.moveTo(c.from[0], c.from[1])
				if err := f.move("lead", c.dir); err != nil || (len(f.run.Boxes) != 0) != (entry == 0) || !slices.Contains(f.run.ConsumedEvents, string(c.sym)) {
					t.Fatalf("mask %04b entry %d: %c boxes %d consumed %v err=%v", mask, entry, c.sym, len(f.run.Boxes), f.run.ConsumedEvents, err)
				}
				f.consume()
			}
		}
		f.moveTo(4, 1)
		if v := f.observe("lead"); v.Map.Tiles[0][1] != "宝" || v.Map.Tiles[1][0] != "□" {
			t.Fatalf("mask %04b: h/f marks %v", mask, v.Map.Tiles)
		}
		f.setVitality(t, "ally", 0, 0)
		helper := *f.member(t, "lead")
		helper.ID, helper.NPC, helper.RosterIdentity = "helper", true, "calling-1"
		f.run.Battle.Actors = append(f.run.Battle.Actors, helper)
		f.moveOK(t, dungeon.DirectionNorth)
		if len(f.run.Boxes) != 2 || slices.ContainsFunc(f.run.Boxes, func(b runhost.TreasureBox) bool { return !b.Fixed || b.ItemID != "item-268" }) {
			t.Fatalf("mask %04b: h chests %+v", mask, f.run.Boxes)
		}
		f.consume()
		f.moveTo(4, 1)
		if f.moveOK(t, dungeon.DirectionNorth); len(f.run.Boxes) != 0 {
			t.Fatalf("mask %04b: spent h chests %+v", mask, f.run.Boxes)
		}
	}
}
