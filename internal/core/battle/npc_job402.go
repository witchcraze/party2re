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
		return npcBodyArgs(func(s *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error {
			for range 3 {
				if _, err := s.ApplyDamage(c, dualAgilityEffect(args.shift(), 110, CategoryMagic, true), rng); err != nil {
					return err
				}
			}
			return nil
		})
	case "npc-job-402-position-1":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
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
		return npcBodyArgs(func(s *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error {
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
		return npcBody(func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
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
		return npcBody(func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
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
