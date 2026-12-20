package skill

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	battle "github.com/witchcraze/party2re/internal/core/battle"
)

// ff97fc5:party2/lib/_skill.cgi:8548–8658.
func TestNPC504PoolKeepsSourceOrderSPAndMP(t *testing.T) {
	for _, row := range []struct {
		sp, mp int
		costs  []int
	}{
		{0, 25, nil},
		{0, 26, []int{26}},
		{99, 100, []int{50, 26, 78, 60}},
		{100, 44, []int{26, 44}},
		{100, 79, []int{50, 26, 78, 79, 60, 44}},
	} {
		for _, jobs := range []battle.BattleJobs{
			{JobID: "job-504", SP: row.sp, OldJobID: "starter"},
			{JobID: "starter", OldJobID: "job-504", OldSP: row.sp},
		} {
			s, f, d := npc50xFixture(t)
			s.Actors[0].Jobs, s.Actors[0].MP = jobs, row.mp
			choices, err := d.NPCChoices(&s, &f, NPCDefaultSeed(), noArithmeticDraws{t})
			if err != nil {
				t.Fatal(jobs, err)
			}
			var costs []int
			for _, choice := range choices {
				if slices.ContainsFunc(battle.NPCJobEntries(504), func(e battle.CallbackEntry) bool { return e.ID == choice.ID }) {
					costs = append(costs, choice.MPCost)
				}
			}
			if !slices.Equal(costs, row.costs) {
				t.Fatalf("%+v MP %d: costs %v, want %v", jobs, row.mp, costs, row.costs)
			}
		}
	}
}

// Each pass draws its power, hits for 40–80 × 0.9 then × 0.85, may weaken an
// afflicted enemy and poisons at 25%: 36/30, then 54/45 at power 60.
func TestNPC504PoisonShower(t *testing.T) {
	s, f, d := npc50xFixture(t)
	quiet := []float64{0, 0, 0, .25, .5, .5} // power 40, hits, no weakening, no poison
	draws := npcDraws(
		[]float64{0, 0, 0, 0, .25},            // enemy poisoned; strict 25 > 25 spares second
		[]float64{.5, 0, 0, .24, .75, .5, .5}, // hit drops 95 × 0.1
		quiet, quiet, quiet,
	)
	executeNPC408(t, &s, &f, d, "npc-job-504-position-0", draws...)
	a, b := s.Actors[1], s.Actors[3]
	if a.HP != 2000-198 || b.HP != 2000-165 || a.Status != battle.StatusVirulentPoison || b.Status != "" || a.Hit != 86 || b.Hit != 95 {
		t.Fatalf("HP %d/%d status %q/%q hit %d/%d", a.HP, b.HP, a.Status, b.Status, a.Hit, b.Hit)
	}
	if f.Damage.AdditionalEffect {
		t.Fatal("additional effect outlived the body")
	}
}

// The caster cures itself, its side's counters follow HP mod 3 (fallen ones
// too), then agility drops 40% and binding lands at 20%.
func TestNPC504ScatterNet(t *testing.T) {
	s, f, d := npc50xFixture(t)
	s.Actors[0].Status, s.Actors[2].HP = battle.StatusPoison, 0
	executeNPC408(t, &s, &f, d, "npc-job-504-position-1", .19, .2)
	c, ally, a, b := s.Actors[0], s.Actors[2], s.Actors[1], s.Actors[3]
	if c.Status != "" || c.Temporary != battle.TemporaryReflectMagic || ally.Temporary != battle.TemporaryReflectAttack {
		t.Fatalf("caster %q/%q, ally %q", c.Status, c.Temporary, ally.Temporary)
	}
	if a.Agility != 24 || b.Agility != 24 || a.Status != battle.StatusDofuu || b.Status != "" {
		t.Fatalf("agility %d/%d status %q/%q", a.Agility, b.Agility, a.Status, b.Status)
	}
}

// The fog dissolves every enemy's effect, then reaches a poisoned one or every
// one below half the caster's HP: death at 25% up to 999 HP, else 30% of MaxHP
// as a direct breath hit (600 × 0.9).
func TestNPC504VirulentFog(t *testing.T) {
	for _, row := range []struct {
		name      string
		casterHP  int
		hp        [2]int
		status    string
		temporary battle.TemporaryEffect
		draws     []float64
		want      [2]int
		died      bool
	}{
		{"healthy caster spares the unpoisoned", 1000, [2]int{2000, 2000}, "", battle.TemporaryDefense, []float64{.74, .75}, [2]int{2000, 2000}, false},
		{"poisoned is hit through a guard", 1000, [2]int{2000, 2000}, battle.StatusPoison, battle.TemporaryOneHitDefense, []float64{.25, 0, .5, .5}, [2]int{1460, 2000}, false},
		{"poisoned dies through a revival", 1000, [2]int{999, 2000}, battle.StatusPoison, battle.TemporaryRevival, []float64{.24, .5}, [2]int{0, 2000}, true},
		{"above 999 HP is hit instead", 1000, [2]int{2000, 2000}, battle.StatusDeadlyPoison, "", []float64{0, 0, .5, .5}, [2]int{1460, 2000}, false},
		{"wounded caster defeats the fallen again", 500, [2]int{0, 2000}, "", "", []float64{.1, .3, 0, .5}, [2]int{0, 1460}, true},
		{"wounded caster's hit skips the fallen", 500, [2]int{0, 2000}, "", "", []float64{.3, .3, 0, .5}, [2]int{0, 1460}, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			s.Actors[0].HP = row.casterHP
			a := &s.Actors[1]
			a.HP, a.Status, a.Temporary = row.hp[0], battle.StatusEffect(row.status), row.temporary
			s.Actors[3].HP = row.hp[1]
			s.TakeNarration()
			executeNPC408(t, &s, &f, d, "npc-job-504-position-2", row.draws...)
			died := slices.ContainsFunc(s.TakeNarration(), func(n battle.Narration) bool { return n.Kind == battle.NarrateDied && n.Target == "enemy" })
			if got := [2]int{s.Actors[1].HP, s.Actors[3].HP}; got != row.want || s.Actors[1].Temporary != "" || died != row.died || s.Actors[0].HP != row.casterHP {
				t.Fatalf("HP %v temporary %q died %v caster %d", got, s.Actors[1].Temporary, died, s.Actors[0].HP)
			}
		})
	}
}

// Each player resists at 1/4, else dies at 1/8, else loses 30% HP (none above
// 999 HP) and is poisoned regardless; NPC-colored opponents are spared.
func TestNPC504DeathCurse(t *testing.T) {
	for _, row := range []struct {
		name   string
		hp     [2]int
		npc    bool
		draws  []float64
		want   [2]int
		status [2]string
	}{
		{"death and resistance", [2]int{2000, 2000}, false, []float64{.25, .124, .24}, [2]int{0, 2000}, [2]string{}},
		{"immune and lowered are both poisoned", [2]int{2000, 900}, false, []float64{.25, .125, .25, .125}, [2]int{2000, 630}, [2]string{battle.StatusVirulentPoison, battle.StatusVirulentPoison}},
		{"fallen is poisoned", [2]int{0, 2000}, true, []float64{.25, .125}, [2]int{0, 2000}, [2]string{battle.StatusVirulentPoison, ""}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			s.Actors[1].HP, s.Actors[3].HP, s.Actors[3].NPC = row.hp[0], row.hp[1], row.npc
			executeNPC408(t, &s, &f, d, "npc-job-504-position-3", row.draws...)
			a, b := s.Actors[1], s.Actors[3]
			if [2]int{a.HP, b.HP} != row.want || [2]string{string(a.Status), string(b.Status)} != row.status {
				t.Fatalf("HP %d/%d status %q/%q", a.HP, b.HP, a.Status, b.Status)
			}
		})
	}
}

// Three passes of 70–120: 63/53 at power 70, 85/72 at 95.
func TestNPC504FlameInferno(t *testing.T) {
	s, f, d := npc50xFixture(t)
	executeNPC408(t, &s, &f, d, "npc-job-504-position-4", 0, 0, 0, .5, 0, 0, 0, 0, 0)
	if a, b := s.Actors[1].HP, s.Actors[3].HP; a != 2000-211 || b != 2000-178 {
		t.Fatalf("HP %d/%d", a, b)
	}
}

// Healthy: one 1.8× lash of 64 = (180 × 0.5 − 18) × 0.9 halves the target's
// defense and raises attack by half its base. Wounded: two direct 0.8× hits,
// each followed by the same drop and a 60% raise the next hit reads.
func TestNPC504DemonWhip(t *testing.T) {
	for _, row := range []struct {
		name     string
		casterHP int
		draws    []float64
		damage   [2]int
		defense  [2]int
		attack   int
	}{
		{"healthy", 1000, npcDraws([]float64{0}, npcHit), [2]int{64, 0}, [2]int{30, 60}, 150},
		{"healthy miss", 1000, []float64{0, .99}, [2]int{}, [2]int{60, 60}, 100},
		{"wounded", 500, npcDraws([]float64{0}, npcHit, []float64{.5}, npcHit), [2]int{72, 115}, [2]int{30, 30}, 220},
		{"wounded first miss", 500, npcDraws([]float64{0, .99, .5}, npcHit), [2]int{0, 72}, [2]int{60, 30}, 160},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			s.Actors[0].HP = row.casterHP
			executeNPC408(t, &s, &f, d, "npc-job-504-position-5", row.draws...)
			a, b := s.Actors[1], s.Actors[3]
			if [2]int{2000 - a.HP, 2000 - b.HP} != row.damage || [2]int{a.Defense, b.Defense} != row.defense || s.Actors[0].Attack != row.attack {
				t.Fatalf("damage %d/%d defense %d/%d attack %d", 2000-a.HP, 2000-b.HP, a.Defense, b.Defense, s.Actors[0].Attack)
			}
		})
	}
}

// An unsupported reset that a hit or death can reach rejects the body; one
// only an unreachable branch could reach does not.
func TestNPC504UnsupportedResetRejectsWholeBody(t *testing.T) {
	for _, row := range []struct {
		name, id string
		hp       int
		status   string
		reject   bool
	}{
		{"shower", "npc-job-504-position-0", 400, "", true}, // five hits of up to 86
		{"net never hits", "npc-job-504-position-1", 1, "", false},
		{"fog death", "npc-job-504-position-2", 999, battle.StatusPoison, true},
		{"fog passes the unpoisoned", "npc-job-504-position-2", 1, "", false},
		{"curse death", "npc-job-504-position-3", 2000, "", true},
		{"inferno", "npc-job-504-position-4", 300, "", true}, // three hits of up to 129
		{"whip", "npc-job-504-position-5", 80, "", true},     // up to 86
		{"whip short of lethal", "npc-job-504-position-5", 87, "", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			a := &s.Actors[1]
			a.HP, a.Status, a.Gear.AccessoryID = row.hp, battle.StatusEffect(row.status), "item-110"
			before, _ := json.Marshal(s)
			err := d.Invocations.Entries[row.id].Validate(&s, &f)
			if row.reject != errors.Is(err, battle.ErrUnsupportedEffect) || (!row.reject && err != nil) {
				t.Fatal(err)
			}
			after, _ := json.Marshal(s)
			if string(after) != string(before) || f.Damage.DamageCalls != 0 || f.Damage.AdditionalEffect || f.Defeat.Cursor != (battle.TargetCursor{}) {
				t.Fatal("admission changed state or context")
			}
		})
	}
}
