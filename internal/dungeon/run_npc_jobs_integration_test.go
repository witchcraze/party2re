package dungeon_test

import (
	"context"
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// Catalog maps' NPC-only jobs answer a committed run-host command: every entry
// their SP and MP allow is admitted before one is drawn.
func TestRunListedMapNPCJobsRespond(t *testing.T) {
	carrying := func(job string, pool dungeon.EncounterPool) dungeon.DungeonMonster {
		t.Helper()
		i := slices.IndexFunc(pool.Monsters, func(m dungeon.DungeonMonster) bool {
			jobs := m.EnemyCombatForTest().Jobs
			return jobs.JobID == job && jobs.SP == 999
		})
		if i < 0 {
			t.Fatal("no monster carries", job)
		}
		return pool.Monsters[i]
	}
	map15 := mapDef(t, dungeon.NativeMap15ID)
	summons := map15.SummonPool
	map11 := mapDef(t, "native-map-11")
	for _, row := range []struct {
		name, job string
		at        int                     // the responder's position in the encounter
		monster   *dungeon.DungeonMonster // nil: the staged route meets it
		d         dungeon.Dungeon
		stage     func(*dungeon.Run)
		move      string
	}{
		{job: "job-100", monster: new(carrying("job-100", map11.Variants[0].Pools[0]))},
		{job: "job-501", monster: new(carrying("job-501", summons))},
		{job: "job-502", monster: new(carrying("job-502", summons))},
		{job: "job-504", monster: new(carrying("job-504", mapDef(t, dungeon.NativeMap16ID).Variants[3].SummonPool))}, // __1's summon
		{job: "job-507", d: map15, move: "north", stage: func(r *dungeon.Run) { // __1's X
			r.MapVariant, r.RoundLimit, r.PosX, r.PosY = 4, 90, 2, 3
		}},
		{name: "XS-0", job: "job-503", at: 1, d: map15, move: "north", stage: func(r *dungeon.Run) { // __1's X, between its shields
			r.MapVariant, r.RoundLimit, r.PosX, r.PosY = 4, 90, 2, 3
		}},
		{name: "EV-9", job: "job-503", at: 1, d: map15, move: "east", stage: func(r *dungeon.Run) { // _2's Y
			r.MapVariant, r.RoundLimit, r.PosX, r.PosY = 3, 50, 1, 3
		}},
		{job: "job-506", d: mapDef(t, dungeon.NativeMap17ID), move: "west", stage: func(r *dungeon.Run) { // w
			r.PosX, r.PosY = 10, 9
			r.ConsumedEvents = append(r.ConsumedEvents, "Z")
		}},
	} {
		if row.name == "" {
			row.name = row.job
		}
		t.Run(row.name, func(t *testing.T) {
			f := newRunFixture(t, 1)
			d := row.d
			if row.monster != nil {
				d = testDungeon()
				d.Variants[0].Pools[0].Monsters[0] = *row.monster
				row.move = "north"
			}
			runID := f.enterMap(t, d)
			if row.stage != nil {
				f.stage(t, runID, row.stage)
			}
			f.send(t, runID, 0, row.move, "")
			f.stage(t, runID, func(r *dungeon.Run) {
				toughen(r.Actor(f.actors[0].ID))
				// Only the responder is due.
				for i, id := range r.Enemies {
					if i != row.at {
						f.hold(r, id)
					}
				}
			})
			npc := enemyAt(t, f.run(t, runID), row.at)
			if npc.Jobs.JobID != row.job {
				t.Fatalf("met %s on %s", npc.Name, npc.Jobs.JobID)
			}
			f.reseed(t, drawRNG{f: .5})
			f.send(t, runID, 0, "defend", "")
			if at := f.run(t, runID).LastActions[npc.ID]; !at.Equal(f.clock.Now()) {
				t.Fatalf("%s did not respond (last action %v)", npc.Name, at)
			}
		})
	}
}

// Job 100's みんなのうらみ scales with the requester's kill count: 1000 kills are
// power 100, halved by the defense, rolled at 0.9 + 0.3 × 0.5.
func TestRunJob100UsesRequesterKills(t *testing.T) {
	f := newRunFixture(t, 1)
	c := f.character(t, 0)
	c.MonsterKills = 1000
	if err := f.chars.Update(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	d := testDungeon()
	d.Variants[0].Pools[0].Monsters[0] = dungeon.DungeonMonster{ID: "test-imp", Name: "Imp", HP: 500, Attack: 1}.WithCombatForTest(corebattle.LifetimeActor{
		Participant: corebattle.Participant{MP: 200},
		Jobs:        corebattle.BattleJobs{JobID: "job-100"},
	})
	runID := f.enterMap(t, d)
	f.send(t, runID, 0, "north", "")
	f.stage(t, runID, func(r *dungeon.Run) { toughen(r.Actor(c.ID)) })
	f.reseed(t, drawRNG{f: .5}) // the second of three choices
	f.send(t, runID, 0, "defend", "")
	if hp := f.run(t, runID).Actor(c.ID).HP; hp != 5000-52 {
		t.Fatalf("HP %d after 1000 kills", hp)
	}
}

func TestRunMap17SpecterRespondsAfterReload(t *testing.T) {
	f := newRunFixture(t, 2)
	hero, victim := f.actors[0].ID, f.actors[1].ID
	f.cfg.Dungeons = nil
	f.cfg.Admission = runLobby{rows: f.cfg.Builder, ids: []string{hero, victim}, stageID: dungeon.NativeMap17ID}
	f.restart(t)
	c := f.character(t, 0)
	c.JobLevel = 40
	if err := f.chars.Update(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	f.stage(t, runID, func(r *dungeon.Run) { r.PosX, r.PosY = 9, 11 })
	f.send(t, runID, 0, "north", "")
	f.stage(t, runID, func(r *dungeon.Run) {
		toughen(r.Actor(hero))
		r.Actor(victim).HP = 1
		f.hold(r, r.Enemies[0])
	})
	f.reseed(t, drawRNG{f: .9})
	f.send(t, runID, 0, "defend", "")
	r := f.run(t, runID)
	boss, spirit := enemyAt(t, r, 0), enemyAt(t, r, 2)
	if boss.Jobs.JobID != "job-505" || spirit.Name != "霊魂X" || r.Actor(victim).HP != 0 {
		t.Fatal(r.Enemies, boss.Name, spirit.Name)
	}
	f.stage(t, runID, func(r *dungeon.Run) {
		r.Actor(boss.ID).HP = 100
		for _, id := range r.Enemies {
			if id != spirit.ID {
				f.hold(r, id)
			}
		}
	})
	f.reseed(t, drawRNG{})
	f.send(t, runID, 0, "defend", "")
	r = f.run(t, runID)
	if r.Actor(spirit.ID) != nil || r.Actor(boss.ID).HP != 730 || r.Actor(boss.ID).Attack != boss.Attack+boss.BaseStats.Attack {
		t.Fatal(r.Enemies, r.Actor(boss.ID))
	}
}
