package battle

import "github.com/witchcraze/party2re/internal/core/random"

// NPCJob506Definition binds skill_506.
func NPCJob506Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-506-position-0":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			if _, err := s.ApplyAreaDamage(c, float64(s.actor(c.ActorID).Attack)*1.8, CategoryPhysical, false, rng); err != nil {
				return err
			}
			_, err := s.ApplyPartyStat(&c.EffectContext, .2, CategoryPhysical, StatDefense, true, rng)
			return err
		})
	case "npc-job-506-position-1":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			s.Narrate(Narration{Kind: NarrateDreadStance, Actor: c.ActorID})
			// The stance clears every member's temporary effect, its own side included.
			for _, memberID := range s.appendMemberIDs(nil) {
				s.actor(memberID).Temporary = ""
			}
			a := s.actor(c.ActorID)
			a.Hit = min(100, a.Hit+3)
			if _, err := s.ApplyPartyStat(&c.EffectContext, .15, CategoryUntyped, StatAttack, false, rng); err != nil {
				return err
			}
			_, err := s.ApplyPartyHealing(&c.EffectContext, float64(s.actor(c.ActorID).MaxHP)*.05, CategoryUntyped, rng)
			return err
		})
	}
	return CallbackDefinition{}
}

var npcJammingStats = [...]BattleStat{StatAttack, StatDefense, StatAgility, StatHit}

// NPCJob507Definition binds skill_507.
func NPCJob507Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-507-position-0":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			stat := npcJammingStats[int(rng.Float64()*float64(len(npcJammingStats)))]
			if _, err := s.ApplyPartyStat(&c.EffectContext, .2, CategoryUntyped, stat, true, rng); err != nil {
				return err
			}
			// Unguarded: no immunity, shield or existing status stops the seal.
			for _, target := range c.EnemyIDs {
				s.actor(target).Status = StatusMagicSeal
				s.Narrate(Narration{Kind: NarrateStatus, Target: target, Status: StatusMagicSeal})
			}
			return nil
		})
	case "npc-job-507-position-1":
		return npcAlly(func(s *LifetimeState, c *DamageContext, ally *LifetimeActor, rng random.Generator) error {
			if _, err := s.ApplyStatUp(&c.EffectContext, controlEffect(ally.ID, 1.5, CategoryUntyped), StatDefense, rng); err != nil {
				return err
			}
			// The shield goes to the pick, which the stat helper may have redirected from.
			s.record(ally.ID).Temporary = TemporaryOneHitDefense
			s.Narrate(Narration{Kind: NarrateShield, Target: ally.ID})
			return nil
		})
	case "npc-job-507-position-2":
		return npcArea(func(a *LifetimeActor) TargetEffect {
			return dualAgilityEffect("", float64(a.Defense)*.8, CategoryPhysical, true)
		})
	case "npc-job-507-position-3":
		return npcAlly(func(s *LifetimeState, c *DamageContext, ally *LifetimeActor, rng random.Generator) error {
			_, err := s.ApplyHealing(&c.EffectContext, controlEffect(ally.ID, float64(ally.MaxHP)*.1, CategoryUntyped), rng)
			return err
		})
	}
	return CallbackDefinition{}
}

// npcAlly is a body whose own ally check picks the member a second helper
// receives and resolves again.
func npcAlly(apply func(*LifetimeState, *DamageContext, *LifetimeActor, random.Generator) error) CallbackDefinition {
	return npcBody(func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
		r, err := s.ResolvePartyTarget(c.TargetContext, controlSymbol(target, "ally", CategoryUntyped), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		return apply(s, c, s.record(r.TargetID), rng)
	})
}
