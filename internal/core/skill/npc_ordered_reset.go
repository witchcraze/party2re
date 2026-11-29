package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterNPCOrderedReset certifies the full job403 table at _skill.cgi:8077–8121.
// Rebuild closures with operation ports after loading the frozen lifetime facts.
func (d *BattleDefinitions) RegisterNPCOrderedReset(c *corebattle.NPCOrderedResetContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	entries := corebattle.NPCJobEntries(403)
	d.Invocations.JobTables[403] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
	for _, entry := range entries {
		d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateNPCOrderedReset, (*corebattle.LifetimeState).ApplyNPCOrderedReset, func(f *corebattle.CallbackContext) { rollbackContext(f, c.EquipmentReset) })
	}
}
