package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterProtectiveMagic binds nineteen bodies and complete job32/33/34 tables.
// RegisterRevivals retains ownership of32.4/33.6, including either binding order.
func (d *BattleDefinitions) RegisterProtectiveMagic(c *corebattle.ProtectiveMagicContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for _, job := range []int{32, 33, 34} {
		entries := corebattle.ProtectiveMagicEntries(job)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID == "job-32-entry-4" || entry.ID == "job-33-entry-6" {
				continue
			}
			d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateProtectiveMagic, (*corebattle.LifetimeState).ApplyProtectiveMagic)
		}
	}
}
