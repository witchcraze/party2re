package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterJobAssets binds only the intrinsic wallet, stored/enhanced-tool, book and
// scavenging positions. Other table owners retain their bodies and full source order.
func (d *BattleDefinitions) RegisterJobAssets(c *corebattle.JobAssetContext) {
	inv := d.invocations()
	for _, id := range []string{"job-7-entry-0", "job-7-entry-2", "job-8-entry-0", "job-28-entry-3", "job-50-entry-7", "job-78-entry-0", "job-78-entry-5", "job-81-entry-2", "job-86-entry-0", "job-86-entry-2", "job-86-entry-3", "job-86-entry-5"} {
		inv.Entries[id] = corebattle.CallbackDefinition{
			Validate: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) error {
				if c == nil {
					return corebattle.ErrUnsupportedEffect
				}
				child := *c
				child.TargetContext, child.Arguments, child.Assets = f.TargetContext, append([]string(nil), f.Arguments...), f.Assets
				child.Frame, child.Catalog = f, d.Invocations
				if f.Defeat != nil {
					child.DefeatContext = f.Defeat
				}
				if f.Damage != nil {
					damage := child.Damage
					child.DamageContext = *f.Damage
					if damage != nil {
						child.Damage = damage
					}
					child.TargetContext = f.TargetContext
				}
				return s.ValidateJobAssets(&child, id, random.Default())
			},
			Execute: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext, rng random.Generator) error {
				if c == nil {
					return corebattle.ErrUnsupportedEffect
				}
				rollbackContext(f, c)
				rollbackContext(f, c.DefeatContext)
				c.TargetContext, c.Arguments, c.Assets = f.TargetContext, append([]string(nil), f.Arguments...), f.Assets
				c.Frame, c.Catalog = f, d.Invocations
				if f.Defeat != nil {
					c.DefeatContext = f.Defeat
				}
				if f.Damage != nil {
					damage := c.Damage
					c.DamageContext = *f.Damage
					if damage != nil {
						c.Damage = damage
					}
					c.TargetContext = f.TargetContext
				}
				err := s.ApplyJobAssets(c, id, rng)
				f.TargetContext, f.Arguments = c.TargetContext, c.Arguments
				if f.Damage != nil {
					damage := f.Damage.Damage
					*f.Damage = c.DamageContext
					if damage != nil {
						f.Damage.Damage = damage
					}
				}
				return err
			},
		}
	}
}
