package skill

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// RegisterSummonAppearanceGems binds the existing bodies.
// Rebuild operation ports from frozen stage facts after reload.
func (d *BattleDefinitions) RegisterSummonAppearanceGems(roster *corebattle.RosterContext) {
	inv := d.invocations()
	inv.Entries["gem_summon_sky"] = rosterInvocation(roster, "gem_summon_sky")
}
