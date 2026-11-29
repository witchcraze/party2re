package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterBasicMagic contributes ordered job5/6 tables and sixteen bodies.
// Representative5.3/6.1/6.3 and revival5.7 bindings retain their separate owners.
func (d *BattleDefinitions) RegisterBasicMagic(c *corebattle.BasicMagicContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for _, job := range []int{5, 6} {
		entries := corebattle.BasicMagicEntries(job)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			switch entry.ID {
			case "job-5-entry-3", "job-5-entry-7", "job-6-entry-1", "job-6-entry-3":
				continue
			}
			d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateBasicMagic, (*corebattle.LifetimeState).ApplyBasicMagic)
		}
	}
}
