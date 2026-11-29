package battle

import "github.com/witchcraze/party2re/internal/core/random"

// validateSacrificeDefeat checks the self-defeat that follows each reachable
// restoration or area-death outcome against its owner hooks without executing them.
func (s *LifetimeState) validateSacrificeDefeat(c *RevivalContext, mode string, e TargetEffect) error {
	if c.Defeat == nil {
		return ErrUnsupportedEffect
	}
	var states []LifetimeState
	switch mode {
	case "sacrifice":
		p := s.callbackCopy()
		for _, target := range c.PartyIDs {
			if target != c.ActorID {
				p.actor(target).HP = p.actor(target).MaxHP
			}
		}
		states = append(states, p)
	case "last":
		for _, candidate := range s.partyTargetCandidates(c.TargetContext, e, nil) {
			if candidate.TargetID != c.ActorID {
				p := s.callbackCopy()
				t := p.actor(candidate.TargetID)
				t.HP, t.MP = t.MaxHP, t.MaxMP
				states = append(states, p)
			}
		}
	case "death-sacrifice":
		if c.Deaths == nil || c.Deaths.Defeat == nil {
			return ErrUnsupportedEffect
		}
		status := *c.Deaths
		status.TargetContext = c.TargetContext
		var err error
		if states, err = s.projectAreaDeath(&status, sacrificeDeaths, 60, false, true, random.Default()); err != nil {
			return err
		}
	}
	for _, p := range states {
		defeat := *c.Defeat
		defeat.TargetContext = c.TargetContext
		if _, err := p.projectDefeatBranches(&defeat, c.ActorID, random.Default(), map[string]bool{}, true); err != nil {
			return err
		}
	}
	return nil
}
