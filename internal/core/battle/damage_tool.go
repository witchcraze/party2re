package battle

import (
	"math"

	"github.com/witchcraze/party2re/internal/core/random"
)

// ApplyToolDamage has no spell target/category/tension/modifier/counter hooks.
// Interception uses the current actor's items and a nonlethal direct tool hit.
func (s *LifetimeState) ApplyToolDamage(c *DamageContext, targetID string, power float64, direct, nonlethal bool, rng random.Generator) (EffectApplication, error) {
	r := EffectApplication{}
	if c == nil {
		return r, ErrInvalidRequest
	}
	if err := s.validateRecovery(&c.EffectContext, TargetEffect{Payload: CallbackPayload{Number: power}}, rng); err != nil {
		return r, err
	}
	t := s.actor(targetID)
	if t == nil {
		return r, ErrInvalidParticipant
	}
	if t.ConsumeOneHitDefense() {
		s.Narrate(Narration{Kind: NarrateGuard, Target: t.ID})
		r.Returned = true
		return r, nil
	}
	if power == 0 && t.HP > 0 {
		return r, nil
	}
	if err := c.ToolCategory.validate(); err != nil {
		return r, err
	}
	if t.Gear == nil || (!nonlethal && c.Defeat == nil && t.HP <= toolDamageCeiling(t, power, direct)) {
		return r, ErrUnsupportedEffect
	}
	// Neither absent nor job77's numeric package category equals physical.
	r.Amount = rollDamage(power, toolDefense(t), direct, t.BaseStats.Defense, rng)
	before := t.HP
	t.HP -= r.Amount
	s.Narrate(Narration{Kind: NarrateDamage, Target: t.ID, Amount: r.Amount})
	if t.HP <= 0 {
		if nonlethal {
			t.HP = 1
		} else {
			t.HP = 0
			s.Narrate(Narration{Kind: NarrateDefeated, Target: t.ID})
			if err := s.applyDamageDefeat(c, t.ID, rng); err != nil {
				return r, err
			}
			t = s.actor(targetID)
		}
	}
	r.TargetResolution = TargetResolution{TargetEffect: TargetEffect{TargetID: targetID}, Resolved: true}
	r.Returned, r.Applied, r.Delta = true, true, t.HP-before
	return r, nil
}

// toolDamageCeiling is the highest tool hit roll, including the low draw's 1–2
// floor.
func toolDamageCeiling(t *LifetimeActor, power float64, direct bool) int {
	maximum := rollDamage(power, toolDefense(t), direct, t.BaseStats.Defense, resetBoundary(math.Nextafter(1, 0)))
	if !direct || t.BaseStats.Defense > 999 {
		power = power*.5 - toolDefense(t)
	}
	if power*.9 < 1 {
		maximum = max(2, maximum)
	}
	return maximum
}

func toolDefense(t *LifetimeActor) float64 {
	if hasItem(t.ItemDefinitionIDs, "item-162") {
		return (float64(t.Defense)*1.5 + float64(t.Gear.ArmorDefense)) * .3
	}
	return float64(t.Defense+t.Gear.ArmorDefense) * .3
}
