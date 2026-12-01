package battle

import (
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

// Admission follows helper invocation order on a private projection. Only
// defenses reachable in an earlier invocation can be consumed on a later one.
func (s *LifetimeState) validateDamageSequence(c *DamageContext, effects []TargetEffect, rng random.Generator) error {
	if c == nil {
		return ErrInvalidRequest
	}
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	projected := *s
	projected.Actors = slices.Clone(s.Actors)
	context := *c
	return projected.admitDamageSequence(&context, effects, rng)
}

// The caller owns this private projection, allowing alternating actors to share
// consumed defenses and activation facts without changing the submitted state.
func (projected *LifetimeState) admitDamageSequence(context *DamageContext, effects []TargetEffect, rng random.Generator) error {
	for _, e := range effects {
		if err := projected.admitDamageHit(context, e, e.Payload.Number, rng); err != nil {
			return err
		}
	}
	return nil
}

// admitDamageHit checks the hit's defeat/reset descendants with the shared
// projection and carries per-actor bounds forward. e carries the lowest raw
// power and upper its ceiling.
func (projected *LifetimeState) admitDamageHit(context *DamageContext, e TargetEffect, upper float64, rng random.Generator) error {
	states, err := projected.projectCallbackDamage(context, context.Defeat, e, upper, true, rng)
	if err != nil {
		return err
	}
	for i := range projected.Actors {
		paths := context.carriedRevivalPaths(&projected.Actors[i])
		if len(paths) == 0 {
			continue
		}
		alternate := *projected
		alternate.Actors = slices.Clone(projected.Actors)
		for _, path := range paths[1:] {
			alternate.Actors[i].HP, alternate.Actors[i].Temporary = path.hp, path.temporary
			next, err := alternate.projectCallbackDamage(context, context.Defeat, e, upper, true, rng)
			if err != nil {
				return err
			}
			states = append(states, next...)
		}
	}
	a := projected.actor(context.ActorID)
	converted, _, err := a.ConvertEnemyCategory(context.TargetContext, e)
	if err != nil {
		return err
	}
	var blocked []string
	activate := false
	for _, candidate := range projected.damageCandidates(context, converted) {
		if candidate.Payload.Number == 0 {
			continue
		}
		t := projected.actor(candidate.TargetID)
		if t.HP <= 0 {
			t = a
		}
		if t.Temporary == TemporaryOneHitDefense {
			blocked = append(blocked, t.ID)
			continue
		}
		if damageHasPower(a, t, candidate) && hasItem(t.ItemDefinitionIDs, "item-195") {
			activate = true
		}
	}
	// Candidate alternatives belong to one invocation, not repeated hits.
	for _, id := range blocked {
		projected.actor(id).Temporary = ""
	}
	if len(context.EnemyIDs) > 0 && a.categorySealed(converted.Category) {
		a.Status = ""
	}
	context.Item195Activated = context.Item195Activated || activate
	projected.carryDamage(context, states)
	return nil
}

type damageSurvival struct {
	hp        int
	temporary TemporaryEffect
}

func (c *DamageContext) carriedRevivalPaths(a *LifetimeActor) []damageSurvival {
	paths := c.revivalPaths[a.ID]
	// An intervening effect can explicitly change HP or clear the temporary.
	if len(paths) > 0 && paths[0] == (damageSurvival{a.HP, a.Temporary}) {
		return paths
	}
	return nil
}

// carryDamage keeps low surviving HP, high tension and helper count, spent
// one-hit defenses, and item185 activation guaranteed by every branch.
// Revival HP stays paired with its temporary effect. Later hits check each
// actor's alternatives independently against the other actors' carried facts.
func (p *LifetimeState) carryDamage(context *DamageContext, states []damageContinuation) {
	if len(states) == 0 {
		return
	}
	var revivalPaths map[string][]damageSurvival
	for i := range p.Actors {
		a := &p.Actors[i]
		trackRevival := a.Temporary == TemporaryRevival || len(context.carriedRevivalPaths(a)) > 0
		var survival []damageSurvival
		low, tension, alive, spent := a.HP, 0.0, false, false
		for _, state := range states {
			if b := state.State.actor(a.ID); b != nil {
				if b.HP > 0 {
					alive, low = true, min(low, b.HP)
					if trackRevival {
						j := slices.IndexFunc(survival, func(path damageSurvival) bool { return path.temporary == b.Temporary })
						if j < 0 {
							survival = append(survival, damageSurvival{b.HP, b.Temporary})
						} else {
							survival[j].hp = min(survival[j].hp, b.HP)
						}
					}
				}
				tension = max(tension, b.Tension)
				spent = spent || b.Temporary != TemporaryOneHitDefense
			}
		}
		if !alive {
			low = 0
		}
		a.HP, a.Tension = low, tension
		if spent && a.Temporary == TemporaryOneHitDefense {
			a.Temporary = ""
		}
		if len(survival) > 0 {
			// Use a spent path as the default for nested defeat continuations.
			if j := slices.IndexFunc(survival, func(path damageSurvival) bool { return path.temporary != TemporaryRevival }); j >= 0 {
				survival[0], survival[j] = survival[j], survival[0]
			}
			a.HP, a.Temporary = survival[0].hp, survival[0].temporary
			if len(survival) > 1 {
				if revivalPaths == nil {
					revivalPaths = make(map[string][]damageSurvival)
				}
				revivalPaths[a.ID] = survival
			}
		} else if trackRevival {
			a.Temporary = ""
		}
	}
	context.revivalPaths = revivalPaths
	item185 := true
	for _, state := range states {
		context.DamageCalls = max(context.DamageCalls, state.Context.DamageCalls)
		context.Item195Activated = context.Item195Activated || state.Context.Item195Activated
		item185 = item185 && state.Context.Item185Activated
	}
	context.Item185Activated = context.Item185Activated || item185
}

func (s *LifetimeState) validateRepeatedDamage(c *DamageContext, e TargetEffect, hits int, rng random.Generator) error {
	effects := make([]TargetEffect, hits)
	for i := range effects {
		effects[i] = e
	}
	return s.validateDamageSequence(c, effects, rng)
}

func (s *LifetimeState) validateAreaDamage(c *DamageContext, e TargetEffect, rng random.Generator) error {
	if c == nil {
		return ErrInvalidRequest
	}
	if err := s.validateRecovery(&c.EffectContext, e, rng); err != nil {
		return err
	}
	projected := *s
	projected.Actors = slices.Clone(s.Actors)
	context := *c
	if err := projected.validateTargetContext(context.TargetContext, rng); err != nil {
		return err
	}
	return projected.admitAreaDamage(&context, e, rng)
}

// admitAreaDamage records one area helper's enemy hits in source order on the
// caller's projection, so repeated areas share consumed defenses and activation
// facts. The helper stops once the actor falls.
func (projected *LifetimeState) admitAreaDamage(context *DamageContext, e TargetEffect, rng random.Generator) error {
	for _, hit := range projected.areaDamageEffects(context, e) {
		if projected.actor(context.ActorID).HP <= 0 {
			return nil
		}
		if err := projected.admitDamageHit(context, hit, hit.Payload.Number, rng); err != nil {
			return err
		}
	}
	return nil
}

// areaDamageEffects records the area helper's entry facts on the projection
// and returns its per-enemy hits with the source's power decay.
func (projected *LifetimeState) areaDamageEffects(context *DamageContext, e TargetEffect) []TargetEffect {
	a := projected.actor(context.ActorID)
	if a.categorySealed(e.Category) {
		a.Status = ""
	}
	decay := !projected.canPreserveAreaPower(context, e)
	power := e.Payload.Number
	if a.Extended == ExtendedAdditional && e.Category == CategoryMagic {
		power *= 1.5
	}
	context.AreaDamageCalls++
	var effects []TargetEffect
	if a.HP > 0 {
		for _, id := range context.EnemyIDs {
			next := e
			next.TargetID, next.Payload.Number = id, power
			effects = append(effects, next)
			if decay {
				power *= .85
			}
		}
	}
	return effects
}

func (s *LifetimeState) canPreserveAreaPower(c *DamageContext, e TargetEffect) bool {
	if !hasItem(s.actor(c.ActorID).ItemDefinitionIDs, "item-144") {
		return false
	}
	direct, _ := damageFlags(e)
	// Two optional weapon draws can cross144's nonmonotone300 threshold.
	for mask := 0; mask < 4; mask++ {
		bits := mask
		draw := func() float64 { value := float64(bits&1) * .5; bits >>= 1; return value }
		if s.modifyDamage(c, nil, e.Payload.Number, e.Category, direct, false, draw) <= 300 {
			return true
		}
	}
	return false
}

// Damage candidates use the enemy helper's predicates, then the same one-pass
// temporary continuations as ally effects. No selection/cure draw is consumed.
func (s *LifetimeState) damageCandidates(c *DamageContext, e TargetEffect) []TargetEffect {
	return s.damageCandidatesAfter(c, e, nil)
}

func (s *LifetimeState) damageInitialTargetIDs(c *DamageContext, e TargetEffect) []string {
	a := s.actor(c.ActorID)
	var ids []string
	if a.Status != StatusConfusion {
		if target := s.actor(e.TargetID); target != nil && target.TeamID != a.TeamID {
			if s.actor(e.TargetID).HP > 0 {
				ids = append(ids, e.TargetID)
			}
		} else {
			for _, id := range c.EnemyIDs {
				if s.actor(id).HP > 0 {
					ids = append(ids, id)
				}
			}
		}
	}
	if a.Status == StatusConfusion || (c.Item195Activated && a.Status == "") {
		if e.TargetID == a.ID && !s.SpecialBossField {
			ids = append(ids, a.ID)
		} else {
			for _, member := range s.Actors {
				ids = append(ids, member.ID)
			}
		}
	}
	return ids
}

func (s *LifetimeState) damageCandidatesAfter(c *DamageContext, e TargetEffect, mayReplace map[string]float64) []TargetEffect {
	ids := s.damageInitialTargetIDs(c, e)
	var candidates []TargetEffect
	a := s.actor(c.ActorID)
	if a.Temporary == TemporaryPhantom {
		for _, id := range ids {
			candidate := e
			candidate.TargetID = id
			candidates = append(candidates, candidate)
		}
	} else {
		candidates = s.temporaryTargetCandidates(c.TargetContext, e, ids, mayReplace)
	}
	return s.phantomTargetCandidates(c.TargetContext, candidates)
}

func (s *LifetimeState) phantomTargetCandidates(c TargetContext, candidates []TargetEffect) []TargetEffect {
	if s.Fields.Current() == "phantom" && c.PhantomTargetID != "" && len(c.PhantomEnemyIDs) > 0 {
		var redirected []TargetEffect
		for _, candidate := range candidates {
			if candidate.TargetID == c.PhantomTargetID {
				for _, id := range c.PhantomEnemyIDs {
					next := candidate
					next.TargetID = id
					redirected = append(redirected, next)
				}
			} else {
				redirected = append(redirected, candidate)
			}
		}
		candidates = redirected
	}
	return candidates
}
