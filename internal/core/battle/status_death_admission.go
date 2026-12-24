package battle

import "math"

// Keep helper recovery attached to its original recipient across one-pass
// temporary and field redirects; the redirected target does not absorb again.
func (s *LifetimeState) statusTargetCandidates(c *DamageContext, e TargetEffect) ([]TargetResolution, error) {
	var candidates []TargetResolution
	for _, id := range s.damageInitialTargetIDs(c, e) {
		effects := []TargetEffect{e}
		effects[0].TargetID = id
		recoveries := []TargetResolution{{}}
		if s.actor(c.ActorID).Temporary != TemporaryPhantom {
			effects = s.temporaryTargetCandidates(c.TargetContext, e, []string{id}, nil)
			if s.actor(id).Temporary == TemporaryAbsorbMagic && e.Category == CategoryMagic {
				recoveries = nil
				draws := []float64{0, math.Nextafter(1, 0)}
				for i := 0; i < 20; i++ {
					draws = append(draws, (float64(i)+.5)/20)
				}
				for _, draw := range draws {
					incoming := e
					incoming.TargetID = id
					r, err := s.ResolveTemporary(c.TargetContext, incoming, resetBoundary(draw))
					if err != nil {
						return nil, err
					}
					recoveries = append(recoveries, TargetResolution{MPRecoveryTarget: r.MPRecoveryTarget, MPRecovery: r.MPRecovery})
				}
			}
		}
		for _, effect := range s.phantomTargetCandidates(c.TargetContext, effects) {
			for _, recovery := range recoveries {
				recovery.TargetEffect = effect
				candidates = append(candidates, recovery)
			}
		}
	}
	return candidates, nil
}
