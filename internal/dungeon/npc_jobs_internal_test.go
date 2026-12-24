package dungeon

import (
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/skill"
)

// An NPC whose job or old job has no callback table rejects the player's whole
// command. Events own some rosters, so every map-owned row counts; shared stage
// pools are walked from the catalog.
func TestListedMapsCarryOnlyBoundNPCJobs(t *testing.T) {
	var d skill.BattleDefinitions
	d.RegisterNPCCallbacks(skill.PlayerCallbackContexts{}, &corebattle.CallbackContext{Damage: &corebattle.DamageContext{}})
	check := func(where string, monsters []DungeonMonster) {
		t.Helper()
		for _, m := range monsters {
			for _, job := range []string{m.combat.Jobs.JobID, m.combat.Jobs.OldJobID} {
				if job == "starter" {
					continue
				}
				n, ok := corecharacter.ParseJobNumber(job)
				if _, bound := d.Invocations.JobTables[n]; !ok || !bound {
					t.Errorf("%s %s: %s has no NPC callback table", where, m.ID, job)
				}
			}
		}
	}

	check("map-owned", nativeMonsters.list)
	for _, m := range DefaultDungeonCatalog() {
		pools := []EncounterPool{m.SummonPool}
		for _, f := range m.Variants {
			pools = append(pools, f.SummonPool)
			pools = append(pools, f.Pools...)
			for _, roster := range f.Bosses {
				pools = append(pools, EncounterPool{Bosses: roster})
			}
		}
		for _, pool := range pools {
			check(m.ID, pool.Monsters)
			check(m.ID, pool.Bosses)
		}
	}
}
