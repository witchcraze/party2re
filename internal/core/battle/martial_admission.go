package battle

import "github.com/witchcraze/party2re/internal/core/random"

// ValidateMartial admits descendants without consuming state, arguments or RNG.
func (s *LifetimeState) ValidateMartial(c *MartialContext, id string, rng random.Generator) error {
	if s == nil || c == nil {
		return ErrInvalidRequest
	}
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	known := false
	for _, job := range []int{4, 23, 25} {
		for _, entry := range MartialEntries(job) {
			known = known || entry.ID == id
		}
	}
	if !known {
		return ErrUnsupportedEffect
	}
	p, child := s.callbackCopy(), *c
	child.Arguments = append([]string(nil), c.Arguments...)
	if applyMartialInline(&p, &child, id) {
		return nil
	}
	a := p.actor(c.ActorID)
	switch id {
	case "job-4-entry-7":
		return p.validateRepeatedActorDamage(&child.DamageContext, 5, func(_ int, actor *LifetimeActor) TargetEffect {
			return martialDamage(actor, id, "")
		}, rng)
	case "job-23-entry-3":
		targets := [2]string{child.shift(), child.shift()}
		return p.validateRepeatedActorDamage(&child.DamageContext, len(targets), func(hit int, actor *LifetimeActor) TargetEffect {
			return martialDamage(actor, id, targets[hit])
		}, rng)
	case "job-4-entry-0", "job-25-entry-0", "job-25-entry-5":
		power, direct := float64(a.Attack)*.75, false
		if id == "job-25-entry-0" {
			power = float64(a.Attack) * .8
		} else if id == "job-25-entry-5" {
			power, direct = 120, true
		}
		return p.validateAreaDamage(&child.DamageContext, dualAgilityEffect("", power, CategoryPhysical, direct), rng)
	case "job-4-entry-2":
		return p.ValidateStatUp(&child.EffectContext, controlEffect(child.ActorID, .4, CategoryPhysical), StatAgility, rng)
	case "job-4-entry-8", "job-23-entry-1":
		e := controlEffect(child.ActorID, .4, CategoryPhysical)
		admission := statUpAdmission{mayReplace: make(map[string]float64)}
		for _, stat := range []BattleStat{StatAttack, StatDefense} {
			if err := p.validateStatUp(&child.EffectContext, e, stat, rng, admission); err != nil {
				return err
			}
			p.recordStatUp205(&child.EffectContext, e, stat, &admission)
		}
		return nil
	case "job-4-entry-4", "job-4-entry-5":
		if child.Status == nil {
			return ErrUnsupportedEffect
		}
		status := *child.Status
		status.EffectContext = child.EffectContext
		symbol, chance, death := StatusDofuu, 75.0, false
		if id == "job-4-entry-5" {
			symbol, chance, death = "death", 19, true
		}
		return p.ValidateStatus(&status, controlSymbol(child.shift(), symbol, CategoryPhysical), chance, false, death, rng)
	case "job-25-entry-1":
		return p.validatePartyTarget(child.TargetContext, controlEffect(child.ActorID, 100, CategoryPhysical), rng)
	}
	// The drain's returned positive amount heals the known actor with the same
	// physical category; it adds no context beyond a reachable damage helper.
	hit := martialDamage(a, id, child.shift())
	return p.admitDamageHit(&child.DamageContext, hit, hit.Payload.Number, rng)
}
