package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterMachineFamiliar contributes full job79/81/82 tables and binds eleven
// intrinsic bodies. Transformation, time, inspection, wallet and generated
// callbacks retain their existing owners, regardless of registration order.
func (d *BattleDefinitions) RegisterMachineFamiliar(c *corebattle.MachineFamiliarContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	forms := &corebattle.TransformationContext{}
	if c != nil {
		forms.RequesterGender = c.RequesterGender
	}
	tables := transformationTables(forms)
	tables[81] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{corebattle.FamiliarEntries()}}
	for _, job := range []int{79, 81, 82} {
		table := tables[job]
		d.Invocations.JobTables[job] = table
		for _, entry := range table.Variants[0] {
			switch entry.ID {
			case "job-79-entry-0", "job-79-entry-1", "job-79-entry-4",
				"job-81-entry-0", "job-81-entry-3", "job-81-entry-4",
				"job-82-entry-1", "job-82-entry-2", "job-82-entry-3", "job-82-entry-4", "job-82-entry-5":
				d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateMachineFamiliar, (*corebattle.LifetimeState).ApplyMachineFamiliar)
			}
		}
	}
}
