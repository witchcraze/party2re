package battle

import "github.com/witchcraze/party2re/internal/core/random"

func (s *LifetimeState) applyDoubleTail(c *RosterContext, rng random.Generator) (RosterResult, error) {
	r := RosterResult{}
	c.AdditionalEffect = true
	for _, id := range c.EnemyIDs {
		hit, err := s.ApplyDamage(&c.DamageContext, rosterEffect(id, 150, CategoryBreath, true), rng)
		if err != nil {
			return r, err
		}
		r.Effects = append(r.Effects, hit)
		if rng.Float64()*2 >= 1 {
			// The original never checks that the hit returned a target.
			doused := ""
			if hit.Returned {
				doused = hit.TargetID
			}
			s.Narrate(Narration{Kind: NarrateDoused, Target: doused})
			s.record(doused).Temporary = TemporaryDouble
		}
	}
	r.Applied = len(r.Effects) > 0
	return r, nil
}

func venomRepeats(a *LifetimeActor) int {
	if a.RosterIdentity == callingIdentity(87) && a.SummonForm >= 1 {
		return 2
	}
	return 1
}

func (s *LifetimeState) applyVenom(c *RosterContext, helperID string, rng random.Generator) (RosterResult, error) {
	r := RosterResult{HelperID: helperID}
	h := s.actor(helperID)
	repeats := 1
	if venomRepeats(h) == 2 {
		chance := 4.0
		if h.SummonForm == 2 {
			chance = 2
		}
		if rng.Float64()*chance < 1 {
			repeats = 2
		}
	}
	for range repeats {
		for _, id := range c.EnemyIDs {
			hit, err := s.ApplyDamage(&c.DamageContext, rosterEffect(id, 120, CategoryBreath, true), rng)
			if err != nil {
				return r, err
			}
			r.Effects = append(r.Effects, hit)
			if id != hit.TargetID {
				continue
			}
			t := s.actor(id)
			if t.MaxHP > 999 || t.BaseStats.Defense > 999 {
				if rng.Float64()*3 < 1 {
					t.Status = StatusPoison
					s.Narrate(Narration{Kind: NarrateStatus, Target: id, Status: StatusPoison})
				}
			} else {
				status := []string{StatusDeadlyPoison, StatusParalyze}[int(rng.Float64()*2)]
				child := TargetEffect{TargetID: id, Category: CategoryBreath, Payload: CallbackPayload{Symbol: status}}
				if _, err := s.applyCallingStatus(c, child, 75, false, false, rng); err != nil {
					return r, err
				}
			}
		}
	}
	s.growHelper(c, helperID, 5, rng)
	r.Applied = len(r.Effects) > 0
	return r, nil
}
