package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterBeastClone contributes complete ordered job10/12/26 tables and binds
// their 26 intrinsic bodies. Consumers rebuild ports from saved operation facts.
func (d *BattleDefinitions) RegisterBeastClone(c *corebattle.BeastCloneContext) {
	inv := d.invocations()
	for _, job := range []int{10, 12, 26} {
		entries := corebattle.BeastCloneEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateBeastClone, (*corebattle.LifetimeState).ApplyBeastClone)
		}
	}
}
