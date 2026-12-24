package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterWeaponSeals binds exactly the three source-backed active callbacks.
// Rebuild these operation-local closures after reload; supply fully admitted
// reset/defeat descendants in c. This does not append seals to any NPC/job table.
func (d *BattleDefinitions) RegisterWeaponSeals(c *corebattle.DamageContext) {
	inv := d.invocations()
	for _, entry := range corebattle.WeaponSealEntries() {
		inv.Entries[entry.ID] = corebattle.CallbackDefinition{
			Validate: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) error {
				if c == nil {
					return corebattle.ErrUnsupportedEffect
				}
				child := *c
				child.TargetContext = frame.TargetContext
				_, err := s.ValidateWeaponSeal(&child, entry.ID, random.Default())
				return err
			},
			Execute: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext, rng random.Generator) error {
				if c == nil {
					return corebattle.ErrUnsupportedEffect
				}
				rollbackContext(frame, c)
				c.TargetContext = frame.TargetContext
				_, err := s.ApplyWeaponSeal(c, entry.ID, rng)
				frame.TargetContext = c.TargetContext
				return err
			},
		}
	}
}
