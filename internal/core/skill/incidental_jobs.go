package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterIncidentalJobs binds 21 bodies and contributes whole ordered tables.
// Wallet, inspection and sacrifice definitions retain their existing owners.
func (d *BattleDefinitions) RegisterIncidentalJobs(c *corebattle.IncidentalJobContext) {
	inv := d.invocations()
	for job := 7; job <= 9; job++ {
		entries := corebattle.IncidentalJobEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for pos, entry := range entries {
			if job == 7 && (pos == 0 || pos == 2 || pos == 4 || pos == 8) || job == 8 && pos == 0 || job == 9 && (pos == 4 || pos == 6) {
				continue
			}
			inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateIncidentalJob, (*corebattle.LifetimeState).ApplyIncidentalJob)
		}
	}
}
