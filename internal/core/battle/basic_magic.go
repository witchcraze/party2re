package battle

import "github.com/witchcraze/party2re/internal/core/random"

// BasicMagicContext retains operation facts; consumers rebuild ports after reload.
type BasicMagicContext struct {
	DamageContext
	Arguments
}

// basicMagicDamage returns the continuous base interval before helper rounding.
func (s *LifetimeState) basicMagicDamage(c *BasicMagicContext, id string) (base, width float64, area bool) {
	switch id {
	case "job-5-entry-0", "job-6-entry-0":
		return float64(s.actor(c.ActorID).MP) * .18, 0, false
	case "job-5-entry-4":
		return 10, 25, true
	case "job-5-entry-6":
		return 25, 40, true
	case "job-5-entry-9":
		return 80, 100, true
	case "job-6-entry-1":
		return 20, 0, false
	case "job-6-entry-3":
		return 25, 0, true
	case "job-6-entry-5":
		return 70, 0, false
	case "job-6-entry-7":
		return 60, 0, true
	case "job-6-entry-8":
		return 220, 0, false
	case "job-6-entry-9":
		return 600, 0, false
	}
	return 0, 0, false
}

// ApplyBasicMagic composes intrinsic bodies; ordinary costs and indirect MP
// restoration remain with their invoking consumer.
func (s *LifetimeState) ApplyBasicMagic(c *BasicMagicContext, id string, rng random.Generator) error {
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	defer s.ownTargetResources(&c.EffectContext)()
	switch id {
	case "job-5-entry-1":
		_, err := s.ApplyStatUp(&c.EffectContext, controlEffect(c.shift(), .4, CategoryMagic), StatDefense, rng)
		return err
	case "job-5-entry-2":
		return withStatus(&c.EffectContext, nil, func(sc *StatusContext) error {
			_, err := s.ApplyCure(sc, controlSymbol(c.shift(), StatusDeadlyPoison, CategoryMagic), rng)
			return err
		})
	case "job-5-entry-3", "job-5-entry-5", "job-5-entry-8":
		power := 90.0
		if id == "job-5-entry-3" {
			power = 30
		}
		if id == "job-5-entry-8" {
			power = 999
		}
		_, err := s.ApplyHealing(&c.EffectContext, controlEffect(c.shift(), power, CategoryMagic), rng)
		return err
	case "job-6-entry-2":
		_, err := s.ApplyStatDown(&c.EffectContext, controlEffect(c.shift(), .4, CategoryMagic), StatDefense, rng)
		return err
	case "job-6-entry-4":
		_, err := s.ApplyPartyStat(&c.EffectContext, .2, CategoryMagic, StatHit, true, rng)
		return err
	case "job-6-entry-6":
		return withStatus(&c.EffectContext, nil, func(sc *StatusContext) error {
			_, err := s.ApplyStatus(sc, controlSymbol(c.shift(), StatusSleep, CategoryMagic), 65, false, false, rng)
			return err
		})
	case "job-5-entry-0", "job-5-entry-4", "job-5-entry-6", "job-5-entry-9", "job-6-entry-0", "job-6-entry-1", "job-6-entry-3", "job-6-entry-5", "job-6-entry-7", "job-6-entry-8", "job-6-entry-9":
		// These share the strike below.
	default:
		return ErrUnsupportedEffect
	}
	power, width, area := s.basicMagicDamage(c, id)
	if width != 0 {
		power += rng.Float64() * width
	}
	if area {
		_, err := s.ApplyAreaDamage(&c.DamageContext, power, CategoryMagic, true, rng)
		return err
	}
	_, err := s.ApplyDamage(&c.DamageContext, dualAgilityEffect(c.shift(), power, CategoryMagic, true), rng)
	return err
}
