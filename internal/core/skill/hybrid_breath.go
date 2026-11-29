package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterHybridBreath contributes ordered job39/40/41/44 tables and binds the
// 22 complete bodies. RegisterRevivals owns the remaining job39.5 position.
func (d *BattleDefinitions) RegisterHybridBreath(c *corebattle.HybridBreathContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for _, job := range []int{39, 40, 41, 44} {
		entries := corebattle.HybridBreathEntries(job)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID == "job-39-entry-5" {
				continue
			}
			d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateHybridBreath, (*corebattle.LifetimeState).ApplyHybridBreath)
		}
	}
}
