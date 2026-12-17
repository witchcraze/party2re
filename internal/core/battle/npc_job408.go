package battle

import "github.com/witchcraze/party2re/internal/core/random"

func npc408Wounded(a *LifetimeActor) bool {
	return a.HP < a.MaxHP-a.HP
}

var npc408Stats = [...]BattleStat{StatAttack, StatDefense, StatAgility}

// NPCJob408Definition binds an intrinsic NPC body to the response's existing
// damage and reset ports. The HP branch is read at execution (_skill.cgi:8318–8373).
func NPCJob408Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-408-position-0":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				if !npc408Wounded(p.actor(c.ActorID)) {
					e := dualAgilityEffect(target, 350, CategoryUntyped, true)
					_, err := p.projectCallbackDamage(c, c.Defeat, e, 350, false, rng)
					return err
				}
				for _, enemy := range c.EnemyIDs {
					e := dualAgilityEffect(enemy, 400, CategoryUntyped, true)
					if err := p.admitDamageHit(c, e, 400, rng); err != nil {
						return err
					}
					t := p.actor(enemy)
					t.MaxHP -= t.MaxHP / 5
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				if !npc408Wounded(s.actor(c.ActorID)) {
					r, err := s.ApplyDamage(c, dualAgilityEffect(target, 350, CategoryUntyped, true), rng)
					if err == nil && r.Applied {
						t := s.actor(r.TargetID)
						if t.TeamID != s.actor(c.ActorID).TeamID {
							lost := t.MaxHP / 5
							t.MaxHP -= lost
							s.Narrate(Narration{Kind: NarrateStatDown, Target: t.ID, Stat: StatHP, Amount: lost})
						}
					}
					return err
				}
				for _, enemy := range c.EnemyIDs {
					if _, err := s.ApplyDamage(c, dualAgilityEffect(enemy, 400, CategoryUntyped, true), rng); err != nil {
						return err
					}
					a := s.actor(enemy)
					lost := a.MaxHP / 5
					a.MaxHP -= lost
					s.Narrate(Narration{Kind: NarrateStatDown, Target: enemy, Stat: StatHP, Amount: lost})
				}
				return nil
			})
	case "npc-job-408-position-1":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				hits := 5
				if npc408Wounded(p.actor(c.ActorID)) {
					hits++
				}
				for range hits {
					if err := p.admitAreaDamage(c, dualAgilityEffect("", 180, CategoryBreath, true), rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				hits := 2 + int(rng.Float64()*4)
				if npc408Wounded(s.actor(c.ActorID)) {
					hits++
				}
				for range hits {
					if s.actor(c.ActorID).HP <= 0 {
						break
					}
					if _, err := s.ApplyAreaDamage(c, 180, CategoryBreath, true, rng); err != nil {
						return err
					}
				}
				return nil
			})
	case "npc-job-408-position-2":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if c.Defeat == nil && len(c.EnemyIDs) > 0 {
					return ErrUnsupportedEffect
				}
				for _, enemy := range c.EnemyIDs {
					reset := c.Defeat.EquipmentResetContext
					reset.TargetContext = c.TargetContext
					if err := p.ValidateEquipmentReset(&reset, enemy, rng); err != nil {
						return err
					}
					// Untyped stat-down admission depends on the frame and effect, which the reset preserves.
					for _, stat := range npc408Stats {
						if err := p.ValidateStatDown(&c.EffectContext, controlEffect(enemy, .5, CategoryUntyped), stat, rng); err != nil {
							return err
						}
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for _, enemy := range c.EnemyIDs {
					if err := s.applyDamageReset(c, enemy, rng); err != nil {
						return err
					}
					c.Cursor = c.Defeat.Cursor
					if rng.Float64() >= .5 {
						continue
					}
					s.actor(enemy).Status = StatusParalyze
					s.Narrate(Narration{Kind: NarrateStatus, Target: enemy, Status: StatusParalyze})
					for _, stat := range npc408Stats {
						if _, err := s.ApplyStatDown(&c.EffectContext, controlEffect(enemy, .5, CategoryUntyped), stat, rng); err != nil {
							return err
						}
					}
				}
				return nil
			})
	}
	return CallbackDefinition{}
}
