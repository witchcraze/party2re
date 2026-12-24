package battle

import "github.com/witchcraze/party2re/internal/core/random"

// RangedContext retains operation facts; rebuild effect ports after reload.
type RangedContext struct {
	DamageContext
	Arguments
	Status StatusContext
}

func rangedTail(id string) (string, float64, bool) {
	switch id {
	case "job-11-entry-5":
		return "", .07, false
	case "job-11-entry-6":
		return StatusSleep, 55, false
	case "job-42-entry-3":
		return StatusDeadlyPoison, 70, false
	case "job-42-entry-4":
		return StatusParalyze, 35, false
	case "job-42-entry-6":
		return "death", 30, true
	case "job-54-entry-3":
		return StatusDofuu, 30, false
	}
	return "", 0, false
}

func rangedDamage(a *LifetimeActor, id, target string) TargetEffect {
	power, category, direct := float64(a.Attack)*1.2, CategoryPhysical, false
	switch id {
	case "job-11-entry-0", "job-11-entry-3":
		power = float64(a.Agility) * 1.4
	case "job-11-entry-6", "job-42-entry-3":
		power = float64(a.Attack) * 1.1
	case "job-11-entry-7":
		power = float64(a.Attack) * .85
	case "job-42-entry-6":
		power = float64(a.Attack) * 1.7
	case "job-42-entry-7":
		power, category, direct = float64(a.Agility)*1.7, CategoryUntyped, true
	case "job-54-entry-1":
		power, direct = float64(a.Attack)*.6, true
	case "job-54-entry-3":
		power, direct = float64(a.Attack)*.5, true
	case "job-54-entry-4":
		power, direct = 180, true
	case "job-54-entry-5":
		power, direct = float64(a.Attack)*.7, true
	}
	return dualAgilityEffect(target, power, category, direct)
}

// ApplyRanged executes intrinsic bodies; enclosing invocations own listed costs.
func (s *LifetimeState) ApplyRanged(c *RangedContext, id string, rng random.Generator) error {
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	a := s.actor(c.ActorID)
	switch id {
	case "job-11-entry-2", "job-54-entry-2":
		a.Hit = 95
		s.Narrate(Narration{Kind: NarrateComposed, Actor: a.ID})
		return nil
	case "job-11-entry-8":
		a.Extended, a.ExtendedTurns = ExtendedBow, 10
		s.Narrate(Narration{Kind: NarrateBowDrawn, Actor: a.ID})
		return s.statTension(&c.EffectContext, a, false, rng)
	}
	defer s.ownTargetResources(&c.EffectContext)()
	switch id {
	case "job-11-entry-1", "job-54-entry-0", "job-42-entry-0", "job-42-entry-1":
		symbol, chance, category := StatusDofuu, 80.0, CategoryPhysical
		if id == "job-42-entry-0" {
			symbol, category = StatusConfusion, CategoryMagic
		} else if id == "job-42-entry-1" {
			symbol, chance, category = StatusMagicSeal, 90, CategoryMagic
		}
		return withStatusContext(&c.EffectContext, &c.Status, func(sc *StatusContext) error {
			_, err := s.ApplyStatus(sc, controlSymbol(c.shift(), symbol, category), chance, false, false, rng)
			return err
		})
	case "job-42-entry-2":
		_, err := s.ApplyStatUp(&c.EffectContext, controlEffect(c.ActorID, 1, CategoryUntyped), StatAgility, rng)
		return err
	case "job-11-entry-4":
		r, err := s.ApplyStatDown(&c.EffectContext, controlEffect(c.shift(), .15, CategoryPhysical), StatMP, rng)
		if err != nil || !r.Returned || r.TargetID == "" {
			return err
		}
		_, err = s.ApplyMPHealing(&c.EffectContext, controlEffect(c.ActorID, float64(r.Amount), CategoryPhysical), rng)
		return err
	case "job-42-entry-5":
		r, err := s.ResolveEnemyTarget(c.TargetContext, controlSymbol(c.shift(), "collapse", CategoryMagic), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		if !r.Resolved {
			return nil
		}
		t := s.actor(r.TargetID)
		if t.MaxHP > 999 || t.BaseStats.Defense > 999 {
			s.Narrate(Narration{Kind: NarrateResisted, Target: t.ID})
			return nil
		}
		if rng.Float64()*1.5 >= 1 {
			s.Narrate(Narration{Kind: NarrateDodged, Target: t.ID})
			return nil
		}
		_, err = s.ApplyStatDown(&c.EffectContext, controlEffect(t.ID, .75, CategoryMagic), StatHP, rng)
		// The direct write uses the first helper's target even if stat-down redirects.
		if err == nil {
			s.actor(r.TargetID).Status = StatusDeadlyPoison
		}
		return err
	case "job-11-entry-3", "job-54-entry-4":
		e := rangedDamage(a, id, "")
		direct, _ := damageFlags(e)
		_, err := s.ApplyAreaDamage(&c.DamageContext, e.Payload.Number, e.Category, direct, rng)
		return err
	case "job-11-entry-7", "job-54-entry-5":
		count := 3 + int(rng.Float64()*2)
		for range count {
			a = s.actor(c.ActorID)
			if a.HP <= 0 {
				break
			}
			if _, err := s.ApplyDamage(&c.DamageContext, rangedDamage(a, id, ""), rng); err != nil {
				return err
			}
		}
		return nil
	case "job-11-entry-0", "job-11-entry-5", "job-11-entry-6", "job-42-entry-3", "job-42-entry-4", "job-42-entry-6", "job-42-entry-7", "job-54-entry-1", "job-54-entry-3":
		// These share the strike below.
	default:
		return ErrUnsupportedEffect
	}
	symbol, chance, death := rangedTail(id)
	if chance != 0 {
		c.AdditionalEffect = true
		previousDefeat := c.Defeat
		c.Defeat = c.Status.Defeat
		defer func() { c.Defeat = previousDefeat }()
	}
	r, err := s.ApplyDamage(&c.DamageContext, rangedDamage(a, id, c.shift()), rng)
	if err != nil || chance == 0 || !r.Returned || r.TargetID == "" || s.actor(r.TargetID).HP <= 0 {
		return err
	}
	if symbol == "" {
		_, err = s.ApplyStatDown(&c.EffectContext, controlEffect(r.TargetID, chance, CategoryPhysical), StatHit, rng)
	} else {
		err = withStatusContext(&c.EffectContext, &c.Status, func(sc *StatusContext) error {
			_, err := s.ApplyStatus(sc, controlSymbol(r.TargetID, symbol, CategoryPhysical), chance, false, death, rng)
			return err
		})
	}
	return err
}
