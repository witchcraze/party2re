package battle

import "github.com/witchcraze/party2re/internal/core/random"

// NPCJob444Definition binds skill_444.
func NPCJob444Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-444-position-0":
		return npcBody(applyNPCDystopia)
	case "npc-job-444-position-1":
		return npcBody(applyNPCCalamity)
	case "npc-job-444-position-2":
		return npcBody(applyNPCWaltz)
	case "npc-job-444-position-3":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			if _, err := s.ApplyStatUp(&c.EffectContext, controlEffect(c.ActorID, .5, CategoryUntyped), StatAttack, rng); err != nil {
				return err
			}
			if _, err := s.ApplyHealing(&c.EffectContext, controlEffect(c.ActorID, 1000, CategoryUntyped), rng); err != nil {
				return err
			}
			s.actor(c.ActorID).Temporary = TemporaryPhantom
			s.Narrate(Narration{Kind: NarrateFading, Actor: c.ActorID})
			return nil
		})
	case "npc-job-444-position-4":
		return npcBody(applyNPCExtinction)
	}
	return CallbackDefinition{}
}

func applyNPCDystopia(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	c.AdditionalEffect = true
	for _, id := range c.EnemyIDs {
		s.actor(id).Temporary = ""
	}
	if _, err := s.ApplyAreaDamage(c, float64(s.actor(c.ActorID).Attack)*.8, CategoryUntyped, true, rng); err != nil {
		return err
	}
	return withStatus(&c.EffectContext, c.Defeat, func(sc *StatusContext) error {
		if _, err := s.ApplyAreaStatus(sc, controlSymbol("", StatusDofuu, CategoryUntyped), 40, true, false, rng); err != nil {
			return err
		}
		death := controlSymbol("", "death", CategoryUntyped)
		if _, err := s.ApplyAreaStatus(sc, death, 4, false, true, rng); err != nil || len(c.PartyIDs) > 1 {
			return err
		}
		_, err := s.ApplyAreaStatus(sc, death, 40, false, true, rng)
		return err
	})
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

// applyNPCWaltz heals the caster by its own hits only: the source reads each
// phantom's heal from _damages, which returns no amount.
func applyNPCWaltz(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	for _, id := range npcPhantoms(s, c) {
		s.Narrate(Narration{Kind: NarrateShadowDance, Actor: c.ActorID})
		if _, err := s.ApplyAreaDamage(c, float64(s.actor(id).Attack)*1.4, CategoryUntyped, false, rng); err != nil {
			return err
		}
	}
	hits := len(c.EnemyIDs)
	if len(c.PartyIDs) <= 1 {
		hits *= 2
	}
	for range hits {
		r, err := s.ApplyDamage(c, dualAgilityEffect("", float64(s.actor(c.ActorID).Attack)*1.8, CategoryUntyped, false), rng)
		if err != nil {
			return err
		}
		if _, err := s.ApplyHealing(&c.EffectContext, controlEffect(c.ActorID, float64(r.Amount)*.6, CategoryUntyped), rng); err != nil {
			return err
		}
	}
	return nil
}

// applyNPCExtinction clears the party's statuses, resets each enemy but its
// tension and strikes with half the stats they lost; one's gain offsets no loss.
// The attack raise has no cap; only the damage has one.
func applyNPCExtinction(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	for _, id := range c.PartyIDs {
		s.actor(id).Status = ""
	}
	lost := 0
	for _, id := range c.EnemyIDs {
		before, after, err := s.resetNPCEnemy(c, id, rng)
		if err != nil {
			return err
		}
		lost += max(0, before-after)
	}
	s.Narrate(Narration{Kind: NarrateThoughtsCollapsed})
	s.Fields.CreateAnti(20)
	power := lost / 2
	if power <= 0 {
		return nil
	}
	s.actor(c.ActorID).Attack += power
	s.Narrate(Narration{Kind: NarrateStatUp, Target: c.ActorID, Stat: StatAttack, Amount: power})
	_, err := s.ApplyAreaDamage(c, float64(min(700, power)), CategoryUntyped, true, rng)
	return err
}
