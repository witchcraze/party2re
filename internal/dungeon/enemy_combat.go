package dungeon

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// enemyCombat applies legacy defaults before a source template is used.
// Maxima stay unset unless the source gives them; spawn fills the rest.
func enemyCombat(a corebattle.LifetimeActor) *corebattle.LifetimeActor {
	if !a.Status.Valid() || !a.Temporary.Valid() {
		panic("dungeon: invalid enemy effects " + string(a.Status) + "/" + string(a.Temporary))
	}
	p := stagedata.Monster{
		ID: a.ID, Name: a.Name, SpeciesID: a.SpeciesID, EncounterIdentity: a.EncounterIdentity,
		HP: a.HP, MP: a.MP, Attack: a.Attack, Defense: a.Defense, Agility: a.Agility, CMP: a.CMP,
		ExperienceReward: a.ExperienceReward, GoldReward: a.GoldReward, Combat: &a,
	}.NPCPayload()
	return &p
}

// payload is m's combat actor: the source or rolled stats with legacy
// defaults, unscaled.
func (m DungeonMonster) payload() corebattle.LifetimeActor {
	var a corebattle.LifetimeActor
	if m.combat != nil {
		a = *m.combat
	}
	return stagedata.Monster{
		ID: m.ID, Name: m.Name, SpeciesID: m.SpeciesID, EncounterIdentity: m.ID,
		HP: m.HP, MP: a.MP, Attack: m.Attack, Defense: m.Defense, Agility: m.Agility, CMP: a.CMP,
		ExperienceReward: m.ExpReward, GoldReward: m.GoldReward, Combat: m.combat,
	}.NPCPayload()
}

// spawn applies the party-size roll shared by add_monster and add_boss.
// A source maximum survives (map17 w boss); otherwise the roll sets it.
func (m DungeonMonster) spawn(party int, rng RandomSource) corebattle.LifetimeActor {
	return stagedata.ScaleEncounterActor(m.payload(), party, 1, rng.Float64)
}

// spawnRoster is add_boss: every roster member with the party-size roll.
func spawnRoster(roster []DungeonMonster, party int, rng RandomSource) []corebattle.LifetimeActor {
	out := make([]corebattle.LifetimeActor, len(roster))
	for i, m := range roster {
		out[i] = m.spawn(party, rng)
		out[i].Boss = true
	}
	return out
}
