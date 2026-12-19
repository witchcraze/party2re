package battle

import (
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

// npcBodyArgs is one intrinsic NPC body over the response's damage and defeat
// ports for bodies that shift multiple arguments.
func npcBodyArgs(
	validate func(p *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error,
	apply func(s *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error,
) CallbackDefinition {
	return CallbackDefinition{
		Validate: func(s *LifetimeState, f *CallbackContext) error {
			if f == nil || f.Damage == nil || !f.Damage.ActorNPC {
				return ErrUnsupportedEffect
			}
			rng := random.Default()
			if err := s.validateTargetContext(f.TargetContext, rng); err != nil {
				return err
			}
			if !s.actor(f.ActorID).NPC {
				return ErrUnsupportedEffect
			}
			p, damage, args := s.callbackCopy(), *f.Damage, Arguments(slices.Clone(f.Arguments))
			damage.TargetContext, damage.Defeat = f.TargetContext, f.Defeat
			return validate(&p, &damage, &args, rng)
		},
		Execute: func(s *LifetimeState, f *CallbackContext, rng random.Generator) error {
			damage, restore := s.ownNPCDamage(f)
			defer restore()
			args := Arguments(slices.Clone(f.Arguments))
			err := apply(s, damage, &args, rng)
			f.TargetContext = damage.TargetContext // A summoned member joins the response's sides.
			return err
		},
	}
}

// npcBody is one intrinsic NPC body over the response's damage and defeat
// ports. validate runs on a private projection; target is the body's first
// argument, empty outside a custom command.
func npcBody(
	validate func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error,
	apply func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error,
) CallbackDefinition {
	return npcBodyArgs(
		func(p *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error {
			return validate(p, c, args.shift(), rng)
		},
		func(s *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error {
			return apply(s, c, args.shift(), rng)
		},
	)
}

// npcStrike is a body of one hit; effect reads the actor when it executes.
func npcStrike(effect func(a *LifetimeActor) TargetEffect, after func(s *LifetimeState, c *DamageContext)) CallbackDefinition {
	bind := func(s *LifetimeState, c *DamageContext, target string) TargetEffect {
		e := effect(s.actor(c.ActorID))
		e.TargetID = target
		return e
	}
	return npcBody(
		func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
			e := bind(p, c, target)
			return p.admitDamageHit(c, e, e.Payload.Number, rng)
		},
		func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
			_, err := s.ApplyDamage(c, bind(s, c, target), rng)
			if err == nil && after != nil {
				after(s, c)
			}
			return err
		})
}

// npcArea is a body of one area hit.
func npcArea(effect func(a *LifetimeActor) TargetEffect) CallbackDefinition {
	return npcBody(
		func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			return p.admitAreaDamage(c, effect(p.actor(c.ActorID)), rng)
		},
		func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			e := effect(s.actor(c.ActorID))
			direct, _ := damageFlags(e)
			_, err := s.ApplyAreaDamage(c, e.Payload.Number, e.Category, direct, rng)
			return err
		})
}

// NPCJob100Definition binds skill_100; requesterKills is the requesting
// player's own kill count, not the acting NPC's (_skill.cgi:7418).
func NPCJob100Definition(id string, requesterKills int) CallbackDefinition {
	power := 666.0
	if id == "npc-job-100-position-0" {
		power = float64(requesterKills) * .1
	}
	return npcStrike(func(*LifetimeActor) TargetEffect {
		return dualAgilityEffect("", power, CategoryPhysical, true)
	}, nil)
}

// NPCJob501Definition binds skill_501.
func NPCJob501Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-501-position-0":
		return npcStrike(func(*LifetimeActor) TargetEffect {
			return dualAgilityEffect("", 250, CategoryUntyped, true)
		}, nil)
	case "npc-job-501-position-1":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if err := p.ValidateStatUp(&c.EffectContext, controlEffect(c.ActorID, .5, CategoryUntyped), StatAttack, rng); err != nil {
					return err
				}
				_, err := p.gemTensionCeiling(&c.EffectContext, p.actor(c.ActorID), 1)
				return err
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if _, err := s.ApplyStatUp(&c.EffectContext, controlEffect(c.ActorID, .5, CategoryUntyped), StatAttack, rng); err != nil {
					return err
				}
				if rng.Float64() >= .5 {
					return nil
				}
				return s.statTension(&c.EffectContext, s.actor(c.ActorID), false, rng)
			})
	case "npc-job-501-position-2":
		return npcBody(
			func(*LifetimeState, *DamageContext, string, random.Generator) error { return nil },
			func(s *LifetimeState, c *DamageContext, _ string, _ random.Generator) error {
				a := s.actor(c.ActorID)
				a.Extended, a.ExtendedTurns, a.Temporary = ExtendedInterception, 3, TemporaryDefense
				s.Narrate(Narration{Kind: NarrateInterception, Target: a.ID}, Narration{Kind: NarrateBraced, Target: a.ID})
				return nil
			})
	case "npc-job-501-position-3":
		return npcStrike(func(a *LifetimeActor) TargetEffect {
			return dualAgilityEffect("", float64(a.Attack)*2, CategoryPhysical, false)
		}, nil)
	case "npc-job-501-position-4":
		return npcArea(func(*LifetimeActor) TargetEffect {
			return dualAgilityEffect("", 420, CategoryUntyped, true)
		})
	}
	return CallbackDefinition{}
}

// NPCJob502Definition binds skill_502.
func NPCJob502Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-502-position-0":
		smash := npcStrike(func(a *LifetimeActor) TargetEffect {
			return dualAgilityEffect("", float64(a.Attack)*1.5, CategoryPhysical, true)
		}, func(s *LifetimeState, c *DamageContext) { s.actor(c.ActorID).Temporary = TemporaryDouble })
		strike := smash.Execute
		smash.Execute = func(s *LifetimeState, f *CallbackContext, rng random.Generator) error {
			s.Narrate(Narration{Kind: NarrateReckless, Actor: f.ActorID})
			return strike(s, f, rng)
		}
		return smash
	case "npc-job-502-position-1":
		return npcBody(validateNPCChase, applyNPCChase)
	case "npc-job-502-position-2":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for range 3 {
					if p.actor(c.ActorID).HP <= 0 {
						return nil
					}
					if err := p.admitAreaDamageBounds(c, dualAgilityEffect("", 60, CategoryPhysical, true), 120, rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for range int(2 + rng.Float64()*2) {
					if s.actor(c.ActorID).HP <= 0 {
						return nil
					}
					if _, err := s.ApplyAreaDamage(c, 60+rng.Float64()*60, CategoryPhysical, true, rng); err != nil {
						return err
					}
				}
				return nil
			})
	}
	return CallbackDefinition{}
}

const npcChaseHits = 10

func npcChasePick(target string) TargetEffect {
	return controlSymbol(target, "chase", CategoryPhysical)
}

func validateNPCChase(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
	targets, err := p.controlTargets(c, npcChasePick(target), false)
	if err != nil {
		return err
	}
	for _, id := range targets {
		state, context, hits := p.callbackCopy(), *c, npcChaseHits
		if id == "" {
			hits = 1
		}
		for range hits {
			if err := state.admitDamageHit(&context, dualAgilityEffect(id, 30, CategoryPhysical, true), 60, rng); err != nil {
				return err
			}
		}
	}
	return nil
}

// applyNPCChase hits its own pick until it falls. Without a pick the source
// reads an empty record as fallen, so one unaimed hit ends the chase.
func applyNPCChase(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
	id, err := s.npcPick(c, npcChasePick(target), rng)
	if err != nil {
		return err
	}
	hits := 0
	for hits < npcChaseHits {
		hits++
		if _, err := s.ApplyDamage(c, dualAgilityEffect(id, 30+rng.Float64()*30, CategoryPhysical, true), rng); err != nil {
			return err
		}
		if t := s.actor(id); t == nil || t.HP <= 0 {
			break
		}
	}
	a := s.actor(c.ActorID)
	if _, err := s.ApplyRecoil(&c.EffectContext, &c.End, float64(hits)*.075*float64(a.MaxHP), rng); err != nil {
		return err
	}
	s.actor(c.ActorID).Status = StatusParalyze
	return nil
}
