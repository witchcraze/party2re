package battle

import (
	"math"

	"github.com/witchcraze/party2re/internal/core/random"
)

// NPCJob503Variants are skill_503's tables at full strength and at HP ≤ 75%
// of MaxHP; positions 0 and 2 switch body and name. Evidence:
// _skill.cgi:8441–8546.
func NPCJob503Variants() [2][]CallbackEntry {
	table := func(wounded bool) []CallbackEntry {
		suffix, cannon, volley := "", "double-cannon", "volley-fire"
		if wounded {
			suffix, cannon, volley = "-wounded", "ruthless-bombard", "punishment-fire"
		}
		return []CallbackEntry{
			{ID: "npc-job-503-position-0" + suffix, Name: cannon, RequiredSP: 10, MPCost: 36},
			{ID: "npc-job-503-position-1", Name: "cruel-ray", RequiredSP: 10, MPCost: 108},
			{ID: "npc-job-503-position-2" + suffix, Name: volley, RequiredSP: 10, MPCost: 67},
			{ID: "npc-job-503-position-3", Name: "wide-barrier", RequiredSP: 10, MPCost: 39},
			{ID: "npc-job-503-position-4", Name: "mirror-shot", RequiredSP: 100, MPCost: 39},
			{ID: "npc-job-503-position-5", Name: "sortie-order", RequiredSP: 100, MPCost: 34},
			{ID: "npc-job-503-position-6", Name: "sortie-order", RequiredSP: 100, MPCost: 34},
		}
	}
	return [2][]CallbackEntry{table(false), table(true)}
}

// NPCJob503Variant reads the caster's HP when the table is built, before NPC
// start-of-action cures and poison.
func NPCJob503Variant(s *LifetimeState, f *CallbackContext) int {
	if a := s.actor(f.ActorID); a != nil && float64(a.HP) <= float64(a.MaxHP)*.75 {
		return 1
	}
	return 0
}

// npc503Side is `$#partys + 1`, the caster's side in the response frame.
func npc503Side(c *DamageContext) float64 { return float64(len(c.PartyIDs)) }

// NPCJob503Definition binds skill_503. The roster carries the stage payloads
// that しゅつげきめいれい summons from.
func NPCJob503Definition(id string, roster *RosterContext) CallbackDefinition {
	switch id {
	case "npc-job-503-position-0":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for range 2 {
					if err := p.admitDamageHit(c, dualAgilityEffect("", 80, CategoryUntyped, true), 80+80*npc503Side(c), rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for range 2 {
					if _, err := s.ApplyDamage(c, dualAgilityEffect("", 80+rng.Float64()*80*npc503Side(c), CategoryUntyped, true), rng); err != nil {
						return err
					}
				}
				return nil
			})
	case "npc-job-503-position-0-wounded":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for range 2 {
					if err := p.admitAreaDamageBounds(c, dualAgilityEffect("", 120, CategoryUntyped, true), 120+100*npc503Side(c), rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for range 2 {
					if _, err := s.ApplyAreaDamage(c, 120+rng.Float64()*100*npc503Side(c), CategoryUntyped, true, rng); err != nil {
						return err
					}
				}
				return nil
			})
	case "npc-job-503-position-1":
		return npcBody(validateNPCCruelRay, applyNPCCruelRay)
	case "npc-job-503-position-2", "npc-job-503-position-2-wounded":
		power, reset := 1.4, false
		if id == "npc-job-503-position-2-wounded" {
			power, reset = 1.8, true
		}
		volley := func(a *LifetimeActor, c *DamageContext) TargetEffect {
			return dualAgilityEffect("", float64(a.Attack)*power*(1+npc503Side(c)*.1), CategoryPhysical, false)
		}
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.admitNPCVolley(c, func(s *LifetimeState) TargetEffect { return volley(s.actor(c.ActorID), c) }, reset, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for range int(3 + rng.Float64()*3) {
					r, err := s.ApplyDamage(c, volley(s.actor(c.ActorID), c), rng)
					if err != nil {
						return err
					}
					// A guarded, missed or powerless hit returns no member to reset.
					if !reset || !r.Returned || r.TargetID == "" {
						continue
					}
					if err := s.applyDamageReset(c, r.TargetID, rng); err != nil {
						return err
					}
					c.Cursor = c.Defeat.Cursor
				}
				return nil
			})
	case "npc-job-503-position-3":
		return npcBody(validateNPCWideBarrier, applyNPCWideBarrier)
	case "npc-job-503-position-4":
		return npcBody(validateNPCMirrorShot, applyNPCMirrorShot)
	case "npc-job-503-position-5", "npc-job-503-position-6":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, _ random.Generator) error {
				if roster == nil {
					return ErrUnsupportedEffect
				}
				child := *roster
				child.DamageContext = *c
				if err := p.validateEnemySummon(&child, id); err != nil {
					return err
				}
				return p.validateToolCursor(c.Cursor)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				child := *roster
				child.DamageContext = *c
				if _, err := s.summonEnemy(&child, id, rng); err != nil {
					return err
				}
				if rng.Float64()*3 < 1 {
					if _, err := s.summonEnemy(&child, id, rng); err != nil {
						return err
					}
				}
				c.TargetContext = child.TargetContext
				// The source writes an unset `$y`: the request's leaked cursor,
				// or no member when nothing set it (the empty-key record).
				if a := s.actor(c.ActorID); float64(a.HP) <= float64(a.MaxHP)*.5 {
					if t := s.actor(c.Cursor.ActorID); t != nil {
						t.Temporary = TemporaryOneHitDefense
					}
				}
				return nil
			})
	}
	return CallbackDefinition{}
}

// admitNPCVolley admits up to five hits. The punishing form resets each member
// a hit returns before the next hit: every reachable reset is checked, and the
// hits are admitted unreset and with every target reset at both draw extremes,
// which bound the mixed paths because each hit reads only its own target.
func (p *LifetimeState) admitNPCVolley(c *DamageContext, effect func(*LifetimeState) TargetEffect, reset bool, rng random.Generator) error {
	hits := func(q *LifetimeState, context DamageContext) error {
		for range 5 {
			if err := q.admitDamageHitWith(&context, func(s *LifetimeState) (TargetEffect, float64) {
				e := effect(s)
				return e, e.Payload.Number
			}, rng); err != nil {
				return err
			}
		}
		return nil
	}
	if !reset {
		return hits(p, *c)
	}
	if c.Defeat == nil {
		return ErrUnsupportedEffect
	}
	resetContext := c.Defeat.EquipmentResetContext
	resetContext.TargetContext = c.TargetContext
	// A hit returns an opponent or, on a fallen target, the caster; only a
	// confused caster can strike its own side.
	targets := append([]string{c.ActorID}, c.EnemyIDs...)
	if p.actor(c.ActorID).Status == StatusConfusion || p.npcItem195Reachable(c) {
		targets = append(targets, c.PartyIDs...)
	}
	for _, id := range targets {
		if err := p.ValidateEquipmentReset(&resetContext, id, rng); err != nil {
			return err
		}
	}
	if err := hits(new(p.callbackCopy()), *c); err != nil {
		return err
	}
	for _, boundary := range []resetBoundary{0, resetBoundary(math.Nextafter(1, 0))} {
		q := p.callbackCopy()
		for _, id := range targets {
			child := resetContext
			if err := q.ApplyEquipmentReset(&child, id, boundary); err != nil {
				return err
			}
		}
		if err := hits(&q, *c); err != nil {
			return err
		}
	}
	return nil
}

// npcItem195Reachable reports whether a hit can light item195, which may
// confuse the caster before a later hit.
func (p *LifetimeState) npcItem195Reachable(c *DamageContext) bool {
	if c.Item195Activated {
		return true
	}
	for _, id := range c.EnemyIDs {
		if hasItem(p.actor(id).ItemDefinitionIDs, "item-195") {
			return true
		}
	}
	return false
}

func validateNPCCruelRay(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	for _, id := range c.EnemyIDs {
		p.actor(id).Temporary = ""
	}
	if err := p.admitAreaDamageBounds(c, dualAgilityEffect("", 300, CategoryUntyped, true), 450, rng); err != nil {
		return err
	}
	_, err := p.gemTensionCeiling(&c.EffectContext, p.actor(c.ActorID), 1)
	return err
}

// applyNPCCruelRay dissolves each opponent's temporary effect without a line,
// then strikes, raises the caster's tension and takes recoil capped at 500.
func applyNPCCruelRay(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	for _, id := range c.EnemyIDs {
		s.actor(id).Temporary = ""
	}
	if _, err := s.ApplyAreaDamage(c, 300+rng.Float64()*150, CategoryUntyped, true, rng); err != nil {
		return err
	}
	a := s.actor(c.ActorID)
	if err := s.statTension(&c.EffectContext, a, false, rng); err != nil {
		return err
	}
	_, err := s.ApplyRecoil(&c.EffectContext, &c.End, min(float64(a.MaxHP)*.3, 500), rng)
	return err
}

var npc503Counters = [...]TemporaryEffect{TemporaryReflectAttack, TemporaryReflectMagic, TemporaryReflectBreath, TemporaryReflectDance}

func validateNPCWideBarrier(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	if err := p.ValidatePartyStat(&c.EffectContext, 1, CategoryUntyped, StatDefense, false, rng); err != nil {
		return err
	}
	heal := controlEffect("", 700, CategoryUntyped)
	if err := p.validateRecovery(&c.EffectContext, heal, rng); err != nil {
		return err
	}
	for _, id := range c.PartyIDs {
		heal.TargetID = id
		if err := p.validatePartyTarget(c.TargetContext, heal, rng); err != nil {
			return err
		}
	}
	return nil
}

// applyNPCWideBarrier braces every living member of the caster's side for two
// interceptions and gives each a random counter, dance included.
func applyNPCWideBarrier(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	if _, err := s.ApplyPartyStat(&c.EffectContext, 1, CategoryUntyped, StatDefense, false, rng); err != nil {
		return err
	}
	if _, err := s.ApplyPartyHealing(&c.EffectContext, 700, CategoryUntyped, rng); err != nil {
		return err
	}
	for _, id := range c.PartyIDs {
		t := s.actor(id)
		if t.HP <= 0 {
			continue
		}
		t.Extended, t.ExtendedTurns = ExtendedInterception, 2
		t.Temporary = npc503Counters[int(rng.Float64()*float64(len(npc503Counters)))]
		s.Narrate(Narration{Kind: NarrateInterception, Target: id})
	}
	return nil
}

func npcMirrorPick(target string) TargetEffect {
	return controlSymbol(target, "mirror", CategoryUntyped)
}

// npcMirrorHit is the area power the pick's attack sets.
func npcMirrorHit(s *LifetimeState, c *DamageContext, pick string) TargetEffect {
	return dualAgilityEffect("", float64(int(float64(s.actor(pick).Attack)*.75+50*npc503Side(c))), CategoryPhysical, true)
}

func validateNPCMirrorShot(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
	picks, err := p.controlTargets(c, npcMirrorPick(target), false)
	if err != nil {
		return err
	}
	for _, id := range picks {
		if id == "" {
			continue
		}
		state, context := p.callbackCopy(), *c
		if err := state.admitAreaDamage(&context, npcMirrorHit(&state, &context, id), rng); err != nil {
			return err
		}
	}
	return nil
}

// applyNPCMirrorShot turns its pick's attack on every opponent; an unresolved
// pick ends it.
func applyNPCMirrorShot(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
	pick, err := s.npcPick(c, npcMirrorPick(target), rng)
	if err != nil || pick == "" {
		return err
	}
	e := npcMirrorHit(s, c, pick)
	_, err = s.ApplyAreaDamage(c, e.Payload.Number, CategoryPhysical, true, rng)
	return err
}
