package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterNPCStatus binds the complete ordinary job88/90–94 tables. Rebuild
// closures with operation ports after loading frozen lifetime facts.
func (d *BattleDefinitions) RegisterNPCStatus(c *corebattle.NPCStatusContext) {
	inv := d.invocations()
	for _, job := range []int{88, 90, 91, 92, 93, 94} {
		entries := corebattle.NPCJobEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateNPCStatus, (*corebattle.LifetimeState).ApplyNPCStatus, func(f *corebattle.CallbackContext) { rollbackContext(f, c.Death) })
		}
	}
}
