package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterMartial binds complete job4/23/25 tables using supplied operation ports.
func (d *BattleDefinitions) RegisterMartial(c *corebattle.MartialContext) {
	inv := d.invocations()
	for _, job := range []int{4, 23, 25} {
		entries := corebattle.MartialEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateMartial, (*corebattle.LifetimeState).ApplyMartial)
		}
	}
}
