package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterDefenseGems binds complete bodies, independently of scalar Gems.
// Rebuild these operation-local closures after loading serialized battle facts.
func (d *BattleDefinitions) RegisterDefenseGems() {
	if d.DefenseGems == nil {
		d.DefenseGems = make(map[string]bool)
	}
	inv := d.invocations()
	for _, e := range corebattle.DefenseGemEntries() {
		d.DefenseGems[e.ID] = true
		inv.Entries[e.ID] = d.defenseGemInvocation(e.ID)
	}
}

// DefenseGemAction returns the entry's metadata after its start check; the
// consumer charges its CMP contribution.
func (d BattleDefinitions) DefenseGemAction(s *corebattle.LifetimeState, c corebattle.TargetContext, id string, rng random.Generator) (corebattle.DefenseGemEntry, error) {
	if d.DefenseGems[id] {
		for _, e := range corebattle.DefenseGemEntries() {
			if e.ID == id {
				return e, s.ValidateDefenseGem(e.SourceID, c, rng)
			}
		}
	}
	return corebattle.DefenseGemEntry{}, corebattle.ErrUnsupportedEffect
}

func (d BattleDefinitions) defenseGemInvocation(id string) corebattle.CallbackDefinition {
	return corebattle.CallbackDefinition{
		Validate: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) error {
			_, err := d.DefenseGemAction(s, f.TargetContext, id, random.Default())
			return err
		},
		Execute: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext, rng random.Generator) error {
			e, err := d.DefenseGemAction(s, f.TargetContext, id, rng)
			if err != nil {
				return err
			}
			_, err = s.ApplyDefenseGem(e.SourceID, f.TargetContext, frameTarget(f), rng)
			if err == nil && (f.Custom || e.TargetScope == corebattle.TargetScopeSingleAlly) {
				consumeFrameTarget(f)
			}
			return err
		},
	}
}
