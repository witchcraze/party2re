package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterBasicMagic contributes ordered job5/6 tables and nineteen bodies.
// The revival5.7 binding retains its separate owner.
func (d *BattleDefinitions) RegisterBasicMagic(c *corebattle.BasicMagicContext) {
	inv := d.invocations()
	for _, job := range []int{5, 6} {
		entries := corebattle.JobEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID == "job-5-entry-7" {
				continue
			}
			inv.Entries[entry.ID] = frameInvocation(c, entry.ID, nil, (*corebattle.LifetimeState).ApplyBasicMagic)
		}
	}
}
