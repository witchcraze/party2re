package battle

import "github.com/witchcraze/party2re/internal/core/random"

// NPCJob98Definition binds intrinsic ordinary job98 bodies (_skill.cgi:7309–7408).
func NPCJob98Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-98-position-0", "npc-job-98-position-5":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, _ random.Generator) error {
				_, err := p.controlTargets(c, controlSymbol(target, "life-to-one", CategoryMagic), false)
				return err
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				pick, err := s.npcPick(c, controlSymbol(target, "life-to-one", CategoryMagic), rng)
				if err != nil || pick == "" {
					return err
				}
				t := s.actor(pick)
				if t.MaxHP > 999 || t.BaseStats.Defense > 999 {
					s.Narrate(Narration{Kind: NarrateResisted, Target: t.ID})
					return nil
				}
				t.HP = 1
				s.Narrate(Narration{Kind: NarrateLifeLost, Target: t.ID})
				return nil
			})
	case "npc-job-98-position-1":
		return npcDispelBody()
	case "npc-job-98-position-2":
		return npcBody(
			func(*LifetimeState, *DamageContext, string, random.Generator) error { return nil },
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				allowed, err := s.checkCategorySeal(s.actor(c.ActorID), CategoryMagic, rng)
				if err != nil || !allowed {
					return err
				}
				s.Narrate(Narration{Kind: NarrateRubyLight})
				for _, target := range c.PartyIDs {
					if t := s.actor(target); t.HP > 0 {
						t.Temporary = TemporaryReflectMagic
						s.Narrate(Narration{Kind: NarrateMagicWalled, Target: target})
					}
				}
				return nil
			})
	case "npc-job-98-position-3":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.ValidatePartyStat(&c.EffectContext, .5, CategoryMagic, StatDefense, false, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if _, err := s.ApplyPartyStat(&c.EffectContext, .5, CategoryMagic, StatDefense, false, rng); err != nil {
					return err
				}
				for _, target := range c.PartyIDs {
					if t := s.actor(target); t.HP > 0 {
						t.Temporary = TemporaryReduceMagic
						s.Narrate(Narration{Kind: NarrateMagicLight, Target: target})
					}
				}
				return nil
			})
	case "npc-job-98-position-4":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, _ random.Generator) error {
				_, err := p.gemTensionCeiling(&c.EffectContext, p.actor(c.ActorID), 2)
				return err
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				a := s.actor(c.ActorID)
				a.Temporary = TemporaryDouble
				for range 2 {
					if err := s.statTension(&c.EffectContext, a, false, rng); err != nil {
						return err
					}
				}
				return nil
			})
	case "npc-job-98-position-6":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if err := p.validateAreaDamage(c, dualAgilityEffect("", 200, CategoryMagic, true), rng); err != nil {
					return err
				}
				// Healing uses explicit party IDs, so even post-hit confusion/death has
				// no absent target or physical deflection branch requiring extra facts.
				for _, target := range c.PartyIDs {
					if err := p.validatePartyTarget(c.TargetContext, controlEffect(target, 200, CategoryMagic), rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if _, err := s.ApplyAreaDamage(c, 200, CategoryMagic, true, rng); err != nil {
					return err
				}
				_, err := s.ApplyPartyHealing(&c.EffectContext, 200, CategoryMagic, rng)
				return err
			})
	case "npc-job-98-position-7":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for _, target := range c.EnemyIDs {
					if err := p.admitDamageSequence(c, []TargetEffect{dualAgilityEffect(target, 100, CategoryBreath, true)}, rng); err != nil {
						return err
					}
					p.actor(target).Temporary = TemporaryDouble
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for _, target := range c.EnemyIDs {
					if _, err := s.ApplyDamage(c, dualAgilityEffect(target, 100, CategoryBreath, true), rng); err != nil {
						return err
					}
					s.Narrate(Narration{Kind: NarrateDoused, Target: target})
					s.actor(target).Temporary = TemporaryDouble
				}
				return nil
			})
	case "npc-job-98-position-8":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.validateAreaDamage(c, dualAgilityEffect("", 350, CategoryBreath, true), rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				_, err := s.ApplyAreaDamage(c, 350, CategoryBreath, true, rng)
				return err
			})
	case "npc-job-98-position-9":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.validateRepeatedActorDamage(c, 6, func(_ int, _ *LifetimeActor) TargetEffect {
					return dualAgilityEffect("", 250, CategoryMagic, true)
				}, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				hits := 4 + int(rng.Float64()*3)
				for range hits {
					if s.actor(c.ActorID).HP <= 0 {
						break
					}
					if _, err := s.ApplyDamage(c, dualAgilityEffect("", 250, CategoryMagic, true), rng); err != nil {
						return err
					}
				}
				return nil
			})
	case "npc-job-98-position-10":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.validateAreaDamage(c, dualAgilityEffect("", 400, CategoryMagic, true), rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				_, err := s.ApplyAreaDamage(c, 400, CategoryMagic, true, rng)
				return err
			})
	}
	return CallbackDefinition{}
}
