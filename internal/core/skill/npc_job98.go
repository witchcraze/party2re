package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterNPCJob98 binds the complete ordinary stage20 table at
// _skill.cgi:7309–7408, independently of other modes sharing job98's identity.
// Rebuild closures against operation ports after loading frozen lifetime facts.
func (d *BattleDefinitions) RegisterNPCJob98(c *corebattle.NPCJob98Context) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	entries := corebattle.NPCJobEntries(98)
	d.Invocations.JobTables[98] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
	for _, entry := range entries {
		d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateNPCJob98, (*corebattle.LifetimeState).ApplyNPCJob98, func(f *corebattle.CallbackContext) { rollbackContext(f, c.EquipmentReset) })
	}
}
