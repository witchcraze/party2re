package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterHighPower contributes all twenty ordered bodies without substituting
// ordinary learning metadata for explicit whole-entry certification.
func (d *BattleDefinitions) RegisterHighPower(c *corebattle.HighPowerContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for _, job := range []int{47, 48, 49, 52} {
		entries := corebattle.HighPowerEntries(job)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateHighPower, (*corebattle.LifetimeState).ApplyHighPower)
		}
	}
}
