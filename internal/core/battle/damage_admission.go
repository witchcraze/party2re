package battle

import (
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

func (s *LifetimeState) startDamageAdmission(c *DamageContext, rng random.Generator) (LifetimeState, DamageContext, error) {
	if c == nil {
		return LifetimeState{}, DamageContext{}, ErrInvalidRequest
	}
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return LifetimeState{}, DamageContext{}, err
	}
	projected := *s
	projected.Actors = slices.Clone(s.Actors)
	return projected, *c, nil
}

// Admission follows helper invocation order on a private projection. Only
// defenses reachable in an earlier invocation can be consumed on a later one.
func (s *LifetimeState) validateDamageSequence(c *DamageContext, effects []TargetEffect, rng random.Generator) error {
	projected, context, err := s.startDamageAdmission(c, rng)
	if err != nil {
		return err
	}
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
	return projected.admitDamageHitWith(context, func(*LifetimeState) (TargetEffect, float64) {
		return e, upper
	}, rng)
}

func (projected *LifetimeState) admitDamageHitWith(context *DamageContext, effectOf func(*LifetimeState) (TargetEffect, float64), rng random.Generator) error {
	e, upper := effectOf(projected)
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
			alternate.Actors[i] = path.actor.Clone()
			altEffect, altUpper := effectOf(&alternate)
			next, err := alternate.projectCallbackDamage(context, context.Defeat, altEffect, altUpper, true, rng)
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

type damageSurvivalKey struct {
	dead                     bool
	attack, defense, agility int
	status                   string
	temporary                TemporaryEffect
	extended                 ExtendedEffect
	extendedTurns            int
	pharaohRevivals          int
	item193                  bool
	cursed                   bool
	item161                  bool
}

type damageSurvival struct {
	key   damageSurvivalKey
	actor LifetimeActor
}

func pharaohRevivals(mp, maxMP int, abilities []string) int {
	if !hasAbility(abilities, "pharaoh") {
		return 0
	}
	count := 0
	for float64(mp) > float64(maxMP)*.25 {
		if mp <= 1 {
			return -1
		}
		mp -= mp / 2
		count++
	}
	return count
}

func damageSurvivalKeyOf(b *LifetimeActor, spentOneHit bool) damageSurvivalKey {
	temp := b.Temporary
	if spentOneHit && temp == TemporaryOneHitDefense {
		temp = ""
	}
	turns := 0
	if b.Extended == ExtendedInterception {
		turns = b.ExtendedTurns
	}
	return damageSurvivalKey{
		dead:            b.HP <= 0,
		attack:          b.Attack,
		defense:         b.Defense,
		agility:         b.Agility,
		status:          b.Status,
		temporary:       temp,
		extended:        b.Extended,
		extendedTurns:   turns,
		pharaohRevivals: pharaohRevivals(b.MP, b.MaxMP, b.Abilities),
		item193:         hasItem(b.ItemDefinitionIDs, "item-193"),
		cursed:          hasAbility(b.Abilities, "cursed"),
		item161:         hasItem(b.ItemDefinitionIDs, "item-161") && b.Tension >= 8,
	}
}

func revivalLayers(a *LifetimeActor) int {
	layers := 0
	if a.Temporary == TemporaryRevival {
		layers++
	}
	switch p := pharaohRevivals(a.MP, a.MaxMP, a.Abilities); {
	case p < 0:
		layers += 1000
	default:
		layers += p
	}
	if (hasItem(a.ItemDefinitionIDs, "item-161") && a.Tension >= 8) || hasItem(a.ItemDefinitionIDs, "item-193") {
		layers++
	}
	if hasItem(a.ItemDefinitionIDs, "item-260") && !hasAbility(a.Abilities, "cursed") {
		layers++
	}
	return layers
}

func compareDamageSurvival(x, y damageSurvival) int {
	if x.key.dead != y.key.dead {
		if !x.key.dead {
			return -1
		}
		return 1
	}
	if xl, yl := revivalLayers(&x.actor), revivalLayers(&y.actor); xl != yl {
		return xl - yl
	}
	if (x.key.status == "") != (y.key.status == "") {
		if x.key.status == "" {
			return -1
		}
		return 1
	}
	if x.key.defense != y.key.defense {
		return x.key.defense - y.key.defense
	}
	return x.actor.HP - y.actor.HP
}

func (c *DamageContext) carriedRevivalPaths(a *LifetimeActor) []damageSurvival {
	paths := c.revivalPaths[a.ID]
	// An intervening effect can explicitly change carried stats, resources, or status.
	if len(paths) > 0 && a.HP == paths[0].actor.HP && a.MP == paths[0].actor.MP && a.MaxHP == paths[0].actor.MaxHP && a.MaxMP == paths[0].actor.MaxMP && a.Tension == paths[0].actor.Tension && damageSurvivalKeyOf(a, false) == paths[0].key {
		return paths
	}
	return nil
}

// carryDamage merges per-actor survival paths by non-HP state (defense,
// temporary, status, and remaining automatic-revival resources), keeping low
// HP/MP and high tension within each class so later hits evaluate post-reset
// stats and depleted revivals without combinatorial explosion.
func (p *LifetimeState) carryDamage(context *DamageContext, states []damageContinuation) {
	if len(states) == 0 {
		return
	}
	var revivalPaths map[string][]damageSurvival
	for i := range p.Actors {
		a := &p.Actors[i]
		tension, agility, alive, hasDead, spent := 0.0, 0, false, false, false
		for _, state := range states {
			if b := state.State.actor(a.ID); b != nil {
				if b.HP > 0 {
					alive = true
				} else if !hasDead {
					agility, hasDead = b.Agility, true
				} else {
					agility = max(agility, b.Agility)
				}
				tension = max(tension, b.Tension)
				spent = spent || b.Temporary != TemporaryOneHitDefense
			}
		}
		if !alive {
			a.HP, a.Tension = 0, tension
			if hasDead {
				a.Agility = agility
			}
			if (spent && a.Temporary == TemporaryOneHitDefense) || a.Temporary == TemporaryRevival {
				a.Temporary = ""
			}
			continue
		}
		var survival []damageSurvival
		keepDead := a.ID == context.carryFallenID && a.ID != context.ActorID
		for _, state := range states {
			b := state.State.actor(a.ID)
			if b == nil || (b.HP <= 0 && !keepDead) {
				continue
			}
			key := damageSurvivalKeyOf(b, spent)
			if j := slices.IndexFunc(survival, func(path damageSurvival) bool { return path.key == key }); j < 0 {
				cloned := b.Clone()
				if spent && cloned.Temporary == TemporaryOneHitDefense {
					cloned.Temporary = ""
				}
				survival = append(survival, damageSurvival{key: key, actor: cloned})
			} else if b.HP > 0 {
				survival[j].actor.HP = min(survival[j].actor.HP, b.HP)
				survival[j].actor.MP = min(survival[j].actor.MP, b.MP)
				survival[j].actor.Tension = max(survival[j].actor.Tension, b.Tension)
			}
		}
		slices.SortStableFunc(survival, compareDamageSurvival)
		p.Actors[i] = survival[0].actor.Clone()
		if len(survival) > 1 {
			if revivalPaths == nil {
				revivalPaths = make(map[string][]damageSurvival)
			}
			revivalPaths[a.ID] = survival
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

// validateRepeatedStateDamage re-evaluates each hit from the carried state
// (including revival alternatives) and stops once the actor falls.
func (s *LifetimeState) validateRepeatedStateDamage(c *DamageContext, hits int, effectOf func(int, *LifetimeState) TargetEffect, rng random.Generator) error {
	return s.validateStateDamageSequence(c, hits, func(hit int, state *LifetimeState) (TargetEffect, float64) {
		e := effectOf(hit, state)
		return e, e.Payload.Number
	}, rng)
}

// validateRepeatedActorDamage re-evaluates each hit from the carried actor
// state (including revival alternatives) and stops once the actor falls.
func (s *LifetimeState) validateRepeatedActorDamage(c *DamageContext, hits int, effectOf func(int, *LifetimeActor) TargetEffect, rng random.Generator) error {
	return s.validateRepeatedStateDamage(c, hits, func(hit int, state *LifetimeState) TargetEffect {
		return effectOf(hit, state.actor(c.ActorID))
	}, rng)
}

func (s *LifetimeState) validateStateDamageSequence(c *DamageContext, hits int, effectOf func(int, *LifetimeState) (TargetEffect, float64), rng random.Generator) error {
	projected, context, err := s.startDamageAdmission(c, rng)
	if err != nil {
		return err
	}
	for hit := range hits {
		if projected.actor(context.ActorID).HP <= 0 {
			return nil
		}
		if err := projected.admitDamageHitWith(&context, func(state *LifetimeState) (TargetEffect, float64) {
			return effectOf(hit, state)
		}, rng); err != nil {
			return err
		}
	}
	return nil
}

func (s *LifetimeState) validateAreaDamage(c *DamageContext, e TargetEffect, rng random.Generator) error {
	return s.validateAreaDamageBounds(c, e, e.Payload.Number, rng)
}

func (s *LifetimeState) validateAreaDamageBounds(c *DamageContext, e TargetEffect, upper float64, rng random.Generator) error {
	projected, context, err := s.startDamageAdmission(c, rng)
	if err != nil {
		return err
	}
	if err := s.validateRecovery(&c.EffectContext, e, rng); err != nil {
		return err
	}
	hi := e
	hi.Payload.Number = upper
	if upper < e.Payload.Number || s.validateRecovery(&c.EffectContext, hi, rng) != nil {
		return ErrUnsupportedEffect
	}
	return projected.admitAreaDamageBounds(&context, e, upper, rng)
}

// admitAreaDamage records one area helper's enemy hits in source order on the
// caller's projection, so repeated areas share consumed defenses and activation
// facts. The helper stops once the actor falls.
func (projected *LifetimeState) admitAreaDamage(context *DamageContext, e TargetEffect, rng random.Generator) error {
	return projected.admitAreaDamageBounds(context, e, e.Payload.Number, rng)
}

func (projected *LifetimeState) admitAreaDamageBounds(context *DamageContext, e TargetEffect, upper float64, rng random.Generator) error {
	decay := !projected.canPreserveAreaPowerBounds(context, e, upper)
	if projected.actor(context.ActorID).Extended == ExtendedAdditional && e.Category == CategoryMagic {
		upper *= 1.5
	}
	for _, hit := range projected.areaDamageEffectsWithDecay(context, e, decay) {
		if projected.actor(context.ActorID).HP <= 0 {
			return nil
		}
		if err := projected.admitDamageHit(context, hit, upper, rng); err != nil {
			return err
		}
		if decay {
			upper *= .85
		}
	}
	return nil
}

// areaDamageEffects records the area helper's entry facts on the projection
// and returns its per-enemy hits with the source's power decay.
func (projected *LifetimeState) areaDamageEffects(context *DamageContext, e TargetEffect) []TargetEffect {
	return projected.areaDamageEffectsWithDecay(context, e, !projected.canPreserveAreaPower(context, e))
}

func (projected *LifetimeState) areaDamageEffectsWithDecay(context *DamageContext, e TargetEffect, decay bool) []TargetEffect {
	a := projected.actor(context.ActorID)
	if a.categorySealed(e.Category) {
		a.Status = ""
	}
	power := e.Payload.Number
	if a.Extended == ExtendedAdditional && e.Category == CategoryMagic {
		power *= 1.5
	}
	context.AreaDamageCalls++
	if a.HP <= 0 {
		return nil
	}
	var effects []TargetEffect
	for _, id := range context.EnemyIDs {
		next := e
		next.TargetID, next.Payload.Number = id, power
		effects = append(effects, next)
		if decay {
			power *= .85
		}
	}
	return effects
}

func (s *LifetimeState) canPreserveAreaPower(c *DamageContext, e TargetEffect) bool {
	return s.canPreserveAreaPowerBounds(c, e, e.Payload.Number)
}

func (s *LifetimeState) canPreserveAreaPowerBounds(c *DamageContext, e TargetEffect, upper float64) bool {
	if !hasItem(s.actor(c.ActorID).ItemDefinitionIDs, "item-144") {
		return false
	}
	direct, _ := damageFlags(e)
	draw := func(mask int) func() float64 {
		return func() float64 { value := float64(mask&1) * .5; mask >>= 1; return value }
	}
	// Two optional weapon draws can cross 144's nonmonotone 300 threshold.
	for mask := range 4 {
		if s.modifyDamage(c, nil, e.Payload.Number, e.Category, direct, false, draw(mask)) <= 300 {
			return true
		}
		if upper > e.Payload.Number && c.AreaDamageCalls > 0 {
			noArea := *c
			noArea.AreaDamageCalls = 0
			if s.modifyDamage(&noArea, nil, e.Payload.Number, e.Category, direct, false, draw(mask)) <= 300 && s.modifyDamage(&noArea, nil, upper, e.Category, direct, false, draw(mask)) >= 300 {
				return true
			}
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
