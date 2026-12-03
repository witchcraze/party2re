package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterBaseGuard binds job0–3 in source order, preserving revival3.6's owner
// in either registration order. Ports are rebuilt from saved operation facts.
func (d *BattleDefinitions) RegisterBaseGuard(c *corebattle.BaseGuardContext) {
	inv := d.invocations()
	for job := 0; job <= 3; job++ {
		entries := corebattle.BaseGuardEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID != "job-3-entry-6" {
				inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateBaseGuard, (*corebattle.LifetimeState).ApplyBaseGuard)
			}
		}
	}
}
