package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterResources binds intrinsic bodies only, without a partial job50 table
// or scalar batch effects. Rebuild operation closures after loading run facts.
func (d *BattleDefinitions) RegisterResources(c *corebattle.DamageContext) {
	inv := d.invocations()
	for _, entry := range corebattle.ResourceEntries() {
		inv.Entries[entry.ID] = resourceInvocation(c, entry)
	}
}

func resourceInvocation(c *corebattle.DamageContext, e corebattle.ResourceEntry) corebattle.CallbackDefinition {
	return corebattle.CallbackDefinition{
		Validate: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			child := *c
			child.TargetContext = f.TargetContext
			return s.ValidateResource(&child, e.ID, frameTarget(f), random.Default())
		},
		Execute: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext, rng random.Generator) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			rollbackContext(f, c)
			c.TargetContext = f.TargetContext
			_, err := s.ApplyResource(c, e.ID, frameTarget(f), rng)
			if err == nil && (e.TargetScope == corebattle.TargetScopeSingleAlly || e.TargetScope == corebattle.TargetScopeSingleEnemy) {
				consumeFrameTarget(f)
			}
			f.TargetContext = c.TargetContext
			return err
		},
	}
}
