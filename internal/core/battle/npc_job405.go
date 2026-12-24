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
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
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
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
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
		return npcBodyArgs(func(s *LifetimeState, c *DamageContext, args *Arguments, rng random.Generator) error {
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
		return npcBody(applyNPC405Renewal)
	case "npc-job-405-position-4":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			for _, target := range c.EnemyIDs {
				npc405Cleave(s.actor(target))
			}
			s.Narrate(Narration{Kind: NarrateBarrierCut})
			_, err := s.ApplyAreaDamage(c, 300, CategoryUntyped, true, rng)
			return err
		})
	case "npc-job-405-position-4-wounded":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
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
		return npcBody(func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
			a := s.actor(c.ActorID)
			power := float64(a.Attack+a.Defense+a.Agility)*.7 + float64(200*s.npc405Members(c.ActorID))
			r, err := s.ApplyDamage(c, dualAgilityEffect(target, power, CategoryUntyped, false), rng)
			if err != nil {
				return err
			}
			return s.npc405DrainCharge(c, r, .3, rng)
		})
	case "npc-job-405-position-5-wounded":
		return npcBody(applyNPC405Chain)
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
func applyNPC405Chain(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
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
