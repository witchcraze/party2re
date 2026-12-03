package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterWeaponWeatherStance contributes full ordered tables, binding21
// bodies and preserving the separately owned wallet28.3 binding if supplied.
func (d *BattleDefinitions) RegisterWeaponWeatherStance(c *corebattle.WeaponWeatherStanceContext) {
	inv := d.invocations()
	for _, job := range []int{24, 27, 28} {
		entries := corebattle.WeaponWeatherStanceEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID != "job-28-entry-3" {
				inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateWeaponWeatherStance, (*corebattle.LifetimeState).ApplyWeaponWeatherStance)
			}
		}
	}
}
