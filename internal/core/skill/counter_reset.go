package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterCounterReset binds eighteen intrinsic bodies. Status/reset and
// transformation registration retain35.1/36.4; their positions stay in the pool.
func (d *BattleDefinitions) RegisterCounterReset(c *corebattle.CounterResetContext) {
	inv := d.invocations()
	for _, job := range []int{35, 36, 37} {
		entries := corebattle.CounterResetEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID == "job-35-entry-1" || entry.ID == "job-36-copy" {
				continue
			}
			inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateCounterReset, (*corebattle.LifetimeState).ApplyCounterReset)
		}
	}
}
