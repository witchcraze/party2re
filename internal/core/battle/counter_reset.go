package battle

import "github.com/witchcraze/party2re/internal/core/random"

// CounterResetContext contains operation facts; ports are rebuilt after reload.
type CounterResetContext struct {
	DamageContext
	Arguments
	StatusDefeat *DefeatContext
}

func counterResetTemporary(id string) TemporaryEffect {
	switch id {
	case "job-35-entry-0":
		return TemporaryDeflect
	case "job-36-entry-0":
		return TemporaryReflectDance
	case "job-36-entry-1":
		return TemporaryReflectBreath
	case "job-36-entry-2":
		return TemporaryReflectMagic
	case "job-36-entry-3":
		return TemporaryReflectAttack
	}
	return ""
}

// ApplyCounterReset executes intrinsic callbacks. The enclosing invocation
// retains ordinary costs and indirect MP restoration, including no-effect.
func (s *LifetimeState) ApplyCounterReset(c *CounterResetContext, id string, rng random.Generator) error {
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	defer s.ownTargetResources(&c.EffectContext)()
	a := s.actor(c.ActorID)
	if tmp := counterResetTemporary(id); tmp != "" {
		a.Temporary = tmp
		if tmp == TemporaryDeflect {
			s.Narrate(Narration{Kind: NarrateDeflectStance, Target: a.ID})
		} else {
			s.Narrate(Narration{Kind: NarrateMimic, Target: a.ID, Status: string(tmp)})
		}
		return nil
	}
	switch id {
	case "job-35-entry-5", "job-37-entry-1":
		allowed, err := s.checkCategorySeal(a, CategoryMagic, rng)
		if err != nil || !allowed {
			return err
		}
		stance := NarrateMagicProof
		a.Temporary = TemporaryNullMagic
		if id == "job-37-entry-1" {
			a.Temporary, stance = TemporaryAbsorbMagic, NarrateMysticLight
		}
		s.Narrate(Narration{Kind: stance, Target: a.ID})
	case "job-35-entry-3":
		_, err := s.ApplyAreaDamage(&c.DamageContext, 180, CategoryBreath, true, rng)
		return err
	case "job-35-entry-4", "job-37-entry-6":
		_, err := s.ApplyHealing(&c.EffectContext, controlEffect(c.ActorID, 300, CategoryUntyped), rng)
		return err
	case "job-37-entry-3":
		for _, target := range c.PartyIDs {
			if t := s.actor(target); t.HP > 0 {
				t.Temporary = TemporaryReduceMagic
				s.Narrate(Narration{Kind: NarrateMagicLight, Target: target})
			}
		}
	case "job-37-entry-4":
		r, err := s.ResolvePartyTarget(c.TargetContext, controlSymbol(c.shift(), string(TemporaryReflectMagic), CategoryMagic), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		if r.Resolved {
			s.actor(r.TargetID).Temporary = TemporaryReflectMagic
			s.Narrate(Narration{Kind: NarrateMagicWall, Target: r.TargetID})
		}
	case "job-37-entry-7":
		r, err := s.ResolveEnemyTarget(c.TargetContext, controlSymbol(c.shift(), "break", CategoryPhysical), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		if r.Resolved {
			t := s.actor(r.TargetID)
			t.Temporary, t.Tension, t.Attack, t.Defense = "", 1, t.BaseStats.Attack, t.BaseStats.Defense
			s.Narrate(Narration{Kind: NarrateGearSealed, Target: t.ID})
		}
	default:
		if id == "job-35-entry-6" {
			c.AdditionalEffect = true
			if _, err := s.ApplyAreaDamage(&c.DamageContext, 150, CategoryMagic, true, rng); err != nil {
				return err
			}
		}
		return withStatus(&c.EffectContext, c.StatusDefeat, func(sc *StatusContext) error {
			var err error
			switch id {
			case "job-35-entry-2":
				_, err = s.ApplyStatus(sc, controlSymbol(c.shift(), "death", CategoryMagic), 20, false, true, rng)
			case "job-35-entry-6":
				_, err = s.ApplyAreaStatus(sc, controlSymbol("", StatusParalyze, CategoryMagic), 20, false, false, rng)
			case "job-37-entry-0":
				_, err = s.ApplyAreaStatus(sc, controlSymbol("", StatusMagicSeal, CategoryMagic), 70, false, false, rng)
			case "job-37-entry-2":
				_, err = s.ApplyAreaStatus(sc, controlSymbol("", StatusDanceSeal, CategoryDance), 70, false, false, rng)
			case "job-37-entry-5":
				_, err = s.ApplyStatus(sc, controlSymbol(c.shift(), StatusPhysicalSeal, CategoryUntyped), 80, false, false, rng)
			default:
				err = ErrUnsupportedEffect
			}
			return err
		})
	}
	return nil
}
