package battle

import "github.com/witchcraze/party2re/internal/core/random"

// ValidateDualAgility shares the damage/status admission owners and never runs
// external reset/defeat hooks, consumes arguments, or draws committed RNG.
func (s *LifetimeState) ValidateDualAgility(c *DualAgilityContext, id string, rng random.Generator) error {
	if s == nil || c == nil {
		return ErrInvalidRequest
	}
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	known := false
	for _, job := range []int{77, 83} {
		for _, temporary := range []bool{false, true} {
			for _, entry := range DualAgilityEntries(job, temporary) {
				known = known || entry.ID == id
			}
		}
	}
	if !known {
		return ErrUnsupportedEffect
	}
	p := s.callbackCopy()
	child := *c
	child.Arguments = append([]string(nil), c.Arguments...)
	a := p.actor(c.ActorID)
	if id == "job-83-entry-1" || id == "job-83-entry-4" {
		return nil
	}
	switch id {
	case "job-77-entry-0":
		child.ToolCategory = ToolCategoryContext{Source: "job77", SavedAttack: float64(a.Attack)}
		a.Attack = int(float64(a.Attack) * .75)
		target := child.shift()
		return p.validateNormalStrikes(&child.DamageContext, rng, target, target)
	case "job-83-entry-0":
		a.Agility *= 5
		a.Hit += 5
		return p.validateNormalStrikes(&child.DamageContext, rng, child.shift())
	case "job-83-entry-2":
		if child.Status == nil {
			return ErrUnsupportedEffect
		}
		status := *child.Status
		status.EffectContext = child.EffectContext
		return p.ValidateStatus(&status, TargetEffect{TargetID: child.shift(), Category: CategoryPhysical, Payload: CallbackPayload{Symbol: "death"}}, 19, false, true, rng)
	case "job-77-entry-1":
		first := TargetEffect{TargetID: child.shift(), Category: CategoryUntyped, Payload: CallbackPayload{Symbol: "tension"}}
		converted, _, err := a.ConvertEnemyCategory(child.TargetContext, first)
		if err != nil {
			return err
		}
		var effects []TargetEffect
		for _, candidate := range p.damageCandidates(&child.DamageContext, converted) {
			t := p.actor(candidate.TargetID)
			effects = append(effects, dualAgilityEffect(t.ID, float64(a.Attack)*(t.Tension+1)/2, CategoryPhysical, false))
		}
		// Only an unresolved first helper uses the absent-argument fallback.
		unresolved := len(effects) == 0
		if a.Status != StatusConfusion {
			target := p.actor(first.TargetID)
			if target != nil && target.TeamID != a.TeamID {
				unresolved = unresolved || target.HP <= 0
			} else {
				for _, target := range child.EnemyIDs {
					unresolved = unresolved || p.actor(target).HP <= 0
				}
			}
		}
		if unresolved {
			effects = append(effects, dualAgilityEffect("", float64(a.Attack)*.5, CategoryPhysical, false))
		}
		for _, effect := range effects { // These are alternatives, not a sequence.
			if err := p.ValidateDamage(&child.DamageContext, effect, rng); err != nil {
				return err
			}
		}
		return nil
	}
	if a.HP <= 0 && id != "job-83-entry-5" {
		return nil
	}
	switch id {
	case "job-77-entry-2":
		return p.admitDualAgilityWaves(&child.DamageContext, 3, rng)
	case "job-77-entry-3":
		target := child.shift()
		return p.validateRepeatedActorDamage(&child.DamageContext, 2, func(_ int, actor *LifetimeActor) TargetEffect {
			return dualAgilityEffect(target, float64(actor.Attack), CategoryUntyped, false)
		}, rng)
	case "job-77-entry-4":
		return p.validateRepeatedActorDamage(&child.DamageContext, 3, func(_ int, actor *LifetimeActor) TargetEffect {
			return dualAgilityEffect("", float64(actor.Attack), CategoryPhysical, false)
		}, rng)
	case "job-77-entry-4-temporary":
		a.Temporary = ""
		return p.validateRepeatedActorDamage(&child.DamageContext, 6, func(_ int, actor *LifetimeActor) TargetEffect {
			return dualAgilityEffect("", float64(actor.Attack)*.55, CategoryPhysical, true)
		}, rng)
	case "job-83-entry-3":
		targets := [3]string{child.shift(), child.shift(), child.shift()}
		return p.validateRepeatedActorDamage(&child.DamageContext, len(targets), func(hit int, actor *LifetimeActor) TargetEffect {
			return dualAgilityEffect(targets[hit], float64(actor.Attack)*.85, CategoryPhysical, false)
		}, rng)
	case "job-83-entry-5":
		power := max(float64(a.Attack)*.85, float64(a.Agility)*1.5)
		return p.ValidateDamage(&child.DamageContext, dualAgilityEffect(child.shift(), power, CategoryPhysical, true), rng)
	}
	return ErrUnsupportedEffect
}

func (p *LifetimeState) admitDualAgilityWaves(c *DamageContext, waves int, rng random.Generator) error {
	for remaining := waves; remaining > 0; remaining-- {
		actor := p.actor(c.ActorID)
		if actor.HP <= 0 {
			return nil
		}
		// Each surviving actor alternative supplies its own power for the whole wave.
		paths := c.carriedRevivalPaths(actor)
		for i := 1; i < len(paths); i++ {
			alternate, context := p.callbackCopy(), *c
			*alternate.actor(c.ActorID) = paths[i].actor.Clone()
			if err := alternate.admitDualAgilityWaves(&context, remaining, rng); err != nil {
				return err
			}
		}
		e := dualAgilityEffect("", float64(actor.Agility)*1.5, CategoryPhysical, false)
		if err := p.validateRecovery(&c.EffectContext, e, rng); err != nil {
			return err
		}
		if err := p.admitAreaDamage(c, e, rng); err != nil {
			return err
		}
	}
	return nil
}
