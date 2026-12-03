package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterNPCJob98 binds the complete ordinary stage20 table at
// _skill.cgi:7309–7408, independently of other modes sharing job98's identity.
// Rebuild closures against operation ports after loading frozen lifetime facts.
func (d *BattleDefinitions) RegisterNPCJob98(c *corebattle.NPCJob98Context) {
	inv := d.invocations()
	entries := corebattle.NPCJobEntries(98)
	inv.JobTables[98] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
	for _, entry := range entries {
		inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateNPCJob98, (*corebattle.LifetimeState).ApplyNPCJob98, func(f *corebattle.CallbackContext) { rollbackContext(f, c.EquipmentReset) })
	}
}
