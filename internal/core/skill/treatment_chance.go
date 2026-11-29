package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterTreatmentChance contributes twenty intrinsic bodies and complete
// ordered tables. RegisterRevivals retains43.6 in either registration order.
func (d *BattleDefinitions) RegisterTreatmentChance(c *corebattle.TreatmentChanceContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for _, job := range []int{43, 45, 46} {
		entries := corebattle.TreatmentChanceEntries(job)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID != "job-43-entry-6" {
				d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateTreatmentChance, (*corebattle.LifetimeState).ApplyTreatmentChance)
			}
		}
	}
}
