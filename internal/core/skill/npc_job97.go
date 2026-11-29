package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterNPCJob97 binds all eleven ordinary positions at _skill.cgi:7215–7307.
// Rebuild closures against operation ports after loading frozen lifetime facts.
func (d *BattleDefinitions) RegisterNPCJob97(c *corebattle.NPCJob97Context) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	entries := corebattle.NPCJobEntries(97)
	d.Invocations.JobTables[97] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
	for _, entry := range entries {
		d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateNPCJob97, (*corebattle.LifetimeState).ApplyNPCJob97, func(f *corebattle.CallbackContext) { rollbackContext(f, c.EquipmentReset) })
	}
}
