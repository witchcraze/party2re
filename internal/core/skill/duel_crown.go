package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterDuelCrown contributes the complete, ordered job74 table. Functions
// are rebuilt from saved operation facts; no callback is replayed on reload.
func (d *BattleDefinitions) RegisterDuelCrown(c *corebattle.DuelCrownContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	entries := corebattle.DuelCrownEntries()
	d.Invocations.JobTables[74] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
	for _, entry := range entries {
		d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateDuelCrown, (*corebattle.LifetimeState).ApplyDuelCrown)
	}
}
