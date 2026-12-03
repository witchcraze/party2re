package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterDuelCrown contributes the complete, ordered job74 table. Functions
// are rebuilt from saved operation facts; no callback is replayed on reload.
func (d *BattleDefinitions) RegisterDuelCrown(c *corebattle.DuelCrownContext) {
	inv := d.invocations()
	entries := corebattle.DuelCrownEntries()
	inv.JobTables[74] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
	for _, entry := range entries {
		inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateDuelCrown, (*corebattle.LifetimeState).ApplyDuelCrown)
	}
}
