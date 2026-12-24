package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterDefenseGems binds complete bodies, independently of scalar Gems.
// Rebuild these operation-local closures after loading serialized battle facts.
func (d *BattleDefinitions) RegisterDefenseGems() {
	inv := d.invocations()
	for _, e := range corebattle.DefenseGemEntries() {
		inv.Entries[e.ID] = defenseGemInvocation(e)
	}
}

func defenseGemInvocation(e corebattle.DefenseGemEntry) corebattle.CallbackDefinition {
	return corebattle.CallbackDefinition{
		Validate: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) error {
			return s.ValidateDefenseGem(e.SourceID, f.TargetContext, random.Default())
		},
		Execute: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext, rng random.Generator) error {
			_, err := s.ApplyDefenseGem(e.SourceID, f.TargetContext, frameTarget(f), rng)
			if err == nil && (f.Custom || e.TargetScope == corebattle.TargetScopeSingleAlly) {
				consumeFrameTarget(f)
			}
			return err
		},
	}
}
