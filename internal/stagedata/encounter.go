package stagedata

import (
	"math"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// MaxEncounterEnemies bounds named encounter members (A..H in legacy add_monster).
const MaxEncounterEnemies = 8

func ensureNPCDefaults(a *corebattle.LifetimeActor) {
	if a.Jobs.JobID == "" {
		a.Jobs.JobID = "starter"
	}
	if a.Jobs.OldJobID == "" {
		a.Jobs.OldJobID = "starter"
	}
	if a.Hit == 0 {
		a.Hit = 95
	}
	if a.Tension == 0 {
		a.Tension = 1
	}
	if a.Gear == nil {
		a.Gear = &corebattle.BattleGearStats{}
	}
	if a.NPCLoadout != nil {
		a.NPCLoadout.CustomCost = corebattle.CustomGemCost(a.NPCLoadout.Gems, a.NPCLoadout.GemCosts)
	}
	a.NPC = true
	a.OriginalJobs = a.Jobs
}

func clampUnit(r float64) float64 {
	if r < 0 {
		return 0
	}
	if r >= 1 {
		return math.Nextafter(1, 0)
	}
	return r
}

// ScaleEncounterActor clones template, initializes legacy NPC defaults, and
// rolls hp, mp, at, df, ag, c_mp in order by
// (0.9 + rand(0.3) + (party - 2) * 0.1) * strength, preserving nonzero maxima
// and base stats.
func ScaleEncounterActor(template corebattle.LifetimeActor, party int, strength float64, rngFloat func() float64) corebattle.LifetimeActor {
	a := template.Clone()
	ensureNPCDefaults(&a)
	partyAdjustment := float64(party-2) * 0.1
	roll := func(v int) int {
		r := clampUnit(rngFloat())
		return int(float64(v) * (0.9 + r*0.3 + partyAdjustment) * strength)
	}
	a.HP = max(1, roll(a.HP))
	a.MP = max(0, roll(a.MP))
	a.Attack = max(0, roll(a.Attack))
	a.Defense = max(0, roll(a.Defense))
	a.Agility = max(0, roll(a.Agility))
	a.CMP = max(0, roll(a.CMP))
	if a.MaxHP == 0 {
		a.MaxHP = a.HP
	}
	if a.MaxMP == 0 {
		a.MaxMP = a.MP
	}
	if a.MaxCMP == 0 {
		a.MaxCMP = a.CMP
	}
	if a.BaseStats.Attack == 0 {
		a.BaseStats.Attack = a.Attack
	}
	if a.BaseStats.Defense == 0 {
		a.BaseStats.Defense = a.Defense
	}
	if a.BaseStats.Agility == 0 {
		a.BaseStats.Agility = a.Agility
	}
	return a
}

// EncounterGroup rolls a legacy add_monster group (_npc_action.cgi:635–680):
// count = int(rand(2.5 + party * 0.6)) + 1, each member drawn via appears
// (out-of-range indices fall back to 0; empty appears draws uniformly over
// pool), and scaled with ScaleEncounterActor.
//
// pickIndex selects a table index in [0, n). Pass nil to draw via
// int(rngFloat() * float64(n)).
func EncounterGroup(pool []corebattle.LifetimeActor, appears []int, party int, strength float64, rngFloat func() float64, pickIndex func(int) int) []corebattle.LifetimeActor {
	if len(pool) == 0 || rngFloat == nil {
		return nil
	}
	if pickIndex == nil {
		pickIndex = func(n int) int {
			return int(clampUnit(rngFloat()) * float64(n))
		}
	}
	count := int(clampUnit(rngFloat())*(2.5+float64(party)*0.6)) + 1
	out := make([]corebattle.LifetimeActor, count)
	for i := range out {
		var no int
		if len(appears) > 0 {
			no = appears[pickIndex(len(appears))]
		} else {
			no = pickIndex(len(pool))
		}
		if no < 0 || no >= len(pool) {
			no = 0
		}
		out[i] = ScaleEncounterActor(pool[no], party, strength, rngFloat)
	}
	return out
}
