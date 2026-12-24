package skill

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// RegisterCallingJobs contributes complete ordered calling tables and binds the
// 88 roster bodies; grave and revive positions belong to their own owners.
func (d *BattleDefinitions) RegisterCallingJobs(c *corebattle.RosterContext) {
	inv := d.invocations()
	for _, job := range []int{59, 60, 61, 62, 63, 64, 65, 66, 67, 68, 69, 71, 80, 87} {
		entries := corebattle.JobEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.Name == "grave" || entry.Name == "revive" {
				continue
			}
			inv.Entries[entry.ID] = rosterInvocation(c, entry.ID)
		}
	}
}
