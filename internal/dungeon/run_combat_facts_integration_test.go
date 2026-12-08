package dungeon_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
)

// drawRNG draws f for every float and index 0; NPC actions are drawn by
// float over their choices.
type drawRNG struct{ f float64 }

func (drawRNG) Intn(int) int       { return 0 }
func (drawRNG) IntN(int) int       { return 0 }
func (r drawRNG) Float64() float64 { return r.f }

// reseed restarts the service with rng; the run continues from saved state.
func (f *runFixture) reseed(t *testing.T, rng random.Generator) {
	t.Helper()
	f.cfg.RNG = rng
	f.restart(t)
}

// enterMap starts a solo run on a catalog map with a leader who meets its gate.
func (f *runFixture) enterMap(t *testing.T, d dungeon.Dungeon) string {
	t.Helper()
	ctx := context.Background()
	f.cfg.Dungeons = []dungeon.Dungeon{d}
	f.restart(t)
	c := f.character(t, 0)
	c.JobLevel = 99
	if err := f.chars.Update(ctx, c); err != nil {
		t.Fatal(err)
	}
	entry, err := f.svc.Enroll(ctx, c.PlayerID, "start-"+c.ID, runhost.Admission{ActorID: c.ID, Name: "delve", StageID: d.ID, Speed: 3})
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	f.send(t, runID, 0, "advance", "")
	return runID
}

// toughen gives the hero room to survive responses and cast job 6's メラ.
func toughen(a *corebattle.LifetimeActor) {
	a.HP, a.MaxHP, a.MP, a.MaxMP = 5000, 5000, 100, 100
	a.Agility, a.BaseStats.Agility = 1000, 1000
	a.Jobs.JobID, a.Jobs.SP = "job-06", 99
}

// onlyAttack leaves an NPC こうげき alone: job 0 at SP 0 adds no entry
// (_skill.cgi skill_0), so the response always attacks.
func onlyAttack(a *corebattle.LifetimeActor) {
	a.Jobs = corebattle.BattleJobs{JobID: "starter", OldJobID: "starter"}
}

// hold keeps an NPC from responding to the next command (send's 3 s step).
func (f *runFixture) hold(r *dungeon.Run, id string) {
	if r.LastActions == nil {
		r.LastActions = map[string]time.Time{}
	}
	r.LastActions[id] = f.clock.Now().Add(3 * time.Second)
}

// enemyAt returns the run's i-th enemy.
func enemyAt(t *testing.T, r *dungeon.Run, i int) *corebattle.LifetimeActor {
	t.Helper()
	if len(r.Enemies) <= i {
		t.Fatal("enemies", r.Enemies)
	}
	return r.Actor(r.Enemies[i])
}

// Map10 seals the party's attacks on every event and its regular enemies carry
// the seal from _data.cgi. A failed 1/4 recovery roll blocks a physical attack
// on both sides; a magic action stays usable; a successful roll clears the seal
// and lets the attack through (_skill.cgi kougeki → _damage → _check_enemy).
func TestRunMap10SealBlocksPhysicalAttacksUntilRecovery(t *testing.T) {
	f := newRunFixture(t, 1)
	hero := f.actors[0].ID
	runID := f.enterMap(t, mapDef(t, dungeon.NativeMap10ID))
	f.send(t, runID, 0, "north", "") // (1,5): the zero draw spawns 業火の怪鳥
	r := f.run(t, runID)
	bird := enemyAt(t, r, 0)
	if r.Actor(hero).Status != corebattle.StatusPhysicalSeal || bird.Status != corebattle.StatusPhysicalSeal || bird.Name != "業火の怪鳥A" {
		t.Fatal("seals", r.Actor(hero).Status, bird.Name, bird.Status)
	}
	f.stage(t, runID, func(r *dungeon.Run) {
		toughen(r.Actor(hero))
		onlyAttack(r.Actor(bird.ID))
	})

	f.reseed(t, drawRNG{f: .5}) // 0.5 ≥ 1/4: neither seal recovers
	f.send(t, runID, 0, "attack", bird.ID)
	f.restart(t)
	r = f.run(t, runID)
	if a, e := r.Actor(hero), r.Actor(bird.ID); e.HP != bird.HP || a.HP != 5000 || a.Status != corebattle.StatusPhysicalSeal || e.Status != corebattle.StatusPhysicalSeal {
		t.Fatal("sealed attacks went through", e.HP, bird.HP, a.HP, a.Status, e.Status)
	}
	f.send(t, runID, 0, "job-6-entry-1", bird.ID)
	r = f.run(t, runID)
	if a, e := r.Actor(hero), r.Actor(bird.ID); e.HP >= bird.HP || a.HP != 5000 || a.MP != 98 || a.Status != corebattle.StatusPhysicalSeal || e.Status != corebattle.StatusPhysicalSeal {
		t.Fatal("メラ under the physical seal", e.HP, a.HP, a.MP, a.Status, e.Status)
	}
	hp := r.Actor(bird.ID).HP

	f.reseed(t, drawRNG{f: .2}) // 0.2 < 1/4: both seals recover and the attacks land
	f.send(t, runID, 0, "attack", bird.ID)
	f.restart(t)
	r = f.run(t, runID)
	if a, e := r.Actor(hero), r.Actor(bird.ID); e.HP >= hp || a.HP >= 5000 || a.Status != "" || e.Status != "" {
		t.Fatal("recovered attacks", e.HP, hp, a.HP, a.Status, e.Status)
	}
}

// A resumed map10 boss keeps its source temporary effect: 闇の魔術士 absorbs
// int(rand(20) + 30) MP from メラ, whose damage still lands (_skill.cgi 魔吸収).
func TestRunMap10BossKeepsAbsorbMagicAfterReload(t *testing.T) {
	f := newRunFixture(t, 1)
	hero := f.actors[0].ID
	runID := f.enterMap(t, mapDef(t, dungeon.NativeMap10ID))
	f.stage(t, runID, func(r *dungeon.Run) { r.PosY = 3 })
	f.send(t, runID, 0, "north", "") // A at (1,2)
	f.stage(t, runID, func(r *dungeon.Run) {
		toughen(r.Actor(hero))
		enemyAt(t, r, 0).MP = 0
		f.hold(r, r.Enemies[0])
	})
	f.reseed(t, drawRNG{f: .5})
	r := f.run(t, runID)
	boss := enemyAt(t, r, 0)
	if boss.Name != "闇の魔術士" || boss.Temporary != corebattle.TemporaryAbsorbMagic {
		t.Fatal("boss", boss.Name, boss.Temporary)
	}
	f.send(t, runID, 0, "job-6-entry-1", boss.ID)
	if e := f.run(t, runID).Actor(boss.ID); e.HP >= boss.HP || e.MP != 30+10 {
		t.Fatal("absorb magic", e.HP, boss.HP, e.MP)
	}
}

// Map17's b installs den as the run's default field. A later battle after a
// reload uses it without a temporary field: absorbed magic restores only
// int(value × 0.025) + 1 MP (_skill.cgi 魔吸収). The inner pool's
// スフィンクス keeps its source hit rate 150 when it responds after the reload.
func TestRunMap17DenAppliesToLaterBattles(t *testing.T) {
	f := newRunFixture(t, 1)
	hero := f.actors[0].ID
	runID := f.enterMap(t, mapDef(t, dungeon.NativeMap17ID))
	f.stage(t, runID, func(r *dungeon.Run) {
		r.PosX, r.PosY = 7, 14
		r.ConsumedEvents = append(r.ConsumedEvents, "B")
	})
	f.send(t, runID, 0, "north", "") // b
	f.restart(t)
	if r := f.run(t, runID); r.Battle.Fields.Default != "den" || r.Battle.Fields.Temporary != "" {
		t.Fatal("den", r.Battle.Fields)
	}
	f.send(t, runID, 0, "north", "") // (7,12): the zero draw spawns from ___data.cgi
	f.restart(t)
	r := f.run(t, runID)
	sphinx := enemyAt(t, r, 0)
	if sphinx.Name != "スフィンクスA" || sphinx.Hit != 150 || r.Battle.Fields.Current() != "den" {
		t.Fatal("inner encounter", sphinx.Name, sphinx.Hit, r.Battle.Fields)
	}
	f.stage(t, runID, func(r *dungeon.Run) {
		toughen(r.Actor(hero))
		onlyAttack(r.Actor(sphinx.ID))
	})

	// At 0.99 a hit rate of 95 misses (_damage); 150 still hits.
	f.reseed(t, drawRNG{f: .99})
	f.send(t, runID, 0, "defend", "")
	if a := f.run(t, runID).Actor(hero); a.HP >= 5000 {
		t.Fatal("hit rate 150 missed", a.HP)
	}

	f.stage(t, runID, func(r *dungeon.Run) {
		e := enemyAt(t, r, 0)
		e.Temporary, e.MP = corebattle.TemporaryAbsorbMagic, 0
		f.hold(r, e.ID)
	})
	f.restart(t)
	f.send(t, runID, 0, "job-6-entry-1", sphinx.ID)
	// int((30 + int(0.99 × 20)) × 0.025) + 1 = 2 instead of 49.
	if e := f.run(t, runID).Actor(sphinx.ID); e.MP != 2 {
		t.Fatal("den absorb", e.MP)
	}
}

// Map15's Y installs fortress before its group (_2.cgi:30). In a later battle
// after a reload, a player's kill heals the defeated member's side by
// int(MaxHP × 0.2 × (0.9 + rand(0.3))) (_battle.cgi fortress defeat).
func TestRunMap15FortressAppliesToLaterBattles(t *testing.T) {
	f := newRunFixture(t, 1)
	runID := f.enterMap(t, mapDef(t, dungeon.NativeMap15ID))
	f.stage(t, runID, func(r *dungeon.Run) {
		r.MapVariant, r.RoundLimit, r.PosX, r.PosY = 3, 50, 1, 3
	})
	f.send(t, runID, 0, "east", "") // Y at (2,3)
	if r := f.run(t, runID); r.Battle.Fields.Default != "fortress" || len(r.Enemies) != 3 {
		t.Fatal("fortress", r.Battle.Fields, r.Enemies)
	}
	f.restart(t)
	f.stage(t, runID, func(r *dungeon.Run) { r.DiscardEncounter() })
	f.reseed(t, drawRNG{f: .5}) // a solo group of int(0.5 × 3.1) + 1 = 2
	f.send(t, runID, 0, "west", "")
	f.stage(t, runID, func(r *dungeon.Run) {
		victim, other := enemyAt(t, r, 0), enemyAt(t, r, 1)
		// An uploaded icon cannot be recruited (_battle.cgi:232–241).
		victim.HP, victim.MaxHP, victim.Status, victim.Icon = 1, 1000, corebattle.StatusKinju, "upload/test"
		other.HP, other.MaxHP = 1, 1000
	})
	f.reseed(t, zeroRNG{})
	r := f.run(t, runID)
	victim, other := enemyAt(t, r, 0), enemyAt(t, r, 1)
	f.send(t, runID, 0, "attack", victim.ID)
	r = f.run(t, runID)
	// int(1000 × 0.2 × 0.9) under the zero draw.
	if v := r.Actor(victim.ID); (v != nil && v.HP > 0) || r.Actor(other.ID).HP != 1+180 {
		t.Fatal("fortress heal", v, r.Actor(other.ID).HP)
	}
}

// A resumed NPC draws its response from its saved Job/SP: job 1 with SP 25
// offers こうげき, かぶとわり, かばう and ちからをためる (_skill.cgi skill_1),
// and a 0.99 draw picks the last, ちからをためる, raising its own attack.
func TestRunNPCRespondsFromSavedJobSkills(t *testing.T) {
	f := newRunFixture(t, 1)
	hero := f.actors[0].ID
	d := testDungeon()
	d.Variants[0].Pools[0].Monsters[0] = dungeon.DungeonMonster{ID: "test-warrior", Name: "Warrior", HP: 500, Attack: 100}.WithCombatForTest(corebattle.LifetimeActor{
		Participant: corebattle.Participant{MP: 50},
		Jobs:        corebattle.BattleJobs{JobID: "job-01", SP: 25},
	})
	runID := f.enterMap(t, d)
	f.send(t, runID, 0, "north", "")
	f.stage(t, runID, func(r *dungeon.Run) { toughen(r.Actor(hero)) })
	f.reseed(t, drawRNG{f: .99})
	before := enemyAt(t, f.run(t, runID), 0)
	f.send(t, runID, 0, "defend", "")
	after := f.run(t, runID)
	if e := after.Actor(before.ID); e.Attack <= before.Attack || after.Actor(hero).HP != 5000 {
		t.Fatal("job response", before.Attack, e.Attack, after.Actor(hero).HP)
	}
}

// Every eligible entry of a responding NPC must be supported, so each job-400
// boss answering a command admits its whole table. A .99 draw picks the lord's
// last entry, ゼロフェイク, whose anti field outlives the command.
func TestRunMap13MainBossesRespond(t *testing.T) {
	f := newRunFixture(t, 1)
	hero := f.actors[0].ID
	runID := f.enterMap(t, dungeon.NativeMap13())
	f.stage(t, runID, func(r *dungeon.Run) {
		r.MapVariant, r.RoundLimit, r.PosX, r.PosY = 2, 80, 4, 4
		r.ConsumedEvents = []string{"Z", "Q"}
	})
	f.send(t, runID, 0, "north", "")
	f.reseed(t, drawRNG{f: .99})
	bosses := slices.Clone(f.run(t, runID).Enemies)
	if len(bosses) != 3 {
		t.Fatal("main bosses", bosses)
	}
	for _, boss := range bosses {
		f.stage(t, runID, func(r *dungeon.Run) {
			toughen(r.Actor(hero))
			for _, id := range bosses {
				if id != boss {
					f.hold(r, id)
				}
			}
			delete(r.LastActions, boss)
		})
		f.send(t, runID, 0, "defend", "")
		r := f.run(t, runID)
		a := r.Actor(boss)
		if !r.LastActions[boss].Equal(f.clock.Now()) || (a.Name == "エクキュイス") != (r.Battle.Fields.AntiTurns == 11) {
			t.Fatal(a.Name, r.LastActions[boss], f.clock.Now(), r.Battle.Fields)
		}
		f.stage(t, runID, func(r *dungeon.Run) { r.Battle.Fields.AntiTurns = 0 })
	}
}

// The EX group keeps job 444, its phantoms job 400 as old job at SP 0
// (_data_EX.cgi:10–75). A .99 draw picks the lord's エクスティンクション and each
// phantom's old-job dance.
func TestRunMap13EXJobBossesRespond(t *testing.T) {
	f := newRunFixture(t, 1)
	hero := f.actors[0].ID
	runID := f.enterMap(t, dungeon.NativeMap13())
	f.stage(t, runID, func(r *dungeon.Run) {
		r.MapVariant, r.RoundLimit, r.PosX, r.PosY = 2, 80, 4, 4
		r.ConsumedEvents = []string{"Z", "Q"}
	})
	f.send(t, runID, 0, "north", "")
	f.reseed(t, drawRNG{f: .99})
	bosses := slices.Clone(f.run(t, runID).Enemies)
	for _, boss := range bosses {
		lord := false
		f.stage(t, runID, func(r *dungeon.Run) {
			toughen(r.Actor(hero))
			for _, id := range bosses {
				f.hold(r, id)
			}
			delete(r.LastActions, boss)
			a := r.Actor(boss)
			if lord = !strings.Contains(a.Name, "@"); lord {
				a.Jobs = corebattle.BattleJobs{JobID: "job-444", SP: 999}
			} else {
				a.Jobs = corebattle.BattleJobs{JobID: "job-444", OldJobID: "job-400"}
			}
		})
		mp := f.run(t, runID).Actor(boss).MP
		f.send(t, runID, 0, "defend", "")
		r := f.run(t, runID)
		spent, anti := 48, 0 // ファントムダンス
		if lord {
			spent, anti = 99, 20
		}
		if a := r.Actor(boss); !r.LastActions[boss].Equal(f.clock.Now()) || mp-a.MP != spent || r.Battle.Fields.AntiTurns != anti {
			t.Fatal(a.Name, r.LastActions[boss], f.clock.Now(), mp-a.MP, r.Battle.Fields)
		}
		f.stage(t, runID, func(r *dungeon.Run) { r.Battle.Fields.AntiTurns = 0 })
	}
}

// A saved death mark defeats its fallen holder again after another member's
// revival (_battle.cgi:600–604,1155–1161).
func TestRunDeathMarkDefeatsRevivedMember(t *testing.T) {
	for _, mark := range []corebattle.TemporaryEffect{"", corebattle.TemporaryDeathMark} {
		f := newRunFixture(t, 2)
		hero, ally := f.actors[0].ID, f.actors[1].ID
		runID := f.enterParty(t)
		f.send(t, runID, 0, "advance", "")
		f.send(t, runID, 0, "north", "")
		f.stage(t, runID, func(r *dungeon.Run) {
			a := r.Actor(hero)
			toughen(a)
			a.Jobs.JobID, a.Jobs.SP = "job-17", 999
			r.Actor(ally).HP, r.Actor(ally).Temporary = 0, mark
			f.hold(r, r.Enemies[0])
		})
		f.restart(t)
		f.send(t, runID, 0, "job-17-entry-6", ally)
		if a := f.run(t, runID).Actor(ally); (a.HP > 0) != (mark == "") || a.Temporary != "" {
			t.Fatal(mark, a.HP, a.Temporary)
		}
	}
}

type intnRNG struct {
	drawRNG
	n int
}

func (r intnRNG) Intn(n int) int { return min(r.n, n-1) }

// The envoy's シャドウコール adds a phantom of the hero, who has no old job. The
// phantom answers the next command, and シャドウアウト later removes it, which
// reopens the call.
func TestRunMap13EnvoyCallsPhantomThatResponds(t *testing.T) {
	f := newRunFixture(t, 1)
	hero := f.actors[0].ID
	runID := f.enterMap(t, dungeon.NativeMap13())
	f.stage(t, runID, func(r *dungeon.Run) {
		r.MapVariant, r.RoundLimit, r.PosX, r.PosY = 2, 80, 4, 5
		r.ConsumedEvents = []string{"Z"}
	})
	f.reseed(t, intnRNG{n: 14}) // the envoy's appearance position
	f.send(t, runID, 0, "south", "")
	envoy := enemyAt(t, f.run(t, runID), 0)
	if !strings.HasPrefix(envoy.Name, "幻魔のつかい") {
		t.Fatal("encounter", envoy.Name)
	}
	answer := func(responder string, draw float64) *dungeon.Run {
		t.Helper()
		f.stage(t, runID, func(r *dungeon.Run) {
			toughen(r.Actor(hero))
			for _, id := range r.Enemies {
				f.hold(r, id)
			}
			delete(r.LastActions, responder)
		})
		f.reseed(t, drawRNG{f: draw})
		f.send(t, runID, 0, "defend", "")
		r := f.run(t, runID)
		if !r.LastActions[responder].Equal(f.clock.Now()) {
			t.Fatal(responder, "did not respond", r.LastActions)
		}
		return r
	}
	phantoms := func(r *dungeon.Run) (ids []string) {
		for _, id := range r.Enemies {
			if a := r.Actor(id); a.RosterIdentity == "phantom" {
				ids = append(ids, id)
			}
		}
		return ids
	}
	// Job 404's entries follow the normal attack, so a low draw picks the first.
	const first = .15
	r := answer(envoy.ID, first)
	called := phantoms(r)
	if len(called) != 1 || r.Actor(called[0]).Jobs.JobID != "job-06" || r.Actor(envoy.ID).MP != envoy.MP-10 {
		t.Fatal("shadow call", called, r.Enemies, r.Actor(envoy.ID).MP)
	}
	answer(called[0], 0)
	if r = answer(envoy.ID, first); len(phantoms(r)) != 0 || r.Actor(envoy.ID).Temporary != corebattle.TemporaryStrongDefense {
		t.Fatal("shadow out", r.Enemies, r.Actor(envoy.ID))
	}
	if r = answer(envoy.ID, first); len(phantoms(r)) != 1 {
		t.Fatal("second call", r.Enemies)
	}
}

// Map13's V spawns its three bosses, then the special boss field caps the
// party's maxima and baselines and resets their statuses (_1.cgi:39–45,
// createExBossField, _battle.cgi:1476–1532). The marker and caps survive a
// reload and a later encounter's reset.
func TestRunMap13MainBossAppliesSpecialBossField(t *testing.T) {
	f := newRunFixture(t, 1)
	hero := f.actors[0].ID
	runID := f.enterMap(t, dungeon.NativeMap13())
	f.stage(t, runID, func(r *dungeon.Run) {
		r.MapVariant, r.RoundLimit, r.PosX, r.PosY = 2, 80, 4, 4
		r.ConsumedEvents = []string{"Z", "Q"}
		a := r.Actor(hero)
		a.HP, a.MaxHP, a.MP, a.MaxMP = 3000, 3000, 2000, 2000
		a.BaseStats = corebattle.BattleBaseStats{Attack: 400, Defense: 400, Agility: 400}
		a.Attack, a.Defense, a.Agility = 400, 400, 400
		a.Status = corebattle.StatusPoison
	})
	f.send(t, runID, 0, "north", "")
	capped := func(when string) {
		t.Helper()
		r := f.run(t, runID)
		a := r.Actor(hero)
		base := corebattle.BattleBaseStats{Attack: 255, Defense: 255, Agility: 255}
		if !r.Battle.SpecialBossField || a.MaxHP != 999 || a.MaxMP != 999 || a.BaseStats != base || a.Attack > 255 || a.Defense > 255 || a.Agility > 255 || a.Status != "" {
			t.Fatalf("%s: marker %v max %d/%d base %+v stats %d/%d/%d status %q", when, r.Battle.SpecialBossField, a.MaxHP, a.MaxMP, a.BaseStats, a.Attack, a.Defense, a.Agility, a.Status)
		}
	}
	r := f.run(t, runID)
	var names []string
	for i := range r.Enemies {
		names = append(names, enemyAt(t, r, i).Name)
	}
	if !slices.Equal(names, []string{"エクキュイス@ファントムA", "エクキュイス", "エクキュイス@ファントムB"}) || !slices.Contains(r.ConsumedEvents, "V") {
		t.Fatal("main boss", names, r.ConsumedEvents)
	}
	capped("activation")
	f.restart(t)
	capped("reload")
	f.stage(t, runID, func(r *dungeon.Run) {
		r.DiscardEncounter()
		r.PosX, r.PosY = 4, 5 // the spent Z
	})
	f.reseed(t, zeroRNG{})
	f.send(t, runID, 0, "south", "") // a passage group after the move's reset
	if r := f.run(t, runID); len(r.Enemies) != 1 {
		t.Fatal("later encounter", r.Enemies)
	}
	capped("later encounter")
}
