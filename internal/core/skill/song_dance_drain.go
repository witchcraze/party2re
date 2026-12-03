package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterSongDanceDrain contributes complete tables13/14/20 and binds this
// owner's19 intrinsic bodies, preserving the revival owner's14.4 binding.
func (d *BattleDefinitions) RegisterSongDanceDrain(c *corebattle.SongDanceDrainContext) {
	inv := d.invocations()
	for _, job := range []int{13, 14, 20} {
		entries := corebattle.SongDanceDrainEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID != "job-14-entry-4" {
				inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateSongDanceDrain, (*corebattle.LifetimeState).ApplySongDanceDrain)
			}
		}
	}
}
