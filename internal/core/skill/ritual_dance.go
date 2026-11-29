package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterRitualDance contributes complete ordered tables and eleven bodies.
// partySize is a frozen construction fact, reused when rebuilding after reload.
// The revival owner retains75.5/76.3 regardless of registration order.
func (d *BattleDefinitions) RegisterRitualDance(c *corebattle.RitualDanceContext, partySize int) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for _, job := range []int{75, 76} {
		entries := corebattle.RitualDanceEntries(job, partySize)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID != "job-75-entry-5" && entry.ID != "job-76-entry-3" {
				d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateRitualDance, (*corebattle.LifetimeState).ApplyRitualDance)
			}
		}
	}
}
