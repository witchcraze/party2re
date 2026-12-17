package battle

import "github.com/witchcraze/party2re/internal/core/random"

// npcDispelBody binds the all-member, tension-preserving dispel (job35.1)
// shared by job97 position 2 and job98 position 1.
func npcDispelBody() CallbackDefinition {
	return npcBody(
		func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			var reset *EquipmentResetContext
			if c.Defeat != nil {
				r := c.Defeat.EquipmentResetContext
				r.TargetContext = c.TargetContext
				reset = &r
			}
			return withStatus(&c.EffectContext, nil, func(sc *StatusContext) error {
				return p.ValidateStatusEntry(sc, reset, "job-35-entry-1", "", rng)
			})
		},
		func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			if c.Defeat == nil {
				return ErrUnsupportedEffect
			}
			reset := c.Defeat.EquipmentResetContext
			reset.TargetContext, reset.Cursor = c.TargetContext, c.Cursor
			err := withStatus(&c.EffectContext, nil, func(sc *StatusContext) error {
				_, err := s.ApplyStatusEntry(sc, &reset, "job-35-entry-1", "", rng)
				return err
			})
			c.Cursor, c.Defeat.EquipmentResetContext = reset.Cursor, reset
			return err
		})
}

// NPCJob97Definition binds intrinsic ordinary job97 bodies (_skill.cgi:7215–7307).
func NPCJob97Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-97-position-0", "npc-job-97-position-1":
		width, maxHits, coefficient := 2, 4, .85
		if id == "npc-job-97-position-1" {
			width, maxHits, coefficient = 3, 5, .9
		}
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.validateRepeatedActorDamage(c, maxHits, func(_ int, actor *LifetimeActor) TargetEffect {
					return dualAgilityEffect("", float64(actor.Attack)*coefficient, CategoryPhysical, false)
				}, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				hits := 3 + int(rng.Float64()*float64(width))
				for range hits {
					a := s.actor(c.ActorID)
					if a.HP <= 0 {
						break
					}
					if _, err := s.ApplyDamage(c, dualAgilityEffect("", float64(a.Attack)*coefficient, CategoryPhysical, false), rng); err != nil {
						return err
					}
				}
				return nil
			})
	case "npc-job-97-position-2":
		return npcDispelBody()
	case "npc-job-97-position-3":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				a := p.actor(c.ActorID)
				a.Defense -= int(float64(a.Defense) * .5)
				return p.ValidateStatUp(&c.EffectContext, controlEffect(c.ActorID, 1, CategoryUntyped), StatAttack, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				a := s.actor(c.ActorID)
				lost := int(float64(a.Defense) * .5)
				a.Defense -= lost
				s.Narrate(Narration{Kind: NarrateStatLowered, Target: a.ID, Stat: StatDefense, Amount: lost})
				_, err := s.ApplyStatUp(&c.EffectContext, controlEffect(c.ActorID, 1, CategoryUntyped), StatAttack, rng)
				return err
			})
	case "npc-job-97-position-4":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.validateAreaDamage(c, dualAgilityEffect("", 300, CategoryPhysical, true), rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if _, err := s.ApplyAreaDamage(c, 300, CategoryPhysical, true, rng); err != nil {
					return err
				}
				s.actor(c.ActorID).Temporary = TemporaryDouble
				return nil
			})
	case "npc-job-97-position-5":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				return p.ValidateDamage(c, dualAgilityEffect(target, float64(p.actor(c.ActorID).Attack)*2.5, CategoryPhysical, false), rng)
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				r, err := s.ApplyDamage(c, dualAgilityEffect(target, float64(s.actor(c.ActorID).Attack)*2.5, CategoryPhysical, false), rng)
				if err != nil || r.Amount <= 0 {
					return err
				}
				_, err = s.ApplyRecoil(&c.EffectContext, &c.End, float64(r.Amount)*.2, rng)
				return err
			})
	case "npc-job-97-position-6":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, _ random.Generator) error {
				a := p.actor(c.ActorID)
				a.Temporary = TemporaryDouble
				_, err := p.gemTensionCeiling(&c.EffectContext, a, 2)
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
	case "npc-job-97-position-7":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.validateAreaDamage(c, dualAgilityEffect("", 400, CategoryBreath, true), rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				_, err := s.ApplyAreaDamage(c, 400, CategoryBreath, true, rng)
				return err
			})
	case "npc-job-97-position-8", "npc-job-97-position-10":
		power, chance, status := 250.0, 20.0, StatusParalyze
		if id == "npc-job-97-position-10" {
			power, chance, status = 260, 30, StatusSleep
		}
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				c.AdditionalEffect = true
				return p.validateAreaDamageStatus(c, power, status, chance, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				c.AdditionalEffect = true
				if _, err := s.ApplyAreaDamage(c, power, CategoryMagic, true, rng); err != nil {
					return err
				}
				return withStatus(&c.EffectContext, nil, func(sc *StatusContext) error {
					_, err := s.ApplyAreaStatus(sc, controlSymbol("", status, CategoryMagic), chance, false, false, rng)
					return err
				})
			})
	case "npc-job-97-position-9":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				targets, err := p.controlTargets(c, controlSymbol(target, "life-reduction", CategoryMagic), false)
				if err != nil {
					return err
				}
				for _, t := range targets {
					if t == "" {
						continue
					}
					actor := p.actor(t)
					if actor.MaxHP <= 999 && actor.BaseStats.Defense <= 999 {
						if err := p.ValidateStatDown(&c.EffectContext, controlEffect(t, .75, CategoryMagic), StatHP, rng); err != nil {
							return err
						}
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				pick, err := s.npcPick(c, controlSymbol(target, "life-reduction", CategoryMagic), rng)
				if err != nil || pick == "" {
					return err
				}
				t := s.actor(pick)
				if t.MaxHP > 999 || t.BaseStats.Defense > 999 {
					s.Narrate(Narration{Kind: NarrateResisted, Target: t.ID})
					return nil
				}
				if _, err := s.ApplyStatDown(&c.EffectContext, controlEffect(pick, .75, CategoryMagic), StatHP, rng); err != nil {
					return err
				}
				s.actor(pick).Status = StatusDeadlyPoison
				return nil
			})
	}
	return CallbackDefinition{}
}
