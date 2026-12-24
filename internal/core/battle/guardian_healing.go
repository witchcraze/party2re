package battle

import "github.com/witchcraze/party2re/internal/core/random"

// GuardianHealingContext holds operation facts; rebuild ports after reload.
type GuardianHealingContext struct {
	DamageContext
	Arguments
}

// ApplyGuardianHealing composes existing effect owners, without outer costs.
func (s *LifetimeState) ApplyGuardianHealing(c *GuardianHealingContext, id string, rng random.Generator) error {
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	defer s.ownTargetResources(&c.EffectContext)()
	a := s.actor(c.ActorID)
	switch id {
	case "job-17-entry-0", "job-18-entry-3":
		symbol, category := "cover", CategoryPhysical
		if id == "job-18-entry-3" {
			symbol, category = "reflection", CategoryMagic
		}
		r, err := s.ResolvePartyTarget(c.TargetContext, controlSymbol(c.shift(), symbol, category), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		if r.Resolved {
			if id == "job-18-entry-3" {
				s.actor(r.TargetID).Temporary = TemporaryReflectMagic
				s.Narrate(Narration{Kind: NarrateMagicWall, Target: r.TargetID})
			} else if r.TargetID != c.ActorID {
				a.Temporary, s.actor(r.TargetID).Temporary = TemporaryCovering, TemporaryCover
				s.Narrate(Narration{Kind: NarrateCovering, Actor: a.ID, Target: r.TargetID})
			}
		}
	case "job-17-entry-1":
		_, err := s.ApplyHealing(&c.EffectContext, controlEffect(c.shift(), 30, CategoryMagic), rng)
		return err
	case "job-17-entry-2":
		allowed, err := s.checkCategorySeal(a, CategoryMagic, rng)
		if err != nil || !allowed {
			return err
		}
		for _, target := range c.PartyIDs {
			if t := s.actor(target); t.HP > 0 {
				t.Temporary = TemporaryReduceMagic
				s.Narrate(Narration{Kind: NarrateMagicLight, Target: target})
			}
		}
	case "job-17-entry-5":
		_, err := s.ApplyAreaDamage(&c.DamageContext, float64(a.Defense)*1.5, CategoryPhysical, false, rng)
		return err
	case "job-18-entry-5":
		_, err := s.ApplyPartyHealing(&c.EffectContext, 120, CategoryMagic, rng)
		return err
	case "job-18-entry-7":
		saved := a.Tension
		a.Tension = 1
		total := 0
		for _, target := range c.PartyIDs {
			t := s.actor(target)
			if t.HP <= 0 {
				t.HP = 1
				s.Narrate(Narration{Kind: NarrateRevivalSpaced, Target: target})
			}
			power := min(300, int(float64(t.MaxHP)*.3))
			r, err := s.ApplyHealing(&c.EffectContext, controlEffect(target, float64(power), CategoryMagic), rng)
			if err != nil {
				return err
			}
			total += r.Amount
		}
		if !s.SkillHistory[a.TeamID][id] {
			if _, err := s.ApplyDamage(&c.DamageContext, dualAgilityEffect(c.shift(), float64(total), CategoryMagic, true), rng); err != nil {
				return err
			}
			s.RecordFirstUse(s.actor(c.ActorID).TeamID, id)
		}
		s.actor(c.ActorID).Tension = saved
	default:
		return withStatus(&c.EffectContext, nil, func(sc *StatusContext) error {
			var err error
			switch id {
			case "job-17-entry-3":
				_, err = s.ApplyPartyCure(sc, controlSymbol("", StatusParalyze, CategoryMagic), rng)
			case "job-18-entry-0":
				_, err = s.ApplyCure(sc, controlSymbol(c.shift(), StatusDeadlyPoison, CategoryMagic), rng)
			case "job-18-entry-1":
				_, err = s.ApplyAreaStatus(sc, controlSymbol("", StatusDanceSeal, CategoryDance), 70, false, false, rng)
			case "job-18-entry-2":
				_, err = s.ApplyPartyCure(sc, controlSymbol("", StatusSleep, CategorySong), rng)
			default:
				err = ErrUnsupportedEffect
			}
			return err
		})
	}
	return nil
}
