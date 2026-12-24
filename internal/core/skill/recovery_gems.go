package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterRecoveryStatGems binds complete native bodies, separately from batch
// scalar Gems. Rebuild operation-local closures after loading saved state.
func (d *BattleDefinitions) RegisterRecoveryStatGems(c *corebattle.EffectContext) {
	if d.RecoveryStatGems == nil {
		d.RecoveryStatGems = make(map[string]bool)
	}
	inv := d.invocations()
	for _, entry := range corebattle.RecoveryStatGemEntries() {
		d.RecoveryStatGems[entry.ID] = true
		inv.Entries[entry.ID] = d.recoveryStatInvocation(c, entry.ID)
	}
}

// RecoveryStatAction returns the entry's metadata after its start check; the
// consumer charges its CMP contribution.
func (d BattleDefinitions) RecoveryStatAction(s *corebattle.LifetimeState, c *corebattle.EffectContext, id string, rng random.Generator) (corebattle.RecoveryStatGemEntry, error) {
	if d.RecoveryStatGems[id] {
		for _, entry := range corebattle.RecoveryStatGemEntries() {
			if entry.ID == id {
				return entry, s.ValidateRecoveryStatGem(entry.SourceID, c, rng)
			}
		}
	}
	return corebattle.RecoveryStatGemEntry{}, corebattle.ErrUnsupportedEffect
}

func (d BattleDefinitions) recoveryStatInvocation(c *corebattle.EffectContext, id string) corebattle.CallbackDefinition {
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
			_, err := d.RecoveryStatAction(s, &child, id, random.Default())
			return err
		},
		Execute: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext, rng random.Generator) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			rollbackContext(frame, c)
			*c = context(frame)
			target := frameTarget(frame)
			entry, err := d.RecoveryStatAction(s, c, id, rng)
			if err != nil {
				return err
			}
			_, err = s.ApplyRecoveryStatGem(entry.SourceID, c, target, rng)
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
