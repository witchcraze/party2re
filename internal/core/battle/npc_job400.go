package battle

import (
	"strings"

	"github.com/witchcraze/party2re/internal/core/random"
)

// NPCJob400Definition binds skill_400.
func NPCJob400Definition(id string) CallbackDefinition {
	switch id {
	case "npc-job-400-position-0":
		return npcBody(applyNPCScythe)
	case "npc-job-400-position-1":
		return npcBody(applyNPCCross)
	case "npc-job-400-position-2":
		return npcBody(applyNPCPhantomDance)
	case "npc-job-400-position-3":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			if _, err := s.ApplyHealing(&c.EffectContext, controlEffect(c.ActorID, 800, CategoryUntyped), rng); err != nil {
				return err
			}
			a := s.actor(c.ActorID)
			a.Status, a.Temporary = StatusDofuu, TemporaryReduceAttack
			s.Narrate(Narration{Kind: NarrateBlackMist, Actor: a.ID})
			return nil
		})
	case "npc-job-400-position-4":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			if _, err := s.ApplyAreaDamage(c, 350, CategoryMagic, true, rng); err != nil {
				return err
			}
			// Unguarded: a sealed caster still curses, and fallen enemies
			// and existing statuses are overwritten.
			for _, id := range c.EnemyIDs {
				if rng.Float64()*3 < 1 {
					t := s.actor(id)
					t.Status, t.Tension = StatusKinju, 1
					s.Narrate(Narration{Kind: NarrateStatusBecame, Target: id, Status: StatusKinju})
				}
			}
			return nil
		})
	case "npc-job-400-position-5":
		return npcBody(applyNPCZeroFake)
	}
	return CallbackDefinition{}
}

// applyNPCScythe lifts the pick's temporary effect for the hit alone, so it
// neither guards nor revives; a survivor gets it back before the MP drain.
// The drained amount raises attack without a cap.
func applyNPCScythe(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
	c.AdditionalEffect = true
	id, err := s.npcPick(c, controlSymbol(target, "shadow-scythe", CategoryUntyped), rng)
	if err != nil {
		return err
	}
	var held TemporaryEffect
	if t := s.actor(id); t != nil {
		held, t.Temporary = t.Temporary, ""
	}
	if _, err := s.ApplyDamage(c, dualAgilityEffect(id, float64(s.actor(c.ActorID).Attack)*.6, CategoryUntyped, true), rng); err != nil {
		return err
	}
	t := s.actor(id)
	if t == nil || t.HP <= 0 {
		return nil
	}
	if held != "" {
		t.Temporary = held
	}
	drain, err := s.ApplyStatDown(&c.EffectContext, controlEffect(id, .1, CategoryUntyped), StatMP, rng)
	if err != nil || drain.Amount <= 0 {
		return err
	}
	s.actor(c.ActorID).Attack += drain.Amount
	s.Narrate(Narration{Kind: NarrateStatUp, Target: c.ActorID, Stat: StatAttack, Amount: drain.Amount})
	return nil
}

// strikeNPCCross lands a cross's two hits while the caster stands, writing any
// mark on each recipient, and returns them; a blocked hit has none.
func (s *LifetimeState) strikeNPCCross(c *DamageContext, category CallbackCategory, mark TemporaryEffect, rng random.Generator) ([2]string, error) {
	var struck [2]string
	for i := range struck {
		if s.actor(c.ActorID).HP <= 0 {
			break
		}
		r, err := s.ApplyDamage(c, dualAgilityEffect("", float64(s.actor(c.ActorID).Attack)*1.4, category, false), rng)
		if err != nil {
			return struck, err
		}
		if r.Returned {
			struck[i] = r.TargetID
		}
		if mark == "" {
			continue
		}
		if t := s.actor(struck[i]); t != nil {
			t.Temporary = mark
		}
		// The source writes the mark's line for a blocked hit too, naming nobody.
		s.Narrate(Narration{Kind: NarrateSoulMarked, Target: struck[i]})
	}
	return struck, nil
}

// applyNPCCross raises tension once for any landed hit and again when both
// land on the same recipient.
func applyNPCCross(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	struck, err := s.strikeNPCCross(c, CategoryPhysical, "", rng)
	a := s.actor(c.ActorID)
	if err != nil || struck == [2]string{} || a.HP <= 0 {
		return err
	}
	if err := s.statTension(&c.EffectContext, a, false, rng); err != nil || struck[0] != struck[1] {
		return err
	}
	return s.statTension(&c.EffectContext, a, false, rng)
}

// npcPhantoms lists the caster's phantoms, matched by name, fallen ones included.
func npcPhantoms(s *LifetimeState, c *DamageContext) []string {
	var phantoms []string
	for _, id := range c.PartyIDs {
		if strings.Contains(s.actor(id).Name, s.actor(c.ActorID).Name+"@ファントム") {
			phantoms = append(phantoms, id)
		}
	}
	return phantoms
}

// applyNPCPhantomDance strikes with each of the caster's phantoms, then with the
// caster once per enemy.
func applyNPCPhantomDance(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	dancers := npcPhantoms(s, c)
	for range c.EnemyIDs {
		dancers = append(dancers, c.ActorID)
	}
	for _, id := range dancers {
		if id != c.ActorID {
			s.Narrate(Narration{Kind: NarrateShadowDance, Actor: c.ActorID})
		}
		if _, err := s.ApplyDamage(c, dualAgilityEffect("", float64(s.actor(id).Attack)*1.5, CategoryDance, false), rng); err != nil {
			return err
		}
	}
	return nil
}

// applyNPCZeroFake resets each enemy but its tension and deals 120% of the
// reset stats less the former ones, leaving at least 1 HP.
func applyNPCZeroFake(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	for _, id := range c.EnemyIDs {
		before, after, err := s.resetNPCEnemy(c, id, rng)
		if err != nil {
			return err
		}
		if loss := int(float64(after)*1.2 - float64(before)); loss > 0 {
			t := s.actor(id)
			t.HP = max(1, t.HP-loss)
			s.Narrate(Narration{Kind: NarrateDamage, Target: id, Amount: loss})
		}
	}
	s.Narrate(Narration{Kind: NarrateIllusionDispelled})
	s.Fields.CreateAnti(11)
	return nil
}

// resetNPCEnemy resets one enemy but its tension, returning its combat stat
// totals before and after.
func (s *LifetimeState) resetNPCEnemy(c *DamageContext, id string, rng random.Generator) (before, after int, err error) {
	stats := func(a *LifetimeActor) int { return a.Attack + a.Defense + a.Agility }
	t := s.actor(id)
	before, tension := stats(t), t.Tension
	if err := s.applyDamageReset(c, id, rng); err != nil {
		return 0, 0, err
	}
	c.Cursor = c.Defeat.Cursor
	t = s.actor(id)
	t.Tension = tension
	return before, stats(t), nil
}
