package dungeon_test

import (
	"errors"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
)

// chestHP is a chest's combat HP; an untouched chest keeps add_treasure's 1000.
func chestHP(b runhost.TreasureBox) int {
	if b.Defeated {
		return 0
	}
	if b.Combat == nil {
		return 1000
	}
	return b.Combat.HP
}

// chestBreaker toughens a, makes it job jobID and lets it pierce DF 1000.
func chestBreaker(a *corebattle.LifetimeActor, jobID string) {
	toughen(a)
	a.Jobs.JobID = jobID
	a.Attack, a.BaseStats.Attack = 2000, 2000
}

// Chests stand among the enemies (add_treasure, _npc_action.cgi:498–551):
// attacks and skills damage them, magic does nothing (魔無効), they never
// respond, とうぞくのはな names a content without opening it, and a destroyed
// chest stays empty while movement waits for the other chest (_susumu).
func TestRunChestsAreEnemySideTargets(t *testing.T) {
	f, runID, log := enterTreasure(t, 1, dungeon.NativeMap0ID, 1, 3, 0, "east")
	hero := f.actors[0].ID
	f.stage(t, runID, func(r *dungeon.Run) { chestBreaker(r.Actor(hero), "job-06") })
	f.reseed(t, drawRNG{f: .5}) // a zero draw would be evaded

	f.send(t, runID, 0, "job-6-entry-1", "box-1") // メラ
	r := f.run(t, runID)
	if chestHP(r.Boxes[0]) != 1000 || r.Actor(hero).MP != 98 || r.Actor(hero).HP != 5000 {
		t.Fatal("メラ on a 魔無効 chest", r.Boxes[0], r.Actor(hero).MP, r.Actor(hero).HP)
	}

	f.send(t, runID, 0, "attack", "box-1")
	r = f.run(t, runID)
	if hp := chestHP(r.Boxes[0]); hp <= 0 || hp >= 1000 || r.Actor(hero).HP != 5000 {
		t.Fatal("attack on a chest", hp, r.Actor(hero).HP)
	}

	// A fresh chest leaves the skill room below 1000.
	f.stage(t, runID, func(r *dungeon.Run) {
		chestBreaker(r.Actor(hero), "job-07")
		r.Boxes[0].Combat = nil
	})
	f.send(t, runID, 0, "job-7-entry-2", "box-1") // ゴールドハンマー
	f.restart(t)
	r = f.run(t, runID)
	if hp := chestHP(r.Boxes[0]); hp <= 0 || hp >= 1000 || r.Actor(hero).HP != 5000 || !r.Boxes[0].IsUnopened() {
		t.Fatal("skill on a chest", r.Boxes[0], r.Actor(hero).HP)
	}

	f.send(t, runID, 0, "job-7-entry-4", "box-2") // とうぞくのはな
	r = f.run(t, runID)
	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	weapon, err := catalog.FindByID("weapon-01")
	if err != nil {
		t.Fatal(err)
	}
	var revealed string
	for _, row := range r.Log {
		for _, n := range row.Narration {
			if n.Kind == corebattle.NarrateInspectContent {
				revealed = n.Item
			}
		}
	}
	if revealed != weapon.Name || !r.Boxes[1].IsUnopened() {
		t.Fatal("revealed", revealed, r.Boxes[1])
	}

	// A destroyed chest is empty and earns nothing; movement still waits for box-2.
	before := r.Recipients[hero]
	f.stage(t, runID, func(r *dungeon.Run) {
		c := r.Boxes[0].Combat.Clone()
		c.HP = 1
		r.Boxes[0].Combat = &c
	})
	f.send(t, runID, 0, "attack", "box-1")
	f.restart(t)
	r = f.run(t, runID)
	if b := r.Boxes[0]; !b.Defeated || b.IsUnopened() || r.Recipients[hero] != before {
		t.Fatal("destroyed chest", b, r.Recipients[hero], before)
	}
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "chest", "box-1"); !errors.Is(err, runhost.ErrNoUnopenedTreasure) || len(f.handItems(t, 0)) != 0 || len(log.ItemIDsFor(hero)) != 0 {
		t.Fatal("destroyed chest opened", err, f.handItems(t, 0))
	}
	f.rejects(t, runID, 0, "west", dungeon.ErrCombatActive)
	f.send(t, runID, 0, "chest", "box-2")
	f.send(t, runID, 0, "west", "")
}

// Map10's treasure step seals the party's attacks (_susumu → event_2), so a
// chest attack fails the 1/4 recovery roll unless it succeeds.
func TestRunMap10SealBlocksChestAttacksUntilRecovery(t *testing.T) {
	f := newRunFixture(t, 1)
	hero := f.actors[0].ID
	runID := f.enterMap(t, mapDef(t, dungeon.NativeMap10ID))
	f.stage(t, runID, func(r *dungeon.Run) { r.MapVariant, r.PosX, r.PosY = 3, 0, 1 })
	f.send(t, runID, 0, "north", "") // onto the floor-3 treasure 2
	r := f.run(t, runID)
	if len(r.Boxes) != 1 || r.Actor(hero).Status != corebattle.StatusPhysicalSeal {
		t.Fatal("sealed treasure", r.Boxes, r.Actor(hero).Status)
	}
	box := r.Boxes[0].ID
	f.stage(t, runID, func(r *dungeon.Run) { chestBreaker(r.Actor(hero), "job-06") })

	f.reseed(t, drawRNG{f: .5}) // 0.5 ≥ 1/4: the seal holds
	f.send(t, runID, 0, "attack", box)
	f.restart(t)
	r = f.run(t, runID)
	if chestHP(r.Boxes[0]) != 1000 || r.Actor(hero).Status != corebattle.StatusPhysicalSeal {
		t.Fatal("sealed chest attack", r.Boxes[0], r.Actor(hero).Status)
	}

	f.reseed(t, drawRNG{f: .2}) // 0.2 < 1/4: the seal recovers and the attack lands
	f.send(t, runID, 0, "attack", box)
	r = f.run(t, runID)
	if chestHP(r.Boxes[0]) >= 1000 || r.Actor(hero).Status != "" {
		t.Fatal("recovered chest attack", r.Boxes[0], r.Actor(hero).Status)
	}
}
