package battle

import "github.com/witchcraze/party2re/internal/core/random"

// NPCJob504Definition binds skill_504. A death branch's continuation that
// changes a later enemy's outcome is admitted when it runs.
func NPCJob504Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-504-position-0":
		return npcBody(validateNPCPoisonShower, applyNPCPoisonShower)
	case "npc-job-504-position-1":
		return npcBody(validateNPCScatterNet, applyNPCScatterNet)
	case "npc-job-504-position-2":
		return npcBody(validateNPCVirulentFog, applyNPCVirulentFog)
	case "npc-job-504-position-3":
		return npcBody(validateNPCDeathCurse, applyNPCDeathCurse)
	case "npc-job-504-position-4":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for range 3 {
					if err := p.admitNPCRandomArea(c, 70, 120, rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for range 3 {
					if _, err := s.ApplyAreaDamage(c, 70+rng.Float64()*50, CategoryBreath, true, rng); err != nil {
						return err
					}
				}
				return nil
			})
	case "npc-job-504-position-5":
		return npcBody(validateNPCDemonWhip, applyNPCDemonWhip)
	}
	return CallbackDefinition{}
}

// admitNPCRandomArea admits one direct breath area of lower+rand(upper-lower).
func (p *LifetimeState) admitNPCRandomArea(c *DamageContext, lower, upper float64, rng random.Generator) error {
	return p.admitAreaDamageBounds(c, dualAgilityEffect("", lower, CategoryBreath, true), upper, rng)
}

// npcAreaStatus is _st_ds with the bypass flag, sharing c's effect counters.
func (s *LifetimeState) npcAreaStatus(c *DamageContext, status StatusEffect, category CallbackCategory, chance float64, rng random.Generator) error {
	child := StatusContext{EffectContext: c.EffectContext, Defeat: c.Defeat}
	_, err := s.ApplyAreaStatus(&child, controlSymbol("", status, category), chance, true, false, rng)
	c.EffectContext = child.EffectContext
	return err
}

func (p *LifetimeState) validateNPCAreaStatus(c *DamageContext, status StatusEffect, category CallbackCategory, chance float64, rng random.Generator) error {
	child := StatusContext{EffectContext: c.EffectContext, Defeat: c.Defeat}
	return p.ValidateAreaStatus(&child, controlSymbol("", status, category), chance, true, false, rng)
}

func (p *LifetimeState) validateNPCStatDowns(c *DamageContext, power float64, category CallbackCategory, rng random.Generator, stats ...BattleStat) error {
	for _, id := range c.EnemyIDs {
		for _, stat := range stats {
			if err := p.ValidateStatDown(&c.EffectContext, controlEffect(id, power, category), stat, rng); err != nil {
				return err
			}
		}
	}
	return nil
}

var npcShowerStats = [...]BattleStat{StatAttack, StatDefense, StatAgility, StatHit}

func validateNPCPoisonShower(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	c.AdditionalEffect = true
	if err := p.validateNPCStatDowns(c, .1, CategoryUntyped, rng, npcShowerStats[:]...); err != nil {
		return err
	}
	for range 5 {
		if err := p.admitNPCRandomArea(c, 40, 80, rng); err != nil {
			return err
		}
		if err := p.validateNPCAreaStatus(c, StatusVirulentPoison, CategoryBreath, 25, rng); err != nil {
			return err
		}
	}
	return nil
}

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

func npcNetCure(s *LifetimeState, c *DamageContext) TargetEffect {
	return controlSymbol(c.ActorID, s.actor(c.ActorID).Status, CategoryUntyped)
}

func validateNPCScatterNet(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	if err := p.validatePartyTarget(c.TargetContext, npcNetCure(p, c), rng); err != nil {
		return err
	}
	if err := p.validateNPCStatDowns(c, .4, CategoryUntyped, rng, StatAgility); err != nil {
		return err
	}
	return p.validateNPCAreaStatus(c, StatusDofuu, CategoryUntyped, 20, rng)
}

// applyNPCScatterNet gives every member of the caster's side, fallen ones
// included, the counter its HP mod 3 picks; dance is never picked.
func applyNPCScatterNet(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	s.Narrate(Narration{Kind: NarrateNetScattered, Actor: c.ActorID})
	cure := StatusContext{EffectContext: c.EffectContext, Defeat: c.Defeat}
	_, err := s.ApplyCure(&cure, npcNetCure(s, c), rng)
	c.EffectContext = cure.EffectContext
	if err != nil {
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

func npcFogHit(t *LifetimeActor) TargetEffect {
	return dualAgilityEffect(t.ID, float64(t.MaxHP)*.3, CategoryBreath, true)
}

// validateNPCDefeat admits a direct defeat of id, fallen or not, on a copy.
func (p *LifetimeState) validateNPCDefeat(c *DamageContext, id string, rng random.Generator) error {
	if c.Defeat == nil {
		return ErrUnsupportedEffect
	}
	state, defeat := p.callbackCopy(), *c.Defeat
	defeat.TargetContext = c.TargetContext
	return state.ValidateDefeat(&defeat, id, rng)
}

func (s *LifetimeState) applyNPCDefeat(c *DamageContext, id string, rng random.Generator) error {
	s.Narrate(Narration{Kind: NarrateDied, Target: id})
	c.Defeat.TargetContext = c.TargetContext
	_, err := s.ApplyDefeat(c.Defeat, id, rng)
	return err
}

// The death branch is checked on a copy; the projection carries the hit.
func validateNPCVirulentFog(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	for _, id := range c.EnemyIDs {
		t := p.actor(id)
		t.Temporary = ""
		if !npcFogReaches(p, c, t) {
			continue
		}
		if npcFogKillable(t) {
			if err := p.validateNPCDefeat(c, id, rng); err != nil {
				return err
			}
		}
		if err := p.admitDamageHit(c, npcFogHit(t), npcFogHit(t).Payload.Number, rng); err != nil {
			return err
		}
	}
	return p.validateNPCAreaStatus(c, StatusVirulentPoison, CategoryBreath, 75, rng)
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
		if _, err := s.ApplyDamage(c, npcFogHit(t), rng); err != nil {
			return err
		}
	}
	return s.npcAreaStatus(c, StatusVirulentPoison, CategoryBreath, 75, rng)
}

func validateNPCDeathCurse(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	for _, id := range c.EnemyIDs {
		if p.actor(id).NPC {
			continue
		}
		if err := p.validateNPCDefeat(c, id, rng); err != nil {
			return err
		}
		if err := p.ValidateStatDown(&c.EffectContext, controlEffect(id, .3, CategoryMagic), StatHP, rng); err != nil {
			return err
		}
	}
	return nil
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

// npcRaisedAttack bounds the caster's attack after one raise of power.
func (p *LifetimeState) npcRaisedAttack(c *DamageContext, power float64) int {
	a := p.actor(c.ActorID)
	e := controlEffect(a.ID, power, CategoryUntyped)
	if !p.statUpTailPossible(&c.EffectContext, e, StatAttack, false) {
		return a.Attack
	}
	v := p.finalEffectPower(&c.EffectContext, p.initialEffectPower(&c.EffectContext, e, ModifierStatUp))
	return min(int(a.statUpCap(a, StatAttack)), a.Attack+a.statUpAmount(a, CategoryUntyped, StatAttack, v))
}

func validateNPCDemonWhip(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
	if !npcWhipWounded(p.actor(c.ActorID)) {
		e := dualAgilityEffect(target, float64(p.actor(c.ActorID).Attack)*1.8, CategoryPhysical, false)
		if err := p.admitDamageHit(c, e, e.Payload.Number, rng); err != nil {
			return err
		}
		if err := p.validateNPCStatDowns(c, .5, CategoryPhysical, rng, StatDefense); err != nil {
			return err
		}
		return p.ValidateStatUp(&c.EffectContext, controlEffect(c.ActorID, .5, CategoryPhysical), StatAttack, rng)
	}
	lower := float64(p.actor(c.ActorID).Attack) * .8
	for i := range 2 {
		upper := lower
		if i > 0 {
			upper = float64(p.npcRaisedAttack(c, .6)) * .8
		}
		if err := p.admitDamageHit(c, dualAgilityEffect("", lower, CategoryPhysical, true), upper, rng); err != nil {
			return err
		}
		if err := p.validateNPCStatDowns(c, .5, CategoryUntyped, rng, StatDefense); err != nil {
			return err
		}
		if err := p.ValidateStatUp(&c.EffectContext, controlEffect(c.ActorID, .6, CategoryUntyped), StatAttack, rng); err != nil {
			return err
		}
	}
	return nil
}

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
