package battle

import "github.com/witchcraze/party2re/internal/core/random"

// BaseGuardContext holds intrinsic operation facts; rebuild ports after reload.
type BaseGuardContext struct {
	DamageContext
	Status *StatusContext
	Arguments
}

func baseGuardTemporary(id string) TemporaryEffect {
	switch id {
	case "job-0-entry-4":
		return TemporaryDefense
	case "job-2-entry-3":
		return TemporaryDeflect
	case "job-3-entry-4":
		return TemporaryStrongDefense
	}
	return ""
}

func baseGuardCover(id string) bool {
	return id == "job-1-entry-2" || id == "job-2-entry-4" || id == "job-3-entry-1"
}

// Ratio power inspects the supplied identity before helper fallback/conversion.
func (s *LifetimeState) baseGuardDamage(a *LifetimeActor, id, target string) (TargetEffect, bool) {
	e := dualAgilityEffect(target, float64(a.Attack), CategoryPhysical, false)
	area := false
	switch id {
	case "job-1-entry-0", "job-3-entry-0":
		e.Payload.Number = float64(a.Defense) * 1.4
	case "job-1-entry-1":
		e.Payload.Number *= .9
	case "job-1-entry-4":
		e.Payload.Number, e.Arguments, area = 90, []string{"1"}, true
	case "job-2-entry-0":
		e.Payload.Number, area = e.Payload.Number*.75, true
	case "job-2-entry-1":
		e.Payload.Number = float64(a.Agility) * 1.5
	case "job-2-entry-5":
		e.Payload.Number, e.Category, e.Arguments = e.Payload.Number*.4, CategoryUntyped, []string{"1"}
	case "job-2-entry-6":
		e.Payload.Number = float64(a.Agility) * 2.2
	case "job-2-entry-7":
		area = true
	case "job-2-entry-8":
		e.Arguments = []string{"1"}
		if t := s.actor(target); t != nil && t.TeamID != a.TeamID {
			coefficient := 1.0
			for _, band := range []struct{ threshold, power float64 }{
				{float64(a.MaxHP) * 15, 1.5}, {float64(a.HP) * 10, 1.4}, {float64(a.HP) * 8, 1.3}, {float64(a.HP) * 5, 1.2}, {float64(a.HP) * 3, 1.1},
			} {
				if float64(t.HP) > band.threshold {
					coefficient = band.power
					break
				}
			}
			e.Payload.Number *= coefficient
		} else {
			e.Payload.Number, area = e.Payload.Number*.8, true
		}
	case "job-3-entry-3":
		e.Payload.Number *= 2
	case "job-3-entry-7":
		e.Payload.Number, area = float64(a.Defense)*1.5, true
	}
	return e, area
}

// ApplyBaseGuard executes bodies only; the invocation/consumer owns outer costs.
func (s *LifetimeState) ApplyBaseGuard(c *BaseGuardContext, id string, rng random.Generator) error {
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	a := s.actor(c.ActorID)
	if tmp := baseGuardTemporary(id); tmp != "" {
		a.Temporary = tmp
		kind := map[TemporaryEffect]NarrationKind{TemporaryDefense: NarrateBraced, TemporaryDeflect: NarrateParryStance, TemporaryStrongDefense: NarrateGuardStance}[tmp]
		s.Narrate(Narration{Kind: kind, Target: a.ID})
		return nil
	}
	defer s.ownTargetResources(&c.EffectContext)()
	if baseGuardCover(id) {
		r, err := s.ResolvePartyTarget(c.TargetContext, controlSymbol(c.shift(), "cover", CategoryPhysical), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		if r.Resolved && r.TargetID != c.ActorID {
			a.Temporary, s.actor(r.TargetID).Temporary = TemporaryCovering, TemporaryCover
			s.Narrate(Narration{Kind: NarrateCovering, Actor: a.ID, Target: r.TargetID})
		}
		return nil
	}
	switch id {
	case "job-0-entry-0", "job-0-entry-1", "job-0-entry-2":
		_, err := s.applyNormalStrike(&c.DamageContext, c.shift(), rng)
		return err
	case "job-0-entry-3":
		return s.statTension(&c.EffectContext, a, false, rng)
	case "job-1-entry-3", "job-3-entry-2":
		stat, power := StatAttack, 1.0
		if id == "job-3-entry-2" {
			stat, power = StatDefense, .4
		}
		_, err := s.ApplyStatUp(&c.EffectContext, controlEffect(c.ActorID, power, CategoryPhysical), stat, rng)
		return err
	case "job-2-entry-2":
		return withStatusContext(&c.EffectContext, c.Status, func(sc *StatusContext) error {
			_, err := s.ApplyStatus(sc, controlSymbol(c.shift(), StatusDofuu, CategoryPhysical), 80, false, false, rng)
			return err
		})
	case "job-3-entry-5":
		_, err := s.ApplyPartyStat(&c.EffectContext, .25, CategoryMagic, StatDefense, false, rng)
		return err
	case "job-1-entry-0", "job-1-entry-1", "job-1-entry-4", "job-1-entry-5", "job-1-entry-6", "job-2-entry-0", "job-2-entry-1", "job-2-entry-5", "job-2-entry-6", "job-2-entry-7", "job-2-entry-8", "job-3-entry-0", "job-3-entry-3", "job-3-entry-7":
		// These share the strike below.
	default:
		return ErrUnsupportedEffect
	}
	target := ""
	switch id {
	case "job-1-entry-4", "job-2-entry-0", "job-2-entry-7", "job-3-entry-7":
	default:
		target = c.shift()
	}
	count := 1
	if id == "job-2-entry-6" {
		count = 2
	}
	if id == "job-1-entry-1" {
		c.AdditionalEffect = true
	}
	if id == "job-3-entry-3" {
		s.Narrate(Narration{Kind: NarrateReckless, Actor: c.ActorID})
	}
	for range count {
		if id == "job-2-entry-6" && s.actor(c.ActorID).HP <= 0 {
			break
		}
		e, area := s.baseGuardDamage(s.actor(c.ActorID), id, target)
		if id == "job-1-entry-5" || id == "job-1-entry-6" {
			chance, low := .5, 20.0
			if id == "job-1-entry-6" {
				chance, low = 2.0/3, float64(s.actor(c.ActorID).Attack)*2
			}
			e.Payload.Number = low
			if rng.Float64() < chance {
				e.Payload.Number = float64(s.actor(c.ActorID).Attack) * 3
			}
		}
		if area {
			_, err := s.ApplyAreaDamage(&c.DamageContext, e.Payload.Number, e.Category, len(e.Arguments) > 0, rng)
			return err
		}
		r, err := s.ApplyDamage(&c.DamageContext, e, rng)
		if err != nil {
			return err
		}
		if id == "job-1-entry-1" && r.Returned && r.TargetID != "" && s.actor(r.TargetID).HP > 0 {
			if _, err := s.ApplyStatDown(&c.EffectContext, controlEffect(r.TargetID, .15, CategoryPhysical), StatDefense, rng); err != nil {
				return err
			}
		}
		if id == "job-3-entry-3" {
			s.actor(c.ActorID).Temporary = TemporaryDouble
		}
	}
	return nil
}
