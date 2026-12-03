package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterRanged binds complete positional tables11/42/54 and intrinsic bodies.
func (d *BattleDefinitions) RegisterRanged(c *corebattle.RangedContext) {
	inv := d.invocations()
	for _, job := range []int{11, 42, 54} {
		entries := corebattle.RangedEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateRanged, (*corebattle.LifetimeState).ApplyRanged)
		}
	}
}
