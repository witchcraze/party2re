package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterRecoveryStatGems binds complete native bodies, separately from batch
// scalar Gems. Rebuild operation-local closures after loading saved state.
func (d *BattleDefinitions) RegisterRecoveryStatGems(c *corebattle.EffectContext) {
	inv := d.invocations()
	for _, entry := range corebattle.RecoveryStatGemEntries() {
		inv.Entries[entry.ID] = recoveryStatInvocation(c, entry)
	}
}

func recoveryStatInvocation(c *corebattle.EffectContext, entry corebattle.RecoveryStatGemEntry) corebattle.CallbackDefinition {
	context := func(frame *corebattle.CallbackContext) corebattle.EffectContext {
		child := *c
		if frame.Damage != nil {
			child = frame.Damage.EffectContext
			child.Damage = c.Damage
		}
		child.TargetContext = frame.TargetContext
		return child
	}
	return corebattle.CallbackDefinition{
		Validate: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			child := context(frame)
			return s.ValidateRecoveryStatGem(entry.SourceID, &child, random.Default())
		},
		Execute: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext, rng random.Generator) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			rollbackContext(frame, c)
			*c = context(frame)
			target := frameTarget(frame)
			_, err := s.ApplyRecoveryStatGem(entry.SourceID, c, target, rng)
			if err == nil && (frame.Custom || entry.TargetScope == corebattle.TargetScopeSingleAlly || entry.TargetScope == corebattle.TargetScopeSingleEnemy) {
				consumeFrameTarget(frame)
			}
			frame.TargetContext = c.TargetContext
			if frame.Damage == nil {
				frame.Damage = &corebattle.DamageContext{}
			}
			frame.Damage.EffectContext = *c
			return err
		},
	}
}
