package dungeon_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
)

// walk sends the leader's moves and fails on an encounter: a .99 draw never
// spawns on a passage.
func (f *runFixture) walk(t *testing.T, runID string, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		f.send(t, runID, 0, d, "")
		if r := f.run(t, runID); len(r.Enemies) != 0 || len(r.Boxes) != 0 {
			t.Fatalf("%s at (%d,%d): enemies %v boxes %d", d, r.PosX, r.PosY, r.Enemies, len(r.Boxes))
		}
	}
}

// clear resolves the current encounter as its combat would.
func (f *runFixture) clear(t *testing.T, runID string) {
	t.Helper()
	f.stage(t, runID, func(r *dungeon.Run) { r.DiscardEncounter() })
}

// A solo run plays each route on the real run host: the room opens at round
// 0, the first すすむ dispatches nothing, the puzzle transfers to the route
// its channels select, the destination events fire in order and the leader
// escapes. Reloads keep the run, a committed move replays its receipt and a
// stale command is rejected.
func TestRunMap13PlaysEachRouteToEscape(t *testing.T) {
	for _, tc := range []struct {
		name  string
		draw  int      // the altar's target draw: mask draw+1
		lit   []string // from the altar back to it, toggling the target's channels
		floor int
		boss  string
	}{
		// W only: k = 1 goes normal without a draw.
		{"normal", 0, []string{"north", "east", "north", "north", "north", "east", "west", "south", "south", "south", "west", "south"}, 2, "幻天使"},
		// B, R, W, Y: k = 4 always goes EX.
		{"EX", 14, []string{"west", "west", "north", "north", "north", "north", "east", "east", "east", "east", "south", "south", "south", "south", "west", "west"}, 3, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			f := newRunFixture(t, 1)
			f.cfg.Dungeons, f.cfg.RNG = dungeon.DefaultDungeonCatalog(), intnRNG{drawRNG: drawRNG{f: .99}, n: tc.draw}
			f.restart(t)
			c := f.character(t, 0)
			c.JobLevel = 80
			if err := f.chars.Update(ctx, c); err != nil {
				t.Fatal(err)
			}
			entry, err := f.svc.Enroll(ctx, c.PlayerID, "start-"+c.ID, runhost.Admission{ActorID: c.ID, Name: "delve", StageID: dungeon.NativeMap13ID, Speed: 3})
			if err != nil {
				t.Fatal(err)
			}
			runID := entry.Command.RunID
			if r := f.run(t, runID); r.Round != 0 || r.MapVariant != 1 || r.PosX != 4 || r.PosY != 7 {
				t.Fatalf("opened at round %d floor %d (%d,%d)", r.Round, r.MapVariant, r.PosX, r.PosY)
			}
			f.send(t, runID, 0, "advance", "")
			if r := f.run(t, runID); r.Round != 1 || r.PosY != 7 || len(r.Enemies) != 0 || len(r.MapState) != 0 {
				t.Fatalf("advance: round %d (%d,%d) enemies %v state %s", r.Round, r.PosX, r.PosY, r.Enemies, r.MapState)
			}

			f.walk(t, runID, "north") // the altar activates and discloses
			if r := f.run(t, runID); r.MapVariant != 1 || !strings.Contains(string(r.MapState), `"disclosed"`) {
				t.Fatalf("altar: floor %d state %s", r.MapVariant, r.MapState)
			}
			f.walk(t, runID, tc.lit...)
			r := f.run(t, runID)
			if r.MapVariant != tc.floor || r.PosX != 4 || r.PosY != 6 || r.RoundLimit != 80 {
				t.Fatalf("transfer: floor %d (%d,%d) state %s", r.MapVariant, r.PosX, r.PosY, r.MapState)
			}

			// A committed move replays its receipt after a reload; a stale command is rejected.
			move := f.send(t, runID, 0, "north", "")
			f.restart(t)
			committed := f.run(t, runID)
			if receipt, err := f.svc.Command(ctx, move); err != nil || receipt.Version != committed.Version || !reflect.DeepEqual(*committed, *f.run(t, runID)) {
				t.Fatalf("move replay: %+v err=%v", receipt, err)
			}
			f.clock.add(3 * time.Second)
			stale := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: move.Version, Action: "north"}
			if _, err := f.svc.Command(ctx, stale); !errors.Is(err, runhost.ErrConflict) || !reflect.DeepEqual(*committed, *f.run(t, runID)) {
				t.Fatalf("stale command: %v", err)
			}
			if tc.boss != "" { // Z: 10 × .99 > L − 1 spawns the first boss
				if len(committed.Enemies) != 1 || committed.Actor(committed.Enemies[0]).Name != tc.boss {
					t.Fatal("Z", committed.Enemies)
				}
				f.clear(t, runID)
			}

			hp := f.run(t, runID).Actor(c.ID).HP
			f.stage(t, runID, func(r *dungeon.Run) { r.Actor(c.ID).HP = 1 })
			f.walk(t, runID, "north") // Q
			if r := f.run(t, runID); r.Actor(c.ID).HP <= 1 || r.Actor(c.ID).HP > hp {
				t.Fatalf("Q healed to %d", r.Actor(c.ID).HP)
			}
			f.send(t, runID, 0, "north", "") // V
			f.restart(t)
			if r := f.run(t, runID); len(r.Enemies) != 3 || !r.Battle.SpecialBossField || (r.Phantom != nil) != (tc.floor == 3) {
				t.Fatalf("V: enemies %v special %v phantom %+v", r.Enemies, r.Battle.SpecialBossField, r.Phantom)
			}
			f.clear(t, runID)
			f.send(t, runID, 0, "north", "") // d: W is lit on both routes
			if r := f.run(t, runID); len(r.Boxes) == 0 || !slices.Equal(r.ConsumedEvents[len(r.ConsumedEvents)-3:], []string{"Q", "V", "d"}) {
				t.Fatalf("d: boxes %d consumed %v", len(r.Boxes), r.ConsumedEvents)
			}
			if tc.floor == 3 { // e and the fixed h
				f.clear(t, runID)
				f.send(t, runID, 0, "north", "")
				f.clear(t, runID)
				f.send(t, runID, 0, "north", "")
				if r := f.run(t, runID); len(r.Boxes) != 1 || !r.Boxes[0].Fixed || r.Boxes[0].ItemID != "item-268" {
					t.Fatalf("h: %+v", r.Boxes)
				}
			}

			f.send(t, runID, 0, "exit", "")
			if gone, err := f.store.FindRun(ctx, runID); err != nil || gone != nil {
				t.Fatal("escape kept the room", gone, err)
			}
		})
	}
}

// Under the phantom default field, an attack on the EX lord hits one of its
// phantoms while one is listed among the living enemies, and the lord once
// none is. The field, the roster and the special boss field survive reloads
// and a later encounter (_EX.cgi:39–46, _skill.cgi:9706–9714).
func TestRunMap13EXPhantomFieldRedirectsAttacks(t *testing.T) {
	f := newRunFixture(t, 1)
	hero := f.actors[0].ID
	runID := f.enterMap(t, mapDef(t, dungeon.NativeMap13ID))
	f.stage(t, runID, func(r *dungeon.Run) {
		r.MapVariant, r.RoundLimit, r.PosX, r.PosY = 3, 80, 4, 4
		r.ConsumedEvents = []string{"Q"}
	})
	f.send(t, runID, 0, "north", "") // V
	f.restart(t)
	r := f.run(t, runID)
	var names []string
	for i := range r.Enemies {
		names = append(names, enemyAt(t, r, i).Name)
	}
	if !slices.Equal(names, []string{"ディスキュイス@ファントムA", "ディスキュイス", "ディスキュイス@ファントムB"}) {
		t.Fatal("EX bosses", names)
	}
	phantoms, lord := []string{r.Enemies[0], r.Enemies[2]}, r.Enemies[1]
	kept := func(when string) {
		t.Helper()
		r := f.run(t, runID)
		if r.Battle.Fields.Default != "phantom" || r.Battle.Fields.Temporary != "" || !r.Battle.SpecialBossField {
			t.Fatalf("%s: fields %+v special %v", when, r.Battle.Fields, r.Battle.SpecialBossField)
		}
	}
	kept("reload")
	if a := r.Actor(hero); a.MaxHP > 999 || a.BaseStats.Attack > 255 {
		t.Fatal("special boss field caps", a.MaxHP, a.BaseStats)
	}
	if p := r.Phantom; p == nil || p.Target != lord || !slices.Equal(p.Copies, phantoms) {
		t.Fatal("phantom roster", p)
	}

	attack := func(fallen ...string) *dungeon.Run {
		t.Helper()
		f.stage(t, runID, func(r *dungeon.Run) {
			toughen(r.Actor(hero))
			r.Actor(hero).Attack = 3000
			for _, id := range r.Enemies {
				f.hold(r, id)
			}
			for _, id := range fallen {
				r.Actor(id).HP = 0
			}
		})
		f.reseed(t, drawRNG{f: .5}) // the attack hits
		before := f.run(t, runID)
		f.send(t, runID, 0, "attack", lord)
		f.restart(t)
		after := f.run(t, runID)
		for _, id := range append([]string{lord}, phantoms...) {
			if a := after.Actor(id); a != nil && a.HP > before.Actor(id).HP {
				t.Fatal(id, "healed")
			}
		}
		return after
	}
	before := f.run(t, runID)
	after := attack()
	hit := slices.IndexFunc(phantoms, func(id string) bool { return after.Actor(id).HP < before.Actor(id).HP })
	if after.Actor(lord).HP != before.Actor(lord).HP || hit < 0 || after.Actor(phantoms[1-hit]).HP != before.Actor(phantoms[1-hit]).HP {
		t.Fatal("redirect: lord", before.Actor(lord).HP, after.Actor(lord).HP, "phantoms", hit)
	}
	before = f.run(t, runID)
	if after = attack(phantoms...); after.Actor(lord).HP >= before.Actor(lord).HP {
		t.Fatal("lord alone", before.Actor(lord).HP, after.Actor(lord).HP)
	}

	f.stage(t, runID, func(r *dungeon.Run) {
		r.DiscardEncounter()
		r.PosX, r.PosY = 4, 5
	})
	f.send(t, runID, 0, "south", "") // the zero draw spawns envoys after the move's reset
	if r := f.run(t, runID); len(r.Enemies) == 0 || r.Phantom != nil {
		t.Fatal("later encounter", r.Enemies, r.Phantom)
	}
	kept("later encounter")
}
