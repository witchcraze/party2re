package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterCounterReset binds eighteen intrinsic bodies. Status/reset and
// transformation registration retain35.1/36.4; their positions stay in the pool.
func (d *BattleDefinitions) RegisterCounterReset(c *corebattle.CounterResetContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for _, job := range []int{35, 36, 37} {
		entries := corebattle.CounterResetEntries(job)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID == "job-35-entry-1" || entry.ID == "job-36-copy" {
				continue
			}
			d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateCounterReset, (*corebattle.LifetimeState).ApplyCounterReset)
		}
	}
}
