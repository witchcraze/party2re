package skill

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// RegisterBooks binds the certified book identities. Rebuild the closures after
// reload. They are never appended to NPC or job tables.
func (d *BattleDefinitions) RegisterBooks(c *corebattle.BookContext) {
	inv := d.invocations()
	for _, entry := range corebattle.BookEntries() {
		inv.Entries[entry.ID] = frameInvocation(c, entry.ID, (*corebattle.LifetimeState).ValidateBook, (*corebattle.LifetimeState).ApplyBook)
	}
}
