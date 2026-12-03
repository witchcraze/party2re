package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterNPCOrderedReset certifies the full job403 table at _skill.cgi:8077–8121.
// Rebuild closures with operation ports after loading the frozen lifetime facts.
func (d *BattleDefinitions) RegisterNPCOrderedReset(c *corebattle.NPCOrderedResetContext) {
	inv := d.invocations()
	entries := corebattle.NPCJobEntries(403)
	inv.JobTables[403] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
	for _, entry := range entries {
		inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateNPCOrderedReset, (*corebattle.LifetimeState).ApplyNPCOrderedReset, func(f *corebattle.CallbackContext) { rollbackContext(f, c.EquipmentReset) })
	}
}
