package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterNPCJob402 binds all six ordinary positions at _skill.cgi:7802–7886.
// Discovery and execution share whole-body admission. Rebuild after reload.
func (d *BattleDefinitions) RegisterNPCJob402(c *corebattle.NPCJob402Context) {
	inv := d.invocations()
	entries := corebattle.NPCJobEntries(402)
	inv.JobTables[402] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
	for _, entry := range entries {
		inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateNPCJob402, (*corebattle.LifetimeState).ApplyNPCJob402, func(f *corebattle.CallbackContext) { rollbackContext(f, c.Death) })
	}
}
