package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterAdvancedMagic binds24 bodies and ordered tables, retaining the
// inspection16.1 and revival16.6 bindings in either registration order.
func (d *BattleDefinitions) RegisterAdvancedMagic(c *corebattle.AdvancedMagicContext) {
	inv := d.invocations()
	for _, job := range []int{15, 16, 19} {
		entries := corebattle.AdvancedMagicEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID != "job-16-entry-1" && entry.ID != "job-16-entry-6" {
				inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateAdvancedMagic, (*corebattle.LifetimeState).ApplyAdvancedMagic)
			}
		}
	}
}
