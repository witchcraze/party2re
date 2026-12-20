package battle

import (
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

const npc404Phantom = "phantom"

// NPCJob404Variants are skill_404's tables without and with the phantom.
func NPCJob404Variants() [2][]CallbackEntry {
	return [2][]CallbackEntry{{
		{ID: "npc-job-404-shadow-call", Name: "shadow-call", RequiredSP: 5, MPCost: 10},
	}, {
		{ID: "npc-job-404-position-0", Name: "shadow-out", RequiredSP: 20, MPCost: 10},
		{ID: "npc-job-404-position-1", Name: "phantom-stalk", RequiredSP: 40, MPCost: 13},
		{ID: "npc-job-404-position-2", Name: "switch-trick", RequiredSP: 60, MPCost: 13},
		{ID: "npc-job-404-position-3", Name: "vein-force", RequiredSP: 60, MPCost: 25},
		{ID: "npc-job-404-position-4", Name: "illusion-pain", RequiredSP: 150, MPCost: 44},
	}}
}

// NPCJob404Variant selects the table: a phantom counts on either side and
// after its fall, until the save prunes it.
func NPCJob404Variant(s *LifetimeState, _ *CallbackContext) int {
	if s.rosterIdentity(npc404Phantom) != nil {
		return 1
	}
	return 0
}

// NPCJob404Definition binds skill_404. The roster carries the requester's held
// item, which the summoned stats read.
func NPCJob404Definition(id string, roster *RosterContext) CallbackDefinition {
	type body = func(s *LifetimeState, c *DamageContext, n *LifetimeActor, target string, rng random.Generator) error
	// Without the phantom a body of the second table does nothing.
	withPhantom := func(validate, apply body) CallbackDefinition {
		guard := func(run body) func(*LifetimeState, *DamageContext, string, random.Generator) error {
			return func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				n := s.rosterIdentity(npc404Phantom)
				if n == nil {
					return nil
				}
				return run(s, c, n, target, rng)
			}
		}
		return npcBody(guard(validate), guard(apply))
	}
	switch id {
	case "npc-job-404-shadow-call":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				if roster == nil {
					return ErrUnsupportedEffect
				}
				child := RosterContext{DamageContext: *c}
				if a := p.actor(target); a != nil {
					return p.validateHelper(&child, npcPhantomOf(a), rng)
				}
				for _, memberID := range p.appendMemberIDs(nil) {
					if err := p.validateHelper(&child, npcPhantomOf(p.actor(memberID)), rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				return s.callNPCPhantom(c, roster.RequesterItemID, target, rng)
			})
	case "npc-job-404-position-0":
		return withPhantom(
			func(*LifetimeState, *DamageContext, *LifetimeActor, string, random.Generator) error { return nil },
			func(s *LifetimeState, c *DamageContext, n *LifetimeActor, _ string, _ random.Generator) error {
				if n.HP > 0 {
					// Not a defeat: nobody is credited.
					n.HP = 0
					s.actor(c.ActorID).Temporary = TemporaryStrongDefense
					s.Narrate(Narration{Kind: NarrateVanished, Target: n.ID})
				}
				return nil
			})
	case "npc-job-404-position-1":
		hit := func(n *LifetimeActor, target string) TargetEffect {
			return dualAgilityEffect(target, float64(n.Attack)*1.5, CategoryUntyped, false)
		}
		return withPhantom(
			func(p *LifetimeState, c *DamageContext, n *LifetimeActor, target string, rng random.Generator) error {
				e := hit(n, target)
				return p.admitDamageHit(c, e, e.Payload.Number, rng)
			},
			func(s *LifetimeState, c *DamageContext, n *LifetimeActor, target string, rng random.Generator) error {
				_, err := s.ApplyDamage(c, hit(n, target), rng)
				return err
			})
	case "npc-job-404-position-2":
		return withPhantom(
			func(p *LifetimeState, c *DamageContext, _ *LifetimeActor, _ string, rng random.Generator) error {
				return p.validatePartyTarget(c.TargetContext, controlEffect(c.ActorID, 1, CategoryUntyped), rng)
			},
			func(s *LifetimeState, c *DamageContext, n *LifetimeActor, _ string, rng random.Generator) error {
				v := int(float64(n.Attack) * .3)
				n.Attack -= v
				s.Narrate(Narration{Kind: NarrateStatLowered, Target: n.ID, Stat: StatAttack, Amount: v})
				if _, err := s.ApplyHealing(&c.EffectContext, controlEffect(c.ActorID, float64(v*2), CategoryUntyped), rng); err != nil {
					return err
				}
				s.actor(c.ActorID).Temporary = TemporaryCover
				n.Temporary = TemporaryCovering
				return nil
			})
	case "npc-job-404-position-3":
		boost := func(apply func(*LifetimeState, *EffectContext, TargetEffect, random.Generator) error) body {
			return func(s *LifetimeState, c *DamageContext, n *LifetimeActor, _ string, rng random.Generator) error {
				a := s.actor(c.ActorID)
				lost := a.Attack / 2
				a.Attack -= lost
				s.Narrate(Narration{Kind: NarrateStatLowered, Target: a.ID, Stat: StatAttack, Amount: lost})
				if n.Attack >= 999 {
					s.Narrate(Narration{Kind: NarrateStatCapped, Target: n.ID})
					return nil
				}
				err := apply(s, &c.EffectContext, controlEffect(n.ID, .7, CategoryUntyped), rng)
				n.Attack = min(999, n.Attack)
				return err
			}
		}
		return withPhantom(
			boost(func(p *LifetimeState, c *EffectContext, e TargetEffect, rng random.Generator) error {
				return p.ValidateStatUp(c, e, StatAttack, rng)
			}),
			boost(func(s *LifetimeState, c *EffectContext, e TargetEffect, rng random.Generator) error {
				_, err := s.ApplyStatUp(c, e, StatAttack, rng)
				return err
			}))
	case "npc-job-404-position-4":
		return withPhantom(
			func(p *LifetimeState, c *DamageContext, n *LifetimeActor, _ string, rng random.Generator) error {
				return p.admitAreaDamage(c, dualAgilityEffect("", float64(n.Attack)*1.4, CategoryUntyped, true), rng)
			},
			func(s *LifetimeState, c *DamageContext, n *LifetimeActor, _ string, rng random.Generator) error {
				if _, err := s.ApplyAreaDamage(c, float64(n.Attack)*1.4, CategoryUntyped, true, rng); err != nil {
					return err
				}
				return s.healNPCVictims(c, rng)
			})
	}
	return CallbackDefinition{}
}

func npcPhantomOf(t *LifetimeActor) HelperPayload {
	return HelperPayload{Identity: npc404Phantom, Name: "ファントム", Jobs: t.Jobs, Stats: [5]float64{
		float64(t.MaxHP), float64(t.MaxMP), float64(t.BaseStats.Attack), float64(t.BaseStats.Defense), float64(t.BaseStats.Agility)}}
}

// callNPCPhantom copies any member, of either side and fallen or not. The
// source caps defense and agility by the caster's attack too.
func (s *LifetimeState) callNPCPhantom(c *DamageContext, heldItem, target string, rng random.Generator) error {
	if s.actor(target) == nil {
		target = s.randomMember(rng)
	}
	child := RosterContext{DamageContext: *c, RequesterItemID: heldItem}
	r, err := s.AddHelper(&child, npcPhantomOf(s.actor(target)), rng)
	if err != nil {
		return err
	}
	if !r.Applied {
		s.Narrate(Narration{Kind: NarratePhantomFailed, Target: target})
		return nil
	}
	c.TargetContext = child.TargetContext
	n, limit := s.actor(r.HelperID), s.actor(c.ActorID).BaseStats.Attack*2
	n.HP, n.MaxHP = min(500, n.HP), min(500, n.MaxHP)
	n.Attack, n.Defense, n.Agility = min(limit, n.Attack), min(limit, n.Defense), min(limit, n.Agility)
	n.BaseStats = BattleBaseStats{Attack: n.Attack, Defense: n.Defense, Agility: n.Agility}
	s.Narrate(Narration{Kind: NarratePhantomMade, Target: target})
	return nil
}

// healNPCVictims heals each living enemy as the source does, by recoloring it
// to the caster's side for its own heal: it stays outside both side arrays, and
// a cover on it looks for the caster's covering members.
func (s *LifetimeState) healNPCVictims(c *DamageContext, rng random.Generator) error {
	sides := c.TargetContext
	for i, id := range sides.EnemyIDs {
		t := s.actor(id)
		if t.HP <= 0 {
			continue
		}
		team := t.TeamID
		t.TeamID = s.actor(c.ActorID).TeamID
		c.EnemyIDs = slices.Delete(slices.Clone(sides.EnemyIDs), i, i+1)
		c.MemberOnlyIDs = append(slices.Clone(sides.MemberOnlyIDs), id)
		_, err := s.ApplyHealing(&c.EffectContext, controlEffect(id, float64(s.rosterIdentity(npc404Phantom).Attack)*.7, CategoryUntyped), rng)
		t.TeamID, c.TargetContext = team, sides
		if err != nil {
			return err
		}
	}
	return nil
}
