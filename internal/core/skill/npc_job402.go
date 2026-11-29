package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterNPCJob402 binds all six ordinary positions at _skill.cgi:7802–7886.
// Discovery and execution share whole-body admission. Rebuild after reload.
func (d *BattleDefinitions) RegisterNPCJob402(c *corebattle.NPCJob402Context) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	entries := corebattle.NPCJobEntries(402)
	d.Invocations.JobTables[402] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
	for _, entry := range entries {
		d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateNPCJob402, (*corebattle.LifetimeState).ApplyNPCJob402, func(f *corebattle.CallbackContext) { rollbackContext(f, c.Death) })
	}
}
