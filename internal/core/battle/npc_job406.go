package battle

import (
	"strconv"

	"github.com/witchcraze/party2re/internal/core/random"
)

const npc406Snowman = "assets/images/placeholders/battle/snowman.svg#"

func npc406Pick(target string) TargetEffect {
	return controlSymbol(target, "snowfall", CategoryUntyped)
}

// npcPick is a body's own target check. Later helpers receive its pick, or no
// target when it fell or was blocked, and resolve it again.
func (s *LifetimeState) npcPick(c *DamageContext, e TargetEffect, rng random.Generator) (string, error) {
	r, err := s.ResolveEnemyTarget(c.TargetContext, e, rng)
	if err != nil {
		return "", err
	}
	if c.targetResources != nil {
		c.targetResources(r)
	}
	if !r.Resolved {
		return "", nil
	}
	return r.TargetID, nil
}

// npc406Spread is the barrage's rand(MaxHP×0.2) range for a pick. An absent
// pick reads rand(0), which Perl treats as rand(1).
func npc406Spread(s *LifetimeState, id string) float64 {
	if t := s.actor(id); t != nil && t.MaxHP != 0 {
		return float64(t.MaxHP) * .2
	}
	return 1
}

func validateNPC406Seal(p *LifetimeState, c *DamageContext, target string, chance float64, rng random.Generator) error {
	return withStatus(&c.EffectContext, c.Defeat, func(sc *StatusContext) error {
		return p.ValidateStatus(sc, controlSymbol(target, StatusDofuu, CategoryPhysical), chance, false, false, rng)
	})
}

func applyNPC406Seal(s *LifetimeState, c *DamageContext, target string, chance float64, rng random.Generator) error {
	return withStatus(&c.EffectContext, c.Defeat, func(sc *StatusContext) error {
		_, err := s.ApplyStatus(sc, controlSymbol(target, StatusDofuu, CategoryPhysical), chance, false, false, rng)
		return err
	})
}

// NPCJob406Definition binds the stage23 EX boss body to the response's damage
// and defeat ports (_skill.cgi:8247–8283).
func NPCJob406Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-406-position-0":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				targets, err := p.controlTargets(c, npc406Pick(target), false)
				if err != nil {
					return err
				}
				for _, t := range targets {
					if err := validateNPC406Seal(p, c, t, 100, rng); err != nil {
						return err
					}
					if err := p.ValidateStatDown(&c.EffectContext, controlEffect(t, .2, CategoryPhysical), StatAgility, rng); err != nil {
						return err
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
				pick, err := s.npcPick(c, npc406Pick(target), rng)
				if err != nil {
					return err
				}
				s.Narrate(Narration{Kind: NarrateSnowfall, Target: pick})
				if rng.Float64()*10 >= 7 {
					s.Narrate(Narration{Kind: NarrateDodged, Target: pick})
					return nil
				}
				if err := applyNPC406Seal(s, c, pick, 100, rng); err != nil {
					return err
				}
				if _, err := s.ApplyStatDown(&c.EffectContext, controlEffect(pick, .2, CategoryPhysical), StatAgility, rng); err != nil {
					return err
				}
				form := 3
				if rng.Float64()*2 < 1 {
					form = 1
				} else if rng.Float64()*2 < 1 {
					form = 2
				}
				// The form is written even when the seal or slow had no effect.
				if t := s.actor(pick); t != nil {
					t.Icon = npc406Snowman + strconv.Itoa(form)
				}
				s.Narrate(Narration{Kind: NarrateSnowman, Target: pick})
				return nil
			})
	case "npc-job-406-position-1":
		return npcArea(func(a *LifetimeActor) TargetEffect {
			return dualAgilityEffect("", float64(a.Defense), CategoryPhysical, false)
		})
	case "npc-job-406-position-2":
		return npcBody(
			func(p *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				c.AdditionalEffect = true
				for range 6 {
					if p.actor(c.ActorID).HP <= 0 {
						return nil
					}
					targets, err := p.controlTargets(c, npc406Pick(""), false)
					if err != nil {
						return err
					}
					spread := 0.0
					for _, t := range targets {
						spread = max(spread, npc406Spread(p, t))
					}
					// An unspecified hit covers every pick's re-resolution.
					if err := p.admitDamageHit(c, dualAgilityEffect("", 5, CategoryPhysical, true), 5+spread, rng); err != nil {
						return err
					}
					for _, t := range targets {
						if err := validateNPC406Seal(p, c, t, 15, rng); err != nil {
							return err
						}
					}
				}
				return nil
			},
			func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
				c.AdditionalEffect = true
				hits := int(rng.Float64()*4 + 3)
				for range hits {
					if s.actor(c.ActorID).HP <= 0 {
						break
					}
					pick, err := s.npcPick(c, npc406Pick(""), rng)
					if err != nil {
						return err
					}
					if _, err := s.ApplyDamage(c, dualAgilityEffect(pick, 5+rng.Float64()*npc406Spread(s, pick), CategoryPhysical, true), rng); err != nil {
						return err
					}
					if err := applyNPC406Seal(s, c, pick, 15, rng); err != nil {
						return err
					}
				}
				return nil
			})
	}
	return CallbackDefinition{}
}
