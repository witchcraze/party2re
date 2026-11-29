package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterTreatmentMischief contributes full tables and 29 intrinsic bodies.
// Revival57.4 and the other resource/asset/random bodies retain their owners.
func (d *BattleDefinitions) RegisterTreatmentMischief(c *corebattle.TreatmentMischiefContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for _, job := range []int{50, 51, 55, 56, 57, 78} {
		entries := corebattle.TreatmentMischiefEntries(job)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for pos, entry := range entries {
			if job == 50 && pos >= 5 || job == 51 && pos == 5 || job == 55 && pos >= 6 || job == 56 && (pos == 3 || pos == 5) || job == 57 && pos == 4 || job == 78 && pos != 3 {
				continue
			}
			d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateTreatmentMischief, (*corebattle.LifetimeState).ApplyTreatmentMischief)
		}
	}
}
