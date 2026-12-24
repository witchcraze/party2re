package battle

import "github.com/witchcraze/party2re/internal/core/random"

// NPCJob504Definition binds skill_504.
func NPCJob504Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-504-position-0":
		return npcBody(applyNPCPoisonShower)
	case "npc-job-504-position-1":
		return npcBody(applyNPCScatterNet)
	case "npc-job-504-position-2":
		return npcBody(applyNPCVirulentFog)
	case "npc-job-504-position-3":
		return npcBody(applyNPCDeathCurse)
	case "npc-job-504-position-4":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			for range 3 {
				if _, err := s.ApplyAreaDamage(c, 70+rng.Float64()*50, CategoryBreath, true, rng); err != nil {
					return err
				}
			}
			return nil
		})
	case "npc-job-504-position-5":
		return npcBody(applyNPCDemonWhip)
	}
	return CallbackDefinition{}
}

// npcAreaStatus is _st_ds with the bypass flag, sharing c's effect counters.
func (s *LifetimeState) npcAreaStatus(c *DamageContext, status StatusEffect, category CallbackCategory, chance float64, rng random.Generator) error {
	return withStatus(&c.EffectContext, c.Defeat, func(sc *StatusContext) error {
		_, err := s.ApplyAreaStatus(sc, controlSymbol("", string(status), category), chance, true, false, rng)
		return err
	})
}

var npcShowerStats = [...]BattleStat{StatAttack, StatDefense, StatAgility, StatHit}

// applyNPCPoisonShower weakens an afflicted opponent before each poisoning;
// neither stops once the caster falls.
func applyNPCPoisonShower(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	c.AdditionalEffect = true
	for range 5 {
		if _, err := s.ApplyAreaDamage(c, 40+rng.Float64()*40, CategoryBreath, true, rng); err != nil {
			return err
		}
		team := s.actor(c.ActorID).TeamID
		for _, id := range c.EnemyIDs {
			if t := s.actor(id); t.Status != "" && rng.Float64()*4 < 1 && t.TeamID != team {
				stat := npcShowerStats[int(rng.Float64()*float64(len(npcShowerStats)))]
				if _, err := s.ApplyStatDown(&c.EffectContext, controlEffect(id, .1, CategoryUntyped), stat, rng); err != nil {
					return err
				}
			}
		}
		if err := s.npcAreaStatus(c, StatusVirulentPoison, CategoryBreath, 25, rng); err != nil {
			return err
		}
	}
	return nil
}

// applyNPCScatterNet gives every member of the caster's side, fallen ones
// included, the counter its HP mod 3 picks; dance is never picked.
func applyNPCScatterNet(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	s.Narrate(Narration{Kind: NarrateNetScattered, Actor: c.ActorID})
	if err := withStatus(&c.EffectContext, c.Defeat, func(sc *StatusContext) error {
		_, err := s.ApplyCure(sc, controlSymbol(c.ActorID, string(s.actor(c.ActorID).Status), CategoryUntyped), rng)
		return err
	}); err != nil {
		return err
	}
	counters := [...]TemporaryEffect{TemporaryReflectAttack, TemporaryReflectMagic, TemporaryReflectBreath}
	for _, id := range c.PartyIDs {
		t := s.actor(id)
		t.Temporary = counters[t.HP%3]
	}
	for _, id := range c.EnemyIDs {
		if _, err := s.ApplyStatDown(&c.EffectContext, controlEffect(id, .4, CategoryUntyped), StatAgility, rng); err != nil {
			return err
		}
	}
	return s.npcAreaStatus(c, StatusDofuu, CategoryUntyped, 20, rng)
}

func npcPoisoned(t *LifetimeActor) bool {
	return t.Status == StatusPoison || t.Status == StatusDeadlyPoison || t.Status == StatusVirulentPoison
}

// npcFogReaches re-reads the caster's HP for each enemy, as the source does.
func npcFogReaches(s *LifetimeState, c *DamageContext, t *LifetimeActor) bool {
	a := s.actor(c.ActorID)
	return npcPoisoned(t) || float64(a.HP) <= float64(a.MaxHP)*.5
}

// npcFogKillable is the fog's own death guard; item161 does not refuse it.
func npcFogKillable(t *LifetimeActor) bool { return t.HP <= 999 && t.BaseStats.Defense <= 999 }

func (s *LifetimeState) applyNPCDefeat(c *DamageContext, id string, rng random.Generator) error {
	if c.Defeat == nil {
		return ErrUnsupportedEffect
	}
	s.Narrate(Narration{Kind: NarrateDied, Target: id})
	c.Defeat.TargetContext = c.TargetContext
	_, err := s.ApplyDefeat(c.Defeat, id, rng)
	return err
}

// applyNPCVirulentFog dissolves each enemy's temporary effect, so neither a
// guard nor a revival stands against its death or hit. A fallen enemy is
// defeated again, as the source does.
func applyNPCVirulentFog(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	for _, id := range c.EnemyIDs {
		t := s.actor(id)
		if t.Temporary != "" {
			s.Narrate(Narration{Kind: NarrateMelted, Target: id, Status: string(t.Temporary)})
		}
		t.Temporary = ""
		if !npcFogReaches(s, c, t) {
			continue
		}
		if rng.Float64()*4 < 1 && npcFogKillable(t) {
			if err := s.applyNPCDefeat(c, id, rng); err != nil {
				return err
			}
			continue
		}
		if _, err := s.ApplyDamage(c, dualAgilityEffect(id, float64(t.MaxHP)*.3, CategoryBreath, true), rng); err != nil {
			return err
		}
	}
	return s.npcAreaStatus(c, StatusVirulentPoison, CategoryBreath, 75, rng)
}

// applyNPCDeathCurse spares NPC-colored opponents. Neither a sealed caster, an
// immune target nor a fallen one escapes the virulent poison it writes.
func applyNPCDeathCurse(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	for _, id := range c.EnemyIDs {
		if s.actor(id).NPC || rng.Float64()*4 < 1 {
			s.Narrate(Narration{Kind: NarrateResisted, Target: id})
			continue
		}
		if rng.Float64()*8 < 1 {
			if err := s.applyNPCDefeat(c, id, rng); err != nil {
				return err
			}
			continue
		}
		if _, err := s.ApplyStatDown(&c.EffectContext, controlEffect(id, .3, CategoryMagic), StatHP, rng); err != nil {
			return err
		}
		s.actor(id).Status = StatusVirulentPoison
	}
	return nil
}

func npcWhipWounded(a *LifetimeActor) bool { return float64(a.HP) <= float64(a.MaxHP)*.5 }

// applyNPCDemonWhip weakens whoever a hit lands on and strengthens the
// caster; a miss ends the healthy lash but only skips that wounded one.
func applyNPCDemonWhip(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
	power, category, raise, hits, direct := 1.8, CategoryPhysical, .5, 1, false
	if npcWhipWounded(s.actor(c.ActorID)) {
		power, category, raise, hits, direct, target = .8, CategoryUntyped, .6, 2, true, ""
	}
	for range hits {
		r, err := s.ApplyDamage(c, dualAgilityEffect(target, float64(s.actor(c.ActorID).Attack)*power, CategoryPhysical, direct), rng)
		if err != nil || r.Amount <= 0 {
			if err != nil || hits == 1 {
				return err
			}
			continue
		}
		if _, err := s.ApplyStatDown(&c.EffectContext, controlEffect(r.TargetID, .5, category), StatDefense, rng); err != nil {
			return err
		}
		if _, err := s.ApplyStatUp(&c.EffectContext, controlEffect(c.ActorID, raise, category), StatAttack, rng); err != nil {
			return err
		}
	}
	return nil
}
