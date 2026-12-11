package battle

import (
	"math"

	"github.com/witchcraze/party2re/internal/core/random"
)

// NPCJob444Definition binds skill_444.
func NPCJob444Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-444-position-0":
		return npcBody(validateNPCDystopia, applyNPCDystopia)
	case "npc-job-444-position-1":
		return npcBody(validateNPCCalamity, applyNPCCalamity)
	case "npc-job-444-position-2":
		return npcBody(validateNPCWaltz, applyNPCWaltz)
	case "npc-job-444-position-3":
		raise := func(c *DamageContext) TargetEffect { return controlEffect(c.ActorID, .5, CategoryUntyped) }
		heal := func(c *DamageContext) TargetEffect { return controlEffect(c.ActorID, 1000, CategoryUntyped) }
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if err := p.ValidateStatUp(&c.EffectContext, raise(c), StatAttack, rng); err != nil {
					return err
				}
				return p.validatePartyTarget(c.TargetContext, heal(c), rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if _, err := s.ApplyStatUp(&c.EffectContext, raise(c), StatAttack, rng); err != nil {
					return err
				}
				if _, err := s.ApplyHealing(&c.EffectContext, heal(c), rng); err != nil {
					return err
				}
				s.actor(c.ActorID).Temporary = TemporaryPhantom
				s.Narrate(Narration{Kind: NarrateFading, Actor: c.ActorID})
				return nil
			})
	case "npc-job-444-position-4":
		return npcBody(validateNPCExtinction, applyNPCExtinction)
	}
	return CallbackDefinition{}
}

func npcDystopiaHit(s *LifetimeState, c *DamageContext) TargetEffect {
	for _, id := range c.EnemyIDs {
		s.actor(id).Temporary = ""
	}
	return dualAgilityEffect("", float64(s.actor(c.ActorID).Attack)*.8, CategoryUntyped, true)
}

var (
	npcDystopiaBind  = controlSymbol("", StatusDofuu, CategoryUntyped)
	npcDystopiaDeath = controlSymbol("", "death", CategoryUntyped)
)

// The lone caster's second death pass is admitted when it runs.
func validateNPCDystopia(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	c.AdditionalEffect = true
	if err := p.admitAreaDamage(c, npcDystopiaHit(p, c), rng); err != nil {
		return err
	}
	status := StatusContext{EffectContext: c.EffectContext, Defeat: c.Defeat}
	if err := p.ValidateAreaStatus(&status, npcDystopiaBind, 40, true, false, rng); err != nil {
		return err
	}
	return p.ValidateAreaStatus(&status, npcDystopiaDeath, 4, false, true, rng)
}

func applyNPCDystopia(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	c.AdditionalEffect = true
	if _, err := s.ApplyAreaDamage(c, npcDystopiaHit(s, c).Payload.Number, CategoryUntyped, true, rng); err != nil {
		return err
	}
	status := StatusContext{EffectContext: c.EffectContext, Defeat: c.Defeat}
	defer func() { c.EffectContext = status.EffectContext }()
	if _, err := s.ApplyAreaStatus(&status, npcDystopiaBind, 40, true, false, rng); err != nil {
		return err
	}
	if _, err := s.ApplyAreaStatus(&status, npcDystopiaDeath, 4, false, true, rng); err != nil || len(c.PartyIDs) > 1 {
		return err
	}
	_, err := s.ApplyAreaStatus(&status, npcDystopiaDeath, 40, false, true, rng)
	return err
}

// validateNPCCalamity admits the second hit also against each member whose
// temporary effect the first one's mark may have replaced.
func validateNPCCalamity(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	if err := p.admitNPCCrossHit(c, CategoryUntyped, rng); err != nil || p.actor(c.ActorID).HP <= 0 {
		return err
	}
	for i := range p.Actors {
		if p.Actors[i].Temporary == "" {
			continue
		}
		state, context := p.callbackCopy(), *c
		state.Actors[i].Temporary = TemporaryDeathMark
		if err := state.admitNPCCrossHit(&context, CategoryUntyped, rng); err != nil {
			return err
		}
	}
	if err := p.admitNPCCrossHit(c, CategoryUntyped, rng); err != nil || p.actor(c.ActorID).HP <= 0 {
		return err
	}
	_, err := p.gemTensionCeiling(&c.EffectContext, p.actor(c.ActorID), 2)
	return err
}

// applyNPCCalamity marks each recipient, even one its hit felled. Two blocked
// hits count as the same recipient. Only the first recipient is ever cursed: the
// second curse's roll needs the same one again.
func applyNPCCalamity(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	struck, err := s.strikeNPCCross(c, CategoryUntyped, TemporaryDeathMark, rng)
	if err != nil || s.actor(c.ActorID).HP <= 0 {
		return err
	}
	rolls := 1
	if struck[0] == struck[1] {
		rolls = 2
	}
	for range rolls {
		if err := s.statTension(&c.EffectContext, s.actor(c.ActorID), false, rng); err != nil {
			return err
		}
	}
	for range rolls {
		if rng.Float64()*3 >= 1 {
			continue
		}
		if t := s.actor(struck[0]); t != nil {
			t.Status, t.Tension = StatusKinju, 1
		}
		// The source names a blocked first hit's empty recipient too.
		s.Narrate(Narration{Kind: NarrateStatusBecame, Target: struck[0], Status: StatusKinju})
	}
	return nil
}

func npcWaltzHit(a *LifetimeActor) TargetEffect {
	return dualAgilityEffect("", float64(a.Attack)*1.8, CategoryUntyped, false)
}

func npcWaltzHits(c *DamageContext) int {
	if len(c.PartyIDs) <= 1 {
		return len(c.EnemyIDs) * 2
	}
	return len(c.EnemyIDs)
}

func validateNPCWaltz(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	for _, id := range npcPhantoms(p, c) {
		if err := p.admitAreaDamage(c, dualAgilityEffect("", float64(p.actor(id).Attack)*1.4, CategoryUntyped, false), rng); err != nil {
			return err
		}
	}
	for range npcWaltzHits(c) {
		if err := p.admitDamageHitWith(c, func(state *LifetimeState) (TargetEffect, float64) {
			e := npcWaltzHit(state.actor(c.ActorID))
			return e, e.Payload.Number
		}, rng); err != nil {
			return err
		}
	}
	return p.validatePartyTarget(c.TargetContext, controlEffect(c.ActorID, 1, CategoryUntyped), rng)
}

// applyNPCWaltz heals the caster by its own hits only: the source reads each
// phantom's heal from _damages, which returns no amount.
func applyNPCWaltz(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	for _, id := range npcPhantoms(s, c) {
		s.Narrate(Narration{Kind: NarrateShadowDance, Actor: c.ActorID})
		if _, err := s.ApplyAreaDamage(c, float64(s.actor(id).Attack)*1.4, CategoryUntyped, false, rng); err != nil {
			return err
		}
	}
	for range npcWaltzHits(c) {
		r, err := s.ApplyDamage(c, npcWaltzHit(s.actor(c.ActorID)), rng)
		if err != nil {
			return err
		}
		if _, err := s.ApplyHealing(&c.EffectContext, controlEffect(c.ActorID, float64(r.Amount)*.6, CategoryUntyped), rng); err != nil {
			return err
		}
	}
	return nil
}

// npcExtinctionPower clears the party's statuses, resets each enemy but its
// tension and returns half the stats they lost; one's gain offsets no loss.
func npcExtinctionPower(s *LifetimeState, c *DamageContext, rng random.Generator) (int, error) {
	for _, id := range c.PartyIDs {
		s.actor(id).Status = ""
	}
	lost := 0
	for _, id := range c.EnemyIDs {
		before, after, err := s.resetNPCEnemy(c, id, rng)
		if err != nil {
			return 0, err
		}
		lost += max(0, before-after)
	}
	s.Narrate(Narration{Kind: NarrateThoughtsCollapsed})
	s.Fields.CreateAnti(20)
	return lost / 2, nil
}

func validateNPCExtinction(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
	if err := validateNPCZeroFake(p, c, target, rng); err != nil {
		return err
	}
	for _, draw := range []resetBoundary{0, resetBoundary(math.Nextafter(1, 0))} {
		state, context, defeat := p.callbackCopy(), *c, *c.Defeat
		context.Defeat = &defeat
		power, err := npcExtinctionPower(&state, &context, draw)
		if err != nil {
			return err
		}
		if power <= 0 {
			continue
		}
		if err := state.admitAreaDamage(&context, dualAgilityEffect("", float64(min(700, power)), CategoryUntyped, true), rng); err != nil {
			return err
		}
	}
	return nil
}

// applyNPCExtinction raises attack without a cap; only the damage has one.
func applyNPCExtinction(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	power, err := npcExtinctionPower(s, c, rng)
	if err != nil || power <= 0 {
		return err
	}
	s.actor(c.ActorID).Attack += power
	s.Narrate(Narration{Kind: NarrateStatUp, Target: c.ActorID, Stat: StatAttack, Amount: power})
	_, err = s.ApplyAreaDamage(c, float64(min(700, power)), CategoryUntyped, true, rng)
	return err
}
