package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterHighPower contributes all twenty ordered bodies without substituting
// ordinary learning metadata for explicit whole-entry certification.
func (d *BattleDefinitions) RegisterHighPower(c *corebattle.HighPowerContext) {
	inv := d.invocations()
	for _, job := range []int{47, 48, 49, 52} {
		entries := corebattle.HighPowerEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateHighPower, (*corebattle.LifetimeState).ApplyHighPower)
		}
	}
}
