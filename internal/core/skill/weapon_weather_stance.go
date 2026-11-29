package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterWeaponWeatherStance contributes full ordered tables, binding21
// bodies and preserving the separately owned wallet28.3 binding if supplied.
func (d *BattleDefinitions) RegisterWeaponWeatherStance(c *corebattle.WeaponWeatherStanceContext) {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	for _, job := range []int{24, 27, 28} {
		entries := corebattle.WeaponWeatherStanceEntries(job)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID != "job-28-entry-3" {
				d.Invocations.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateWeaponWeatherStance, (*corebattle.LifetimeState).ApplyWeaponWeatherStance)
			}
		}
	}
}
