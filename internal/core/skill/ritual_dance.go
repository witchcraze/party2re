package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterRitualDance contributes complete ordered tables and eleven bodies.
// partySize is a frozen construction fact, reused when rebuilding after reload.
// The revival owner retains75.5/76.3 regardless of registration order.
func (d *BattleDefinitions) RegisterRitualDance(c *corebattle.RitualDanceContext, partySize int) {
	inv := d.invocations()
	for _, job := range []int{75, 76} {
		entries := corebattle.JobEntries(job)
		for i := range entries {
			if entries[i].ID == "job-76-entry-5" {
				entries[i].MPCost *= partySize // The catalog lists the group dance's cost per member.
			}
		}
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID != "job-75-entry-5" && entry.ID != "job-76-entry-3" {
				inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateRitualDance, (*corebattle.LifetimeState).ApplyRitualDance)
			}
		}
	}
}
