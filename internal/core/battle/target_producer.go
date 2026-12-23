package battle

import "github.com/witchcraze/party2re/internal/core/random"

type TemporaryApplication struct {
	Applied          bool
	MPRecovery       int
	MPRecoveryTarget string
}

// ApplyTemporaryGem reconstructs only the finite temporary producers at
// _data.cgi:2122–2141. sourceID is provenance, not a transport/catalog action ID.
// Enclosing custom admission/costs and the later regeneration/revival/MP effects
// retain their respective owners; this operation alone cannot certify a slot.
// Applied=false with nil error is a normally returning no-effect callback.
func (s *LifetimeState) ApplyTemporaryGem(sourceID int, c TargetContext, targetID string, rng random.Generator) (TemporaryApplication, error) {
	result := TemporaryApplication{}
	if err := s.validateTargetContext(c, rng); err != nil {
		return result, err
	}
	entry, err := defenseGemEntry(sourceID)
	if err != nil || entry.temporary == "" {
		return result, ErrUnsupportedEffect
	}
	scope, category := entry.TargetScope, entry.Category
	a := s.actor(c.ActorID)
	if scope == TargetScopeSingleAlly {
		r, err := s.ResolvePartyTarget(c, entry.target(targetID), rng)
		// Three source callbacks announce the stance without checking for a target.
		unchecked := sourceID == 41 || sourceID == 42 || sourceID == 45
		if err != nil || !r.Resolved && !unchecked {
			return result, err
		}
		return TemporaryApplication{Applied: entry.write(s, c, r.TargetID) && r.Resolved, MPRecovery: r.MPRecovery, MPRecoveryTarget: r.MPRecoveryTarget}, nil
	}
	if category != CategoryUntyped {
		allowed, err := s.checkCategorySeal(a, category, rng)
		if err != nil || !allowed {
			return result, err
		}
	}
	if scope == TargetScopeSelf {
		result.Applied = entry.write(s, c, c.ActorID)
		return result, nil
	}
	for _, id := range c.PartyIDs {
		target := s.actor(id)
		if target.HP > 0 {
			entry.write(s, c, id)
			result.Applied = true
		}
	}
	return result, nil
}
