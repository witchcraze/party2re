package battle

import "github.com/witchcraze/party2re/internal/core/random"

// HybridBreathContext carries operation facts; consumers rebuild ports after
// reload and retain the selected entry and arguments with the frozen command.
type HybridBreathContext struct {
	DamageContext
	Arguments
}

func hybridBreathDamage(id string, a *LifetimeActor) (TargetEffect, bool, bool) {
	e := dualAgilityEffect("", 0, CategoryMagic, true)
	area := false
	switch id {
	case "job-39-entry-0":
		e.Payload.Number, area = 25, true
	case "job-39-entry-6":
		e.Payload.Number, e.Category, area = 180, CategoryBreath, true
	case "job-39-entry-7":
		e.Payload.Number, e.Category = float64(a.Agility)*1.8, CategoryPhysical
	case "job-40-entry-0":
		e.Payload.Number = 70
	case "job-40-entry-1":
		e.Payload.Number, area = 60, true
	case "job-40-entry-2":
		e.Payload.Number, area = float64(a.MP)*2, true
	case "job-41-entry-0":
		e.Payload.Number, e.Category, area = 15, CategoryBreath, true
	case "job-41-entry-1":
		e.Payload.Number, e.Category, area = 55, CategoryBreath, true
	case "job-41-entry-2":
		e.Payload.Number, e.Category, area = 115, CategoryBreath, true
	case "job-41-entry-4":
		e.Payload.Number, e.Category, area = 195, CategoryBreath, true
	case "job-44-entry-0":
		e = dualAgilityEffect("", float64(a.Attack)*1.4, CategoryPhysical, false)
	case "job-44-entry-2":
		e = dualAgilityEffect("", float64(a.Defense)*2, CategoryPhysical, false)
	case "job-44-entry-3":
		e.Payload.Number = 170
	case "job-44-entry-5":
		e.Payload.Number = float64(a.Agility) * 1.5
	default:
		return e, false, false
	}
	return e, area, true
}

func (s *LifetimeState) hybridAssault(target string, actorID string) TargetEffect {
	coefficient := 1.8
	if t := s.actor(target); t != nil && t.Temporary != "" {
		coefficient = 2
	}
	return dualAgilityEffect(target, float64(s.actor(actorID).Attack)*coefficient, CategoryPhysical, true)
}

// ApplyHybridBreath executes intrinsic bodies; the invoking owner charges costs
// after normal return. Random/tool MP restoration stays in ApplyInvocations.
func (s *LifetimeState) ApplyHybridBreath(c *HybridBreathContext, id string, rng random.Generator) error {
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	defer s.ownTargetResources(&c.EffectContext)()
	if e, area, ok := hybridBreathDamage(id, s.actor(c.ActorID)); ok {
		if area {
			_, err := s.ApplyAreaDamage(&c.DamageContext, e.Payload.Number, e.Category, true, rng)
			if err == nil && id == "job-40-entry-2" {
				s.actor(c.ActorID).MP = 1
			}
			return err
		}
		e.TargetID = c.shift()
		r, err := s.ApplyDamage(&c.DamageContext, e, rng)
		if err == nil && id == "job-44-entry-2" && r.Amount > 0 {
			_, err = s.ApplyRecoil(&c.EffectContext, &c.End, float64(r.Amount)*.07, rng)
		}
		return err
	}
	switch id {
	case "job-39-entry-1", "job-39-entry-3":
		_, err := s.ApplyPartyStat(&c.EffectContext, .25, CategoryMagic, StatDefense, id == "job-39-entry-3", rng)
		return err
	case "job-39-entry-2", "job-44-entry-4":
		power := 30.0
		if id == "job-44-entry-4" {
			power = 150
		}
		_, err := s.ApplyHealing(&c.EffectContext, controlEffect(c.shift(), power, CategoryMagic), rng)
		return err
	case "job-39-entry-4", "job-41-entry-3":
		status, category, chance := StatusConfusion, CategoryMagic, 50.0
		if id == "job-41-entry-3" {
			status, category, chance = StatusParalyze, CategoryBreath, 35
		}
		return withStatus(&c.EffectContext, nil, func(sc *StatusContext) error {
			_, err := s.ApplyAreaStatus(sc, controlSymbol("", status, category), chance, false, false, rng)
			return err
		})
	case "job-41-entry-5":
		r, err := s.ResolveEnemyTarget(c.TargetContext, controlSymbol(c.shift(), "assault", CategoryUntyped), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		_, err = s.ApplyDamage(&c.DamageContext, s.hybridAssault(r.TargetID, c.ActorID), rng)
		return err
	case "job-44-entry-1":
		_, err := s.ApplyStatUp(&c.EffectContext, controlEffect(c.ActorID, .5, CategoryUntyped), StatDefense, rng)
		return err
	}
	return ErrUnsupportedEffect
}
