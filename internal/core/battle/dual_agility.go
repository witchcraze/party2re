package battle

import "github.com/witchcraze/party2re/internal/core/random"

// DualAgilityContext shares the existing damage/status owners and ordered
// operation facts. Arguments belong to this callback's invocation frame.
type DualAgilityContext struct {
	DamageContext
	Status *StatusContext
	Arguments
}

func dualAgilityEffect(target string, power float64, category CallbackCategory, direct bool) TargetEffect {
	e := TargetEffect{TargetID: target, Payload: CallbackPayload{Number: power}, Category: category}
	if direct {
		e.Arguments = []string{"1"}
	}
	return e
}

// applyDualAgilityInline runs the stances and returns their own fact.
func applyDualAgilityInline(s *LifetimeState, c *DualAgilityContext, id string) (Narration, bool) {
	switch id {
	case "job-83-entry-1":
		for _, member := range c.PartyIDs {
			a := s.actor(member)
			a.Hit = min(95, a.Hit+20)
		}
		return Narration{Kind: NarrateHitRestored, Actor: c.ActorID}, true
	case "job-83-entry-4":
		s.actor(c.ActorID).Temporary = TemporaryRage
		return Narration{Kind: NarrateFiredUp, Target: c.ActorID}, true
	}
	return Narration{}, false
}

// ApplyDualAgility executes intrinsic callbacks only. Ordinary listed costs and
// random/delegated MP restoration remain with the enclosing invocation owner.
func (s *LifetimeState) ApplyDualAgility(c *DualAgilityContext, id string, rng random.Generator) error {
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	if n, ok := applyDualAgilityInline(s, c, id); ok {
		s.Narrate(n)
		return nil
	}
	defer s.ownTargetResources(&c.EffectContext)()
	a := s.actor(c.ActorID)
	switch id {
	case "job-77-entry-0", "job-83-entry-0":
		target := c.shift()
		attack, agility, hit := a.Attack, a.Agility, a.Hit
		repeats := 1
		if id == "job-77-entry-0" {
			a.Attack = int(float64(a.Attack) * .75)
			c.ToolCategory = ToolCategoryContext{Source: "job77", SavedAttack: float64(attack)}
			repeats = 2
		} else {
			a.Agility *= 5
			a.Hit += 5
		}
		defer func() {
			a := s.actor(c.ActorID)
			if id == "job-77-entry-0" {
				a.Attack = attack
			} else {
				a.Agility, a.Hit = agility, hit
			}
		}()
		for range repeats { // No living guard between the two ordinary helpers.
			if _, err := s.applyNormalStrike(&c.DamageContext, target, rng); err != nil {
				return err
			}
		}
		return nil
	case "job-77-entry-1":
		target, err := s.ResolveEnemyTarget(c.TargetContext, TargetEffect{TargetID: c.shift(), Category: CategoryUntyped, Payload: CallbackPayload{Symbol: "tension"}}, rng)
		if err != nil {
			return err
		}
		c.targetResources(target)
		tension := 0.0
		if t := s.actor(target.TargetID); target.Resolved && t != nil {
			tension = t.Tension
		}
		id := ""
		if target.Resolved {
			id = target.TargetID
		}
		_, err = s.ApplyDamage(&c.DamageContext, dualAgilityEffect(id, float64(a.Attack)*(tension+1)/2, CategoryPhysical, false), rng)
		return err
	case "job-83-entry-2":
		return withStatusContext(&c.EffectContext, c.Status, func(sc *StatusContext) error {
			_, err := s.ApplyStatus(sc, TargetEffect{TargetID: c.shift(), Category: CategoryPhysical, Payload: CallbackPayload{Symbol: "death"}}, 19, false, true, rng)
			return err
		})
	}
	count := 1
	captured := ""
	switch id {
	case "job-77-entry-2":
		count = 2 + int(rng.Float64()*2)
	case "job-77-entry-3":
		count, captured = 2, c.shift()
	case "job-77-entry-4", "job-83-entry-3":
		count = 3
	case "job-77-entry-4-temporary":
		a.Temporary, count = "", 6
	case "job-83-entry-5":
	default:
		return ErrUnsupportedEffect
	}
	for range count {
		a = s.actor(c.ActorID)
		if id != "job-83-entry-5" && a.HP <= 0 {
			break
		}
		if id == "job-77-entry-2" {
			if _, err := s.ApplyAreaDamage(&c.DamageContext, float64(a.Agility)*1.5, CategoryPhysical, false, rng); err != nil {
				return err
			}
			continue
		}
		e := dualAgilityEffect("", float64(a.Attack), CategoryPhysical, false)
		switch id {
		case "job-77-entry-3":
			e.TargetID, e.Category = captured, CategoryUntyped
		case "job-77-entry-4-temporary":
			e.Payload.Number *= .55
			e.Arguments = []string{"1"}
		case "job-83-entry-3":
			e.TargetID, e.Payload.Number = c.shift(), e.Payload.Number*.85
		case "job-83-entry-5":
			e.TargetID = c.shift()
			e.Payload.Number = max(float64(a.Attack)*.85, float64(a.Agility)*1.5)
			e.Arguments = []string{"1"}
		}
		if _, err := s.ApplyDamage(&c.DamageContext, e, rng); err != nil {
			return err
		}
	}
	return nil
}
