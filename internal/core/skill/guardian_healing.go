package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterGuardianHealing binds eleven bodies and full ordered job17/18 tables.
// RegisterRevivals owns17.4/17.6/18.4/18.6, regardless of binding order.
func (d *BattleDefinitions) RegisterGuardianHealing(c *corebattle.GuardianHealingContext) {
	inv := d.invocations()
	for _, job := range []int{17, 18} {
		entries := corebattle.GuardianHealingEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID == "job-17-entry-4" || entry.ID == "job-17-entry-6" || entry.ID == "job-18-entry-4" || entry.ID == "job-18-entry-6" {
				continue
			}
			inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateGuardianHealing, (*corebattle.LifetimeState).ApplyGuardianHealing)
		}
	}
}
