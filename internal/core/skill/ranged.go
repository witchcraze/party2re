package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterRanged binds complete positional tables11/42/54 and intrinsic bodies.
func (d *BattleDefinitions) RegisterRanged(c *corebattle.RangedContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for _, job := range []int{11, 42, 54} {
		entries := corebattle.RangedEntries(job)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateRanged, (*corebattle.LifetimeState).ApplyRanged)
		}
	}
}
