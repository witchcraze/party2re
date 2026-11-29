package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterDualAgility binds the complete job77/job83 tables and both captured
// variants. Consumers rebuild functions from saved facts and the frozen entry ID.
func (d *BattleDefinitions) RegisterDualAgility(c *corebattle.DualAgilityContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for _, job := range []int{77, 83} {
		table := corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{corebattle.DualAgilityEntries(job, false)}}
		if job == 77 {
			table.Variants = append(table.Variants, corebattle.DualAgilityEntries(job, true))
			table.Select = func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) int {
				for _, a := range s.Actors {
					if a.ID == frame.ActorID && a.Temporary != "" {
						return 1
					}
				}
				return 0
			}
		}
		d.Invocations.JobTables[job] = table
		for _, entries := range table.Variants {
			for _, entry := range entries {
				d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateDualAgility, (*corebattle.LifetimeState).ApplyDualAgility)
			}
		}
	}
}
