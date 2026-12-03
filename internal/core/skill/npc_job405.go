package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterNPCJob405 binds both HP variants of the EX table. The variant is
// selected when the table is built. Rebuild after reload.
func (d *BattleDefinitions) RegisterNPCJob405(c *corebattle.NPCJob405Context) {
	inv := d.invocations()
	variants := corebattle.NPCJob405Variants()
	inv.JobTables[405] = corebattle.CallbackTable{
		Variants: [][]corebattle.CallbackEntry{variants[0], variants[1]},
		Select: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) int {
			for i := range s.Actors {
				if s.Actors[i].ID == f.ActorID && corebattle.NPCJob405Wounded(&s.Actors[i]) {
					return 1
				}
			}
			return 0
		},
	}
	for _, entries := range variants {
		for _, entry := range entries {
			inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateNPCJob405, (*corebattle.LifetimeState).ApplyNPCJob405, func(f *corebattle.CallbackContext) { rollbackContext(f, c.Death) })
		}
	}
}
