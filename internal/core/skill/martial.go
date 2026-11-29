package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterMartial binds complete job4/23/25 tables using supplied operation ports.
func (d *BattleDefinitions) RegisterMartial(c *corebattle.MartialContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for _, job := range []int{4, 23, 25} {
		entries := corebattle.MartialEntries(job)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateMartial, (*corebattle.LifetimeState).ApplyMartial)
		}
	}
}
