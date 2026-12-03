package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RegisterTimeMixedMagic contributes complete tables without certifying the
// separately owned job29 field or job31 arithmetic bodies. Registration order
// with RegisterArithmetic does not change identities, bindings or table order.
func (d *BattleDefinitions) RegisterTimeMixedMagic(c *corebattle.TimeMixedMagicContext) {
	inv := d.invocations()
	for _, job := range []int{29, 30, 31} {
		entries := corebattle.TimeMixedMagicEntries(job)
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			if entry.ID == "job-29-entry-7" || job == 31 && (entry.ID == "job-31-gravity" || entry.ID == "job-31-death" || entry.ID == "job-31-reverse") {
				continue
			}
			inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateTimeMixedMagic, (*corebattle.LifetimeState).ApplyTimeMixedMagic)
		}
	}
}
