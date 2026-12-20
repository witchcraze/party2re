package battle

import (
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

// NPCJob505Definition binds the Pharaoh's table. Only necromancy uses the requester's item.
func NPCJob505Definition(id string, roster *RosterContext) CallbackDefinition {
	switch id {
	case "npc-job-505-position-0":
		return npcBody(
			func(*LifetimeState, *DamageContext, string, random.Generator) error { return nil },
			func(s *LifetimeState, c *DamageContext, _ string, _ random.Generator) error {
				s.actor(c.ActorID).Curse = 3
				s.Narrate(Narration{Kind: NarrateCurseStarted, Actor: c.ActorID})
				return nil
			})
	case "npc-job-505-position-1":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if err := p.admitAreaDamage(c, dualAgilityEffect("", 160, CategoryBreath, true), rng); err != nil {
					return err
				}
				return p.ValidatePartyStat(&c.EffectContext, .2, CategoryBreath, StatHit, true, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if _, err := s.ApplyAreaDamage(c, 160, CategoryBreath, true, rng); err != nil {
					return err
				}
				_, err := s.ApplyPartyStat(&c.EffectContext, .2, CategoryBreath, StatHit, true, rng)
				return err
			})
	case "npc-job-505-position-2":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for range 5 {
					if err := p.admitAreaDamage(c, dualAgilityEffect("", 70, CategoryMagic, true), rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for range 4 + int(rng.Float64()*2) {
					if s.actor(c.ActorID).HP <= 0 {
						break
					}
					if _, err := s.ApplyAreaDamage(c, 70, CategoryMagic, true, rng); err != nil {
						return err
					}
				}
				return nil
			})
	case "npc-job-505-position-3":
		hit := func(_ int, a *LifetimeActor) TargetEffect {
			return dualAgilityEffect("", float64(a.Attack)*.7, CategoryPhysical, true)
		}
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				return p.validateRepeatedActorDamage(c, 3, hit, rng)
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				for i := range 3 {
					a := s.actor(c.ActorID)
					if a.HP <= 0 {
						break
					}
					r, err := s.ApplyDamage(c, hit(i, a), rng)
					if err != nil {
						return err
					}
					t := s.actor(r.TargetID)
					if r.Applied && t.HP > 0 && t.TeamID != a.TeamID && rng.Float64() >= .5 {
						t.Status = StatusMagicSeal
						s.Narrate(Narration{Kind: NarrateStatusBecame, Target: t.ID, Status: string(t.Status)})
					}
				}
				return nil
			})
	case "npc-job-505-position-4":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				c.carryFallenIDs = c.EnemyIDs
				if err := p.admitAreaDamage(c, dualAgilityEffect("", 200, CategoryMagic, true), rng); err != nil {
					return err
				}
				for _, id := range c.EnemyIDs {
					if p.actor(id).HP > 0 && !slices.ContainsFunc(c.revivalPaths[id], func(path damageSurvival) bool { return path.key.dead }) {
						continue
					}
					if roster == nil {
						return ErrUnsupportedEffect
					}
					if err := p.validateHelperRoll(c, specterPayload(p.actor(id))); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				if _, err := s.ApplyAreaDamage(c, 200, CategoryMagic, true, rng); err != nil {
					return err
				}
				for _, id := range c.EnemyIDs {
					t := s.actor(id)
					if t.HP > 0 {
						continue
					}
					if roster == nil {
						return ErrUnsupportedEffect
					}
					payload := specterPayload(t)
					if err := s.validateHelperRoll(c, payload); err != nil {
						return err
					}
					s.Narrate(Narration{Kind: NarrateSoulExtracted, Target: id})
					letter := string('A' + rune(rng.Float64()*26))
					payload.Identity, payload.Name = "specter-"+letter, "霊魂"+letter
					child := RosterContext{DamageContext: *c, RequesterItemID: roster.RequesterItemID}
					r := s.putHelper(&child, payload, rng)
					s.actor(r.HelperID).Abilities = []string{"specter"}
					c.TargetContext = child.TargetContext
				}
				return nil
			})
	}
	return CallbackDefinition{}
}

func specterPayload(t *LifetimeActor) HelperPayload {
	base := t.BaseStats
	return HelperPayload{
		Icon:      t.Icon,
		SpeciesID: t.SpeciesID,
		Stats:     [5]float64{10, float64(t.MaxMP), 3 * float64(base.Attack), 3 * float64(base.Defense), 3 * float64(base.Agility)},
	}
}
