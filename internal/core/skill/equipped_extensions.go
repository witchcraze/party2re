package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterEquippedExtensions binds the certified generic identities. Rebuild the
// closures after reload. They are never appended to NPC or job tables.
func (d *BattleDefinitions) RegisterEquippedExtensions(c *corebattle.EquippedExtensionContext) {
	inv := d.invocations()
	for _, entry := range corebattle.EquippedExtensionEntries() {
		inv.Entries[entry.ID] = frameInvocation(c, entry.ID, func(s *corebattle.LifetimeState, c *corebattle.EquippedExtensionContext, id string, rng random.Generator) error {
			_, err := s.ValidateEquippedExtension(c, id, rng)
			return err
		}, (*corebattle.LifetimeState).ApplyEquippedExtension)
	}
}
