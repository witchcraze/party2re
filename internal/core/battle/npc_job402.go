package battle

import "github.com/witchcraze/party2re/internal/core/random"

func npc402SpeedCount(actor, target *LifetimeActor) int {
	agility := 0
	if target != nil {
		agility = target.Agility
	}
	return min(9, max(1, (actor.Agility-agility)/35))
}

func (s *LifetimeState) npc402SharedPower(c *DamageContext) float64 {
	add := 0
	for _, id := range c.PartyIDs {
		if t := s.actor(id); id != c.ActorID && t.MP >= 5 {
			t.MP -= 5
			add += 200
		}
	}
	if add > 0 {
		s.Narrate(Narration{Kind: NarrateAllyPower, Actor: c.ActorID})
	}
	a := s.actor(c.ActorID)
	return float64(a.Attack+a.Defense+a.Agility)*.6 + float64(add)
}

// NPCJob402Definition binds all six ordinary job402 bodies (_skill.cgi:7802–7886).
func NPCJob402Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-402-position-0":
		return npcBodyArgs(
			func(p *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error {
				targets := []string{args.shift(), args.shift(), args.shift()}
				return p.validateNPCHits(c, c.Defeat, 3, func(_ *LifetimeActor, hit int) TargetEffect {
					return dualAgilityEffect(targets[hit], 110, CategoryMagic, true)
				}, rng)
			},
			func(s *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error {
				for range 3 {
					if _, err := s.ApplyDamage(c, dualAgilityEffect(args.shift(), 110, CategoryMagic, true), rng); err != nil {
						return err
					}
				}
				return nil
			})
	case "npc-job-402-position-1":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.admitNPCPartyStats(&c.EffectContext, .5, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for _, stat := range []BattleStat{StatAttack, StatDefense, StatAgility} {
					if _, err := s.ApplyPartyStat(&c.EffectContext, .5, CategoryMagic, stat, false, rng); err != nil {
						return err
					}
				}
				s.actor(c.ActorID).Status = StatusDofuu
				s.Narrate(Narration{Kind: NarrateStatus, Target: c.ActorID, Status: StatusDofuu})
				return nil
			})
	case "npc-job-402-position-2":
		return npcBodyArgs(
			func(p *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error {
				targets := []string{args.shift(), args.shift()}
				return p.validateNPCHits(c, c.Defeat, 2, func(a *LifetimeActor, hit int) TargetEffect {
					if hit == 1 {
						return dualAgilityEffect(targets[1], float64(a.Attack)*1.2, CategoryPhysical, false)
					}
					return dualAgilityEffect(targets[0], float64(a.Defense)*.6, CategoryMagic, true)
				}, rng)
			},
			func(s *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error {
				first, err := s.ApplyDamage(c, dualAgilityEffect(args.shift(), float64(s.actor(c.ActorID).Defense)*.6, CategoryMagic, true), rng)
				if err != nil {
					return err
				}
				second, err := s.ApplyDamage(c, dualAgilityEffect(args.shift(), float64(s.actor(c.ActorID).Attack)*1.2, CategoryPhysical, false), rng)
				if err != nil {
					return err
				}
				for _, r := range []EffectApplication{first, second} {
					draw := rng.Float64()
					if t := s.actor(r.TargetID); draw < .5 && r.Returned && t != nil && t.HP > 0 {
						if t.Status == "" {
							t.Status = StatusMagicSeal
						}
						// The line names the status the target ends with.
						s.Narrate(Narration{Kind: NarrateStatusBecame, Target: t.ID, Status: string(t.Status)})
					}
				}
				return nil
			})
	case "npc-job-402-position-3", "npc-job-402-position-4":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				if id == "npc-job-402-position-4" {
					for _, enemy := range c.EnemyIDs {
						p.actor(enemy).Temporary = ""
					}
				}
				targets, err := p.controlTargets(c, controlSymbol(target, "ordered-strike", CategoryUntyped), false)
				if err != nil {
					return err
				}
				for _, t := range targets {
					if id == "npc-job-402-position-3" {
						v := npc402SpeedCount(p.actor(c.ActorID), p.actor(t))
						hits := v + 1
						if v == 9 {
							hits++
						}
						if err := p.validateNPCHits(c, c.Defeat, hits, func(a *LifetimeActor, hit int) TargetEffect {
							if hit == 10 {
								return dualAgilityEffect(t, float64(a.Attack), CategoryPhysical, true)
							}
							return dualAgilityEffect(t, float64(a.Attack)*.4, CategoryPhysical, false)
						}, rng); err != nil {
							return err
						}
					} else {
						power := 5.0
						if actor := p.actor(t); actor != nil {
							power += float64(actor.Defense) * .8
						}
						if err := p.validateNPC402Area(c, power, rng); err != nil {
							return err
						}
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				if id == "npc-job-402-position-4" {
					for _, enemy := range c.EnemyIDs {
						s.actor(enemy).Temporary = ""
					}
					s.Narrate(Narration{Kind: NarrateBarrierBlown})
				}
				pick, err := s.npcPick(c, controlSymbol(target, "ordered-strike", CategoryUntyped), rng)
				if err != nil {
					return err
				}
				if id == "npc-job-402-position-4" {
					power := 5.0
					if t := s.actor(pick); t != nil {
						power += float64(t.Defense) * .8
					}
					_, err := s.ApplyAreaDamage(c, power, CategoryUntyped, true, rng)
					return err
				}
				v := npc402SpeedCount(s.actor(c.ActorID), s.actor(pick))
				for range v + 1 {
					if _, err := s.ApplyDamage(c, dualAgilityEffect(pick, float64(s.actor(c.ActorID).Attack)*.4, CategoryPhysical, false), rng); err != nil {
						return err
					}
				}
				if v == 9 {
					_, err := s.ApplyDamage(c, dualAgilityEffect(pick, float64(s.actor(c.ActorID).Attack), CategoryPhysical, true), rng)
					return err
				}
				return nil
			})
	case "npc-job-402-position-5":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				power := p.npc402SharedPower(c)
				e := dualAgilityEffect(target, power, CategoryUntyped, false)
				states, err := p.projectCallbackDamage(c, c.Defeat, e, power, true, rng)
				if err != nil {
					return err
				}
				for _, next := range states {
					if err := next.State.ValidateStatDown(&next.Context.EffectContext, controlEffect(next.TargetID, .2, CategoryUntyped), StatCMP, rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				power := s.npc402SharedPower(c)
				r, err := s.ApplyDamage(c, dualAgilityEffect(target, power, CategoryUntyped, false), rng)
				if err != nil {
					return err
				}
				hit := ""
				if r.Returned {
					hit = r.TargetID
				}
				if _, err := s.ApplyStatDown(&c.EffectContext, controlEffect(hit, .2, CategoryUntyped), StatCMP, rng); err != nil {
					return err
				}
				// A missing damage tuple still invokes stat-down with an absent target;
				// the source's empty-record charge writes do not address a participant.
				if t := s.actor(hit); t != nil {
					t.CMPCharge, t.CMPNeedCharge = 0, 6
				}
				return nil
			})
	}
	return CallbackDefinition{}
}

// validateNPCHits projects ordered single-target hits, including defeat
// continuations; effect reads the actor as each hit's continuation left it.
func (s *LifetimeState) validateNPCHits(c *DamageContext, death *DefeatContext, hits int, effect func(*LifetimeActor, int) TargetEffect, rng random.Generator) error {
	states := []damageContinuation{{State: s.callbackCopy(), Context: *c}}
	for hit := range hits {
		var next []damageContinuation
		for _, state := range states {
			e := effect(state.State.actor(c.ActorID), hit)
			continuations, err := state.State.projectCallbackDamage(&state.Context, death, e, e.Payload.Number, hit+1 < hits, rng)
			if err != nil {
				return err
			}
			for _, continuation := range continuations {
				continuation.State.foldFallenStats(c.ActorID)
				next = appendDamageContinuation(next, continuation.State, continuation.Context, "")
			}
		}
		states = next
	}
	return nil
}

// admitNPCPartyStats admits the three ordered party stat helpers on p.
func (p *LifetimeState) admitNPCPartyStats(c *EffectContext, coefficient float64, rng random.Generator) error {
	admission := statUpAdmission{mayReplace: make(map[string]float64)}
	e := controlEffect("", coefficient, CategoryMagic)
	for _, stat := range []BattleStat{StatAttack, StatDefense, StatAgility} {
		if err := p.validatePartyStatUp(c, e, stat, rng, &admission); err != nil {
			return err
		}
		// Earlier helpers can cure the caster's magic seal.
		if p.actor(c.ActorID).categorySealed(CategoryMagic) {
			p.actor(c.ActorID).Status = ""
		}
	}
	return nil
}

func (s *LifetimeState) validateNPC402Area(c *DamageContext, power float64, rng random.Generator) error {
	e := dualAgilityEffect("", power, CategoryUntyped, true)
	decays := []bool{true}
	if s.canPreserveAreaPower(c, e) {
		decays = []bool{false}
		// Different optional weapon rolls can straddle the item144 threshold.
		for mask := range 4 {
			bits := mask
			draw := func() float64 { v := float64(bits&1) * .5; bits >>= 1; return v }
			if s.modifyDamage(c, nil, power, CategoryUntyped, true, false, draw) > 300 {
				decays = append(decays, true)
				break
			}
		}
	}
	for _, decay := range decays {
		context := *c
		context.AreaDamageCalls++
		states := []damageContinuation{{State: s.callbackCopy(), Context: context}}
		value := power
		for index, target := range c.EnemyIDs {
			var next []damageContinuation
			for _, state := range states {
				if state.State.actor(c.ActorID).HP <= 0 {
					continue
				}
				e := dualAgilityEffect(target, value, CategoryUntyped, true)
				continuations, err := state.State.projectCallbackDamage(&state.Context, c.Defeat, e, value, index+1 < len(c.EnemyIDs), rng)
				if err != nil {
					return err
				}
				for _, continuation := range continuations {
					next = appendDamageContinuation(next, continuation.State, continuation.Context, "")
				}
			}
			states = next
			if decay {
				value *= .85
			}
		}
	}
	return nil
}
