package battle

import "github.com/witchcraze/party2re/internal/core/random"

// NPCJob405Variant selects the healthy or wounded (HP ≤ 50%) table. The source
// builds the table before NPC start-of-action cures and poison.
func NPCJob405Variant(s *LifetimeState, f *CallbackContext) int {
	if a := s.actor(f.ActorID); a != nil && float64(a.HP) <= float64(a.MaxHP)*.5 {
		return 1
	}
	return 0
}

var npc405Statuses = [...]StatusEffect{StatusMagicSeal, StatusPhysicalSeal, StatusDanceSeal, StatusDofuu}

// npc405Members counts every other battle member, on both sides and fallen.
func (s *LifetimeState) npc405Members(actorID string) int {
	n := 0
	for _, memberID := range s.appendMemberIDs(nil) {
		if memberID != actorID {
			n++
		}
	}
	return n
}

// NPCJob405Definition binds both HP variants of the job405 EX table (_skill.cgi:7888–8076).
func NPCJob405Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-405-position-0", "npc-job-405-position-0-wounded":
		hits := 4
		if id == "npc-job-405-position-0-wounded" {
			hits = 5
		}
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				// Enemy seals change no damage recipient, so they need no branches.
				for range hits {
					if err := p.admitAreaDamage(c, dualAgilityEffect("", 110, CategoryMagic, true), rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for range hits {
					if _, err := s.ApplyAreaDamage(c, 80+rng.Float64()*30, CategoryMagic, true, rng); err != nil {
						return err
					}
					// Unguarded: fallen enemies and existing statuses are overwritten.
					for _, target := range c.EnemyIDs {
						if rng.Float64() < .25 {
							s.actor(target).Status = StatusMagicSeal
							s.Narrate(Narration{Kind: NarrateStatus, Target: target, Status: StatusMagicSeal})
						}
					}
				}
				return nil
			})
	case "npc-job-405-position-1":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.admitNPCPartyStats(&c.EffectContext, .6, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for _, stat := range []BattleStat{StatAttack, StatDefense, StatAgility} {
					if _, err := s.ApplyPartyStat(&c.EffectContext, .6, CategoryMagic, stat, false, rng); err != nil {
						return err
					}
				}
				a := s.actor(c.ActorID)
				a.Status = StatusDofuu
				s.Narrate(Narration{Kind: NarrateStatus, Target: a.ID, Status: StatusDofuu})
				a.Temporary = [...]TemporaryEffect{TemporaryReflectAttack, TemporaryReflectMagic, TemporaryReflectBreath, TemporaryReflectDance}[int(rng.Float64()*4)]
				s.Narrate(Narration{Kind: NarrateFortified, Target: a.ID})
				return nil
			})
	case "npc-job-405-position-2":
		return npcBodyArgs(
			func(p *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error {
				targets := []string{args.shift(), args.shift()}
				return p.validateNPCHits(c, c.Defeat, 2, func(a *LifetimeActor, hit int) TargetEffect {
					if hit == 1 {
						return dualAgilityEffect(targets[1], float64(a.Attack)*1.3, CategoryPhysical, false)
					}
					return dualAgilityEffect(targets[0], float64(a.Defense)*.6, CategoryMagic, true)
				}, rng)
			},
			func(s *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error {
				first, err := s.ApplyDamage(c, dualAgilityEffect(args.shift(), float64(s.actor(c.ActorID).Defense)*.6, CategoryMagic, true), rng)
				if err != nil {
					return err
				}
				second, err := s.ApplyDamage(c, dualAgilityEffect(args.shift(), float64(s.actor(c.ActorID).Attack)*1.3, CategoryPhysical, false), rng)
				if err != nil {
					return err
				}
				seal := func(r EffectApplication) {
					t := s.actor(r.TargetID)
					if !r.Returned || t == nil || t.HP <= 0 {
						return
					}
					if t.Status == "" {
						t.Status = npc405Statuses[int(rng.Float64()*4)]
					}
					// The line names the status the target ends with.
					s.Narrate(Narration{Kind: NarrateStatusBecame, Target: t.ID, Status: string(t.Status)})
				}
				seal(first)
				if rng.Float64()*1.5 < 1 {
					seal(second)
				}
				return nil
			})
	case "npc-job-405-position-3":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.validateNPC405Renewal(c, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return s.applyNPC405Renewal(c, rng)
			})
	case "npc-job-405-position-4":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for _, target := range c.EnemyIDs {
					npc405Cleave(p.actor(target))
				}
				return p.admitAreaDamage(c, dualAgilityEffect("", 300, CategoryUntyped, true), rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for _, target := range c.EnemyIDs {
					npc405Cleave(s.actor(target))
				}
				s.Narrate(Narration{Kind: NarrateBarrierCut})
				_, err := s.ApplyAreaDamage(c, 300, CategoryUntyped, true, rng)
				return err
			})
	case "npc-job-405-position-4-wounded":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				// Each cleave precedes its own hit, so later enemies keep their
				// covers and reflections for earlier hits.
				for _, target := range c.EnemyIDs {
					npc405Cleave(p.actor(target))
					if err := p.admitDamageHit(c, dualAgilityEffect(target, 799, CategoryUntyped, true), 799, rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for _, target := range c.EnemyIDs {
					npc405Cleave(s.actor(target))
					s.Narrate(Narration{Kind: NarrateBarrierCut})
					if _, err := s.ApplyDamage(c, dualAgilityEffect(target, float64(int(500+rng.Float64()*300)), CategoryUntyped, true), rng); err != nil {
						return err
					}
				}
				return nil
			})
	case "npc-job-405-position-5":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				a := p.actor(c.ActorID)
				power := float64(a.Attack+a.Defense+a.Agility)*.7 + float64(200*p.npc405Members(c.ActorID))
				states, err := p.projectCallbackDamage(c, c.Defeat, dualAgilityEffect(target, power, CategoryUntyped, false), power, true, rng)
				if err != nil {
					return err
				}
				for _, next := range states {
					if err := next.State.ValidateStatDown(&next.Context.EffectContext, controlEffect(next.TargetID, .3, CategoryUntyped), StatCMP, rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				a := s.actor(c.ActorID)
				power := float64(a.Attack+a.Defense+a.Agility)*.7 + float64(200*s.npc405Members(c.ActorID))
				r, err := s.ApplyDamage(c, dualAgilityEffect(target, power, CategoryUntyped, false), rng)
				if err != nil {
					return err
				}
				return s.npc405DrainCharge(c, r, .3, rng)
			})
	case "npc-job-405-position-5-wounded":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				// Unspecified-target candidates cover every living enemy the chain can
				// draw; the carry reads the tension before each hit, as the body does.
				a := p.actor(c.ActorID)
				power := float64(a.Attack + a.Defense + a.Agility + 300*p.npc405Members(c.ActorID))
				for range max(1, len(c.EnemyIDs)) {
					if p.actor(c.ActorID).HP <= 0 {
						return nil
					}
					tension := p.actor(c.ActorID).Tension
					if err := p.admitDamageHit(c, dualAgilityEffect("", power, CategoryUntyped, false), power, rng); err != nil {
						return err
					}
					power = float64(int(power * tension * .8))
					if err := p.ValidateStatDown(&c.EffectContext, controlEffect("", .5, CategoryUntyped), StatCMP, rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return s.applyNPC405Chain(c, rng)
			})
	}
	return CallbackDefinition{}
}

func npc405Cleave(t *LifetimeActor) {
	t.Temporary = ""
	t.Defense = min(t.Defense, t.BaseStats.Defense)
}

// A missing damage tuple still invokes stat-down with an absent target; the
// charge writes then address no participant.
func (s *LifetimeState) npc405DrainCharge(c *DamageContext, r EffectApplication, coefficient float64, rng random.Generator) error {
	target := ""
	if r.Returned {
		target = r.TargetID
	}
	if _, err := s.ApplyStatDown(&c.EffectContext, controlEffect(target, coefficient, CategoryUntyped), StatCMP, rng); err != nil {
		return err
	}
	if t := s.actor(target); t != nil {
		t.CMPCharge, t.CMPNeedCharge = 0, 10
	}
	return nil
}

// applyNPC405Chain strikes a random living enemy up to once per original enemy.
// The carried power is scaled by the tension read before each hit.
func (s *LifetimeState) applyNPC405Chain(c *DamageContext, rng random.Generator) error {
	a := s.actor(c.ActorID)
	damage := float64(a.Attack+a.Defense+a.Agility) + float64(300*s.npc405Members(c.ActorID))
	for count := 1; ; count++ {
		var living []string
		for _, id := range c.EnemyIDs {
			if s.actor(id).HP > 0 {
				living = append(living, id)
			}
		}
		carried := damage * s.actor(c.ActorID).Tension
		target := ""
		// An empty list still consumes the draw and leaves the target unspecified.
		if i := int(rng.Float64() * float64(len(living))); i < len(living) {
			target = living[i]
		}
		r, err := s.ApplyDamage(c, dualAgilityEffect(target, damage, CategoryUntyped, false), rng)
		if err != nil {
			return err
		}
		if err := s.npc405DrainCharge(c, r, .5, rng); err != nil {
			return err
		}
		alive := false
		for _, id := range c.EnemyIDs {
			alive = alive || s.actor(id).HP > 0
		}
		damage = float64(int(carried * .8))
		if s.actor(c.ActorID).HP <= 0 || !alive || count >= len(c.EnemyIDs) {
			return nil
		}
	}
}
