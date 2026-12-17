package battle

import "github.com/witchcraze/party2re/internal/core/random"

// NPCStatusDefinition binds intrinsic job88/90–94 bodies (_skill.cgi:7043–7178).
func NPCStatusDefinition(id string) CallbackDefinition {
	statusBody := func(symbol string, category CallbackCategory, chance float64, area, death bool) CallbackDefinition {
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				return withStatus(&c.EffectContext, c.Defeat, func(sc *StatusContext) error {
					if area {
						return p.ValidateAreaStatus(sc, controlSymbol("", symbol, category), chance, false, death, rng)
					}
					return p.ValidateStatus(sc, controlSymbol(target, symbol, category), chance, false, death, rng)
				})
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				if area {
					target = ""
				}
				return s.npcStatus(c, controlSymbol(target, symbol, category), chance, area, death, rng)
			})
	}
	switch id {
	case "npc-job-88-position-0":
		return statusBody(StatusDofuu, CategoryPhysical, 60, true, false)
	case "npc-job-88-position-1":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				a := p.actor(c.ActorID)
				if a.Gear == nil {
					return ErrUnsupportedEffect
				}
				coefficient := 1.5
				if a.Gear.WeaponID != "" {
					coefficient = .8
				}
				return p.ValidateDamage(c, dualAgilityEffect(target, float64(a.Attack)*coefficient, CategoryPhysical, true), rng)
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				a := s.actor(c.ActorID)
				coefficient := 1.5
				if a.Gear.WeaponID != "" {
					coefficient = .8
				}
				_, err := s.ApplyDamage(c, dualAgilityEffect(target, float64(a.Attack)*coefficient, CategoryPhysical, true), rng)
				return err
			})
	case "npc-job-88-position-2":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				return p.validatePartyTarget(c.TargetContext, controlSymbol(target, "grooming", CategoryUntyped), rng)
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				r, err := s.ResolvePartyTarget(c.TargetContext, controlSymbol(target, "grooming", CategoryUntyped), rng)
				if err == nil {
					c.targetResources(r)
				}
				return err // The source reads the resolved weapon but writes nothing.
			})
	case "npc-job-88-position-3":
		return npcBody(
			func(*LifetimeState, *DamageContext, string, random.Generator) error { return nil },
			func(*LifetimeState, *DamageContext, string, random.Generator) error {
				return nil // Only unused locals are computed by the original body.
			})
	case "npc-job-90-position-0", "npc-job-90-position-1", "npc-job-91-position-0", "npc-job-91-position-1", "npc-job-92-position-1":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				power, category, direct, symbol, chance := npcStatusStrike(id, p.actor(c.ActorID).Attack)
				c.AdditionalEffect = true
				return p.validateNPCStatusStrike(c, dualAgilityEffect(target, power, category, direct), symbol, chance, rng)
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				power, category, direct, status, chance := npcStatusStrike(id, s.actor(c.ActorID).Attack)
				c.AdditionalEffect = true
				hit, err := s.ApplyDamage(c, dualAgilityEffect(target, power, category, direct), rng)
				if err != nil || !hit.Returned || hit.TargetID == "" || s.actor(hit.TargetID).HP <= 0 {
					return err
				}
				return s.npcStatus(c, controlSymbol(hit.TargetID, status, category), chance, false, false, rng)
			})
	case "npc-job-90-position-2":
		return statusBody(StatusDeadlyPoison, CategoryBreath, 60, true, false)
	case "npc-job-91-position-2":
		return statusBody(StatusParalyze, CategoryBreath, 35, true, false)
	case "npc-job-92-position-0":
		return statusBody(StatusSleep, CategoryMagic, 65, false, false)
	case "npc-job-92-position-2":
		return statusBody(StatusSleep, CategoryBreath, 35, true, false)
	case "npc-job-93-position-0":
		return statusBody("death", CategoryMagic, 20, false, true)
	case "npc-job-93-position-1":
		return statusBody("death", CategoryMagic, 20, true, true)
	case "npc-job-93-position-2":
		return statusBody("death", CategoryDance, 17, true, true)
	case "npc-job-93-position-3":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				targets, err := p.controlTargets(c, controlSymbol(target, "life-reduction", CategoryMagic), false)
				if err != nil {
					return err
				}
				for _, t := range targets {
					if t != "" && p.actor(t).MaxHP <= 999 && p.actor(t).BaseStats.Defense <= 999 {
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
				switch {
				case t.MaxHP > 999 || t.BaseStats.Defense > 999:
					s.Narrate(Narration{Kind: NarrateResisted, Target: t.ID})
				case rng.Float64() < .5:
					if _, err := s.ApplyStatDown(&c.EffectContext, controlEffect(pick, .75, CategoryMagic), StatHP, rng); err != nil {
						return err
					}
					s.actor(pick).Status = StatusDeadlyPoison
				default:
					s.Narrate(Narration{Kind: NarrateDodged, Target: t.ID})
				}
				return nil
			})
	case "npc-job-94-position-0":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if c.Defeat == nil {
					return ErrUnsupportedEffect
				}
				e := controlSymbol("", "death", CategoryUntyped)
				var states []LifetimeState
				err := withStatus(&c.EffectContext, c.Defeat, func(sc *StatusContext) error {
					var err error
					states, err = p.projectAreaDeath(sc, e, 60, false, true, rng)
					return err
				})
				if err != nil {
					return err
				}
				defeat := *c.Defeat
				defeat.TargetContext = c.TargetContext
				for _, state := range states {
					if err := state.ValidateDefeat(&defeat, c.ActorID, rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				s.Narrate(Narration{Kind: NarrateSelfDestruct, Actor: c.ActorID})
				if err := s.npcStatus(c, controlSymbol("", "death", CategoryUntyped), 60, true, true, rng); err != nil {
					return err
				}
				// Defeat sees the living actor so automatic revival may prevent sacrifice.
				c.Defeat.TargetContext = c.TargetContext
				if _, err := s.ApplyDefeat(c.Defeat, c.ActorID, rng); err != nil {
					return err
				}
				s.actor(c.ActorID).MP = 1
				return nil
			})
	case "npc-job-94-position-1":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				a := p.actor(c.ActorID)
				a.Status = StatusSleep
				e := controlEffect(c.ActorID, float64(a.MaxHP)*.5, CategoryUntyped)
				if err := p.validateRecovery(&c.EffectContext, e, rng); err != nil {
					return err
				}
				return p.validatePartyTarget(c.TargetContext, e, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				a := s.actor(c.ActorID)
				a.Status = StatusSleep
				s.Narrate(Narration{Kind: NarrateFellAsleep, Actor: a.ID})
				_, err := s.ApplyHealing(&c.EffectContext, controlEffect(c.ActorID, float64(a.MaxHP)*.5, CategoryUntyped), rng)
				return err
			})
	}
	return CallbackDefinition{}
}

func npcStatusStrike(id string, attack int) (float64, CallbackCategory, bool, string, float64) {
	switch id {
	case "npc-job-90-position-0":
		return float64(attack) * 1.1, CategoryPhysical, false, StatusDeadlyPoison, 70
	case "npc-job-90-position-1":
		return 25, CategoryMagic, true, StatusDeadlyPoison, 80
	case "npc-job-91-position-0":
		return float64(attack) * 1.2, CategoryPhysical, false, StatusParalyze, 30
	case "npc-job-91-position-1":
		return float64(attack) * .8, CategoryPhysical, false, StatusParalyze, 40
	default:
		return float64(attack) * .8, CategoryPhysical, false, StatusSleep, 55
	}
}

func (s *LifetimeState) npcStatus(c *DamageContext, e TargetEffect, chance float64, area, death bool, rng random.Generator) error {
	return withStatus(&c.EffectContext, c.Defeat, func(sc *StatusContext) error {
		if area {
			_, err := s.ApplyAreaStatus(sc, e, chance, false, death, rng)
			return err
		}
		_, err := s.ApplyStatus(sc, e, chance, false, death, rng)
		return err
	})
}

func (s *LifetimeState) validateNPCStatusStrike(c *DamageContext, e TargetEffect, symbol string, chance float64, rng random.Generator) error {
	if err := s.ValidateDamage(c, e, rng); err != nil {
		return err
	}
	converted, _, err := s.actor(c.ActorID).ConvertEnemyCategory(c.TargetContext, e)
	if err != nil {
		return err
	}
	if len(c.EnemyIDs) == 0 {
		return nil
	}
	for _, candidate := range s.damageCandidates(c, converted) {
		p, child := s.callbackCopy(), *c
		a, t := p.actor(c.ActorID), p.actor(candidate.TargetID)
		if t.HP <= 0 {
			t = a
		}
		if candidate.Payload.Number == 0 || t.Temporary == TemporaryOneHitDefense || !damageHasPower(a, t, candidate) {
			continue
		}
		// A returned living hit can cross current-HP immunity. Keep the original
		// MaxHP/baseDF for NPC immunity and the returned recipient for the next helper.
		t.HP = 1
		if a.categorySealed(converted.Category) {
			a.Status = ""
		}
		child.DamageCalls++
		child.Item185Activated = child.Item185Activated || hasItem(t.ItemDefinitionIDs, "item-185")
		child.Item195Activated = child.Item195Activated || hasItem(t.ItemDefinitionIDs, "item-195")
		if err := withStatus(&child.EffectContext, nil, func(sc *StatusContext) error {
			return p.ValidateStatus(sc, controlSymbol(t.ID, symbol, e.Category), chance, false, false, rng)
		}); err != nil {
			return err
		}
	}
	return nil
}
