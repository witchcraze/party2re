package dungeon

import (
	"fmt"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// enemyCombat applies legacy defaults before a source template is used.
// Maxima stay unset unless the source gives them; spawn fills the rest.
func enemyCombat(a corebattle.LifetimeActor) *corebattle.LifetimeActor {
	if a.Jobs.JobID == "" {
		a.Jobs.JobID = "starter"
	}
	if a.Jobs.OldJobID == "" {
		a.Jobs.OldJobID = "starter"
	}
	if a.OriginalJobs == (corebattle.BattleJobs{}) {
		a.OriginalJobs = a.Jobs
	}
	if a.Hit == 0 {
		a.Hit = 95
	}
	if a.Tension == 0 {
		a.Tension = 1
	}
	if load := a.NPCLoadout; load != nil {
		load.CustomCost = corebattle.CustomGemCost(load.Gems, load.GemCosts)
	}
	a.NPC = true
	return &a
}

// spawn applies the party-size roll shared by add_monster and add_boss.
// A source maximum survives (map17 w boss); otherwise the roll sets it.
func (m DungeonMonster) spawn(party int, rng RandomSource) DungeonMonster {
	return dungeonMonsterFromActor(stagedata.ScaleEncounterActor(m.payload(), party, 1, rng.Float64))
}

func dungeonMonsterFromActor(a corebattle.LifetimeActor) DungeonMonster {
	return DungeonMonster{
		ID:         a.ID,
		Name:       a.Name,
		HP:         a.HP,
		Attack:     a.Attack,
		Defense:    a.Defense,
		Agility:    a.Agility,
		ExpReward:  a.ExperienceReward,
		GoldReward: a.GoldReward,
		combat:     &a,
	}
}

// spawnRoster is add_boss: every roster member with the party-size roll.
func spawnRoster(roster []DungeonMonster, party int, rng RandomSource) []DungeonMonster {
	out := make([]DungeonMonster, len(roster))
	for i, m := range roster {
		out[i] = m.spawn(party, rng)
	}
	return out
}

// participants builds the battle side of a spawned group. An ordinary group
// repeats monsters, so a repeated source ID gets #n for a unique participant.
func participants(group []DungeonMonster) []corebattle.Participant {
	out := make([]corebattle.Participant, len(group))
	seen := make(map[string]int, len(group))
	for i, m := range group {
		id := m.ID
		if seen[m.ID]++; seen[m.ID] > 1 {
			id = fmt.Sprintf("%s#%d", m.ID, seen[m.ID])
		}
		p := corebattle.MustNewParticipant(id, m.HP, m.Attack, m.Defense)
		p.Name, p.Agility, p.TeamID = m.Name, m.Agility, "enemies"
		if a := m.combat; a != nil {
			p.MaxHP = a.MaxHP
			p.MP, p.MaxMP = a.MP, a.MaxMP
			p.CMP, p.MaxCMP = a.CMP, a.MaxCMP
			p.Status = a.Status
		}
		out[i] = p
	}
	return out
}

// nativeEnemy is a map-owned monster block: its stats and source combat payload.
func nativeEnemy(id, name string, hp, at, df, ag, exp, gold int, a corebattle.LifetimeActor) DungeonMonster {
	return DungeonMonster{ID: id, Name: name, HP: hp, Attack: at, Defense: df, Agility: ag, ExpReward: exp, GoldReward: gold, combat: enemyCombat(a)}
}

// npcJobs is a monster block's job, sp, old_job and old_sp.
func npcJobs(job string, sp int, old string, oldSP int) corebattle.BattleJobs {
	return corebattle.BattleJobs{JobID: job, SP: sp, OldJobID: old, OldSP: oldSP}
}
