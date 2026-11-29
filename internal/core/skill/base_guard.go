package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterBaseGuard binds job0–3 in source order, preserving revival3.6's owner
// in either registration order. Ports are rebuilt from saved operation facts.
func (d *BattleDefinitions) RegisterBaseGuard(c *corebattle.BaseGuardContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for job := 0; job <= 3; job++ {
		entries := corebattle.BaseGuardEntries(job)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID != "job-3-entry-6" {
				d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateBaseGuard, (*corebattle.LifetimeState).ApplyBaseGuard)
			}
		}
	}
}
