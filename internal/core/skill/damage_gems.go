package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterDamageGems binds complete native bodies to the existing invocation
// catalog. Rebuild operation-local closures after loading saved battle facts.
func (d *BattleDefinitions) RegisterDamageGems(c *corebattle.DamageContext) {
	inv := d.invocations()
	for _, entry := range corebattle.DamageGemEntries() {
		inv.Entries[entry.ID] = damageGemInvocation(c, entry)
	}
}

// damageGemInvocation preserves source argument consumption.
func damageGemInvocation(c *corebattle.DamageContext, entry corebattle.DamageGemEntry) corebattle.CallbackDefinition {
	return corebattle.CallbackDefinition{
		Validate: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			child := *c
			child.TargetContext = frame.TargetContext
			return s.ValidateDamageGem(entry.SourceID, &child, random.Default())
		},
		Execute: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext, rng random.Generator) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			rollbackContext(frame, c)
			c.TargetContext = frame.TargetContext
			target := frameTarget(frame)
			_, err := s.ApplyDamageGem(entry.SourceID, c, target, rng)
			if entry.TargetScope == corebattle.TargetScopeSingleEnemy {
				consumeFrameTarget(frame)
			}
			frame.TargetContext = c.TargetContext
			return err
		},
	}
}
