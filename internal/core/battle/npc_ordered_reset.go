package battle

import (
	"math"
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

func (s *LifetimeState) npcOrderedReset(c *DamageContext, target string, rng random.Generator) error {
	if c.Defeat == nil {
		return ErrUnsupportedEffect
	}
	c.Defeat.Cursor = c.Cursor
	if err := s.applyDamageReset(c, target, rng); err != nil {
		return err
	}
	c.Cursor = c.Defeat.Cursor
	return nil
}

// NPCJob403Definition binds the four intrinsic job403 bodies (_skill.cgi:8077–8121).
func NPCJob403Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-403-position-0":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.validateAreaDamage(c, dualAgilityEffect("", float64(p.actor(c.ActorID).Attack)*.6, CategoryUntyped, true), rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				_, err := s.ApplyAreaDamage(c, float64(s.actor(c.ActorID).Attack)*.6, CategoryUntyped, true, rng)
				return err
			})
	case "npc-job-403-position-1":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.ValidateStatUp(&c.EffectContext, controlEffect(c.ActorID, .5, CategoryUntyped), StatDefense, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if _, err := s.ApplyStatUp(&c.EffectContext, controlEffect(c.ActorID, .5, CategoryUntyped), StatDefense, rng); err != nil {
					return err
				}
				s.actor(c.ActorID).Temporary = TemporaryReduceAttack
				s.Narrate(Narration{Kind: NarrateFortified, Target: c.ActorID})
				return nil
			})
	case "npc-job-403-position-2":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				targets, err := p.controlTargets(c, controlSymbol(target, "three-pronged-strike", CategoryUntyped), false)
				if err != nil {
					return err
				}
				tension := p.actor(c.ActorID).Tension
				for _, t := range targets {
					q, nested := p.callbackCopy(), *c
					q.actor(c.ActorID).Tension = 1
					if q.actor(c.ActorID).HP <= 0 {
						continue
					}
					e := dualAgilityEffect("", float64(q.actor(c.ActorID).Attack)*.5, CategoryPhysical, true)
					if err := q.admitDamageSequence(&nested, []TargetEffect{e, e}, rng); err != nil {
						return err
					}
					q.actor(c.ActorID).Tension = tension
					e.TargetID, e.Payload.Number = t, float64(q.actor(c.ActorID).Attack)*.8
					if err := q.ValidateDamage(&nested, e, rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				pick, err := s.npcPick(c, controlSymbol(target, "three-pronged-strike", CategoryUntyped), rng)
				if err != nil {
					return err
				}
				tension := s.actor(c.ActorID).Tension
				s.actor(c.ActorID).Tension = 1
				for hit := range 3 {
					a := s.actor(c.ActorID)
					if a.HP <= 0 {
						break
					}
					e := dualAgilityEffect("", float64(a.Attack)*.5, CategoryPhysical, true)
					if hit == 2 {
						a.Tension = tension
						e.TargetID, e.Payload.Number = pick, float64(a.Attack)*.8
					}
					if _, err := s.ApplyDamage(c, e, rng); err != nil {
						return err
					}
				}
				return nil
			})
	case "npc-job-403-position-3":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if c.Defeat == nil {
					return ErrUnsupportedEffect
				}
				reset := c.Defeat.EquipmentResetContext
				reset.TargetContext = c.TargetContext
				for _, target := range append(slices.Clone(c.EnemyIDs), c.PartyIDs...) {
					if err := p.ValidateEquipmentReset(&reset, target, rng); err != nil {
						return err
					}
				}
				// Reset can heal HP or install a temporary before the damage amount
				// is read. Check both resource/stat extremes without external hooks.
				for _, boundary := range []resetBoundary{0, resetBoundary(math.Nextafter(1, 0))} {
					q, nested := p.callbackCopy(), *c
					defeat := *c.Defeat
					defeat.EquipmentResetContext = reset
					nested.Defeat = &defeat
					for _, target := range nested.EnemyIDs {
						if err := q.npcOrderedReset(&nested, target, boundary); err != nil {
							return err
						}
						e := dualAgilityEffect(target, min(float64(q.actor(target).HP)*.5, 500), CategoryUntyped, true)
						if err := q.admitDamageSequence(&nested, []TargetEffect{e}, rng); err != nil {
							return err
						}
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				s.Narrate(Narration{Kind: NarrateMaelstrom})
				for _, target := range c.EnemyIDs {
					if err := s.npcOrderedReset(c, target, rng); err != nil {
						return err
					}
					power := min(float64(s.actor(target).HP)*.5, 500)
					if _, err := s.ApplyDamage(c, dualAgilityEffect(target, power, CategoryUntyped, true), rng); err != nil {
						return err
					}
				}
				for _, target := range c.PartyIDs {
					if err := s.npcOrderedReset(c, target, rng); err != nil {
						return err
					}
				}
				return nil
			})
	}
	return CallbackDefinition{}
}
