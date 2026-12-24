package battle

import "github.com/witchcraze/party2re/internal/core/random"

func (s *LifetimeState) applyNamedDamageTail(c *DamageContext, category CallbackCategory, power float64, rng random.Generator) error {
	if s.Fields.Current() == "cosmic" && category == CategoryMagic && c.DamageCalls > 1 && c.AreaDamageCalls == 0 {
		r, err := s.ResolveEnemyTarget(c.TargetContext, controlSymbol("", "cosmic", CategoryMagic), rng)
		if err != nil {
			return err
		}
		if c.targetResources != nil {
			c.targetResources(r)
		}
		if r.Resolved && s.actor(r.TargetID).HP > 0 {
			s.Narrate(Narration{Kind: NarrateMeteor})
			if _, err := s.ApplyToolDamage(c, r.TargetID, power*.9, true, false, rng); err != nil {
				return err
			}
		}
	}
	if s.Fields.Current() == "antlion" && s.actor(c.ActorID).HP > 0 {
		a := s.actor(c.ActorID)
		if rng.Float64()*3 < 1 {
			a.Status = StatusDofuu
			s.Narrate(Narration{Kind: NarrateStumble, Actor: a.ID})
		}
		if rng.Float64()*2 < 1 {
			lowered := int(float64(a.BaseStats.Defense) * .3)
			a.Defense = max(int(float64(a.BaseStats.Defense)*.2), a.Defense-lowered)
			s.Narrate(Narration{Kind: NarrateStatDown, Target: a.ID, Stat: StatDefense, Amount: lowered})
		}
	}
	return nil
}
