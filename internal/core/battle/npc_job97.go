package battle

import "github.com/witchcraze/party2re/internal/core/random"

// NPCJob97Context supplies intrinsic ordinary job97 bodies (_skill.cgi:7215–7307).
// Selection, listed costs and durable operation deduplication remain consumer-owned.
type NPCJob97Context struct {
	DamageContext
	EquipmentReset *EquipmentResetContext
	Arguments
}

// ApplyNPCJob97 admits the complete body before arguments, RNG or effect writes.
func (s *LifetimeState) ApplyNPCJob97(c *NPCJob97Context, id string, rng random.Generator) error {
	if err := s.ValidateNPCJob97(c, id, rng); err != nil {
		return err
	}
	defer s.ownTargetResources(&c.EffectContext)()
	switch id {
	case "npc-job-97-position-0", "npc-job-97-position-1":
		width, coefficient := 2, .85
		if id == "npc-job-97-position-1" {
			width, coefficient = 3, .9
		}
		hits := 3 + int(rng.Float64()*float64(width))
		for range hits {
			a := s.actor(c.ActorID)
			if a.HP <= 0 {
				break
			}
			if _, err := s.ApplyDamage(&c.DamageContext, dualAgilityEffect("", float64(a.Attack)*coefficient, CategoryPhysical, false), rng); err != nil {
				return err
			}
		}
	case "npc-job-97-position-2":
		reset := *c.EquipmentReset
		reset.Cursor = c.Cursor
		err := withStatus(&c.EffectContext, nil, func(sc *StatusContext) error {
			_, err := s.ApplyStatusEntry(sc, &reset, "job-35-entry-1", "", rng)
			return err
		})
		c.Cursor, *c.EquipmentReset = reset.Cursor, reset
		return err
	case "npc-job-97-position-3":
		a := s.actor(c.ActorID)
		lost := int(float64(a.Defense) * .5)
		a.Defense -= lost
		s.Narrate(Narration{Kind: NarrateStatLowered, Target: a.ID, Stat: StatDefense, Amount: lost})
		_, err := s.ApplyStatUp(&c.EffectContext, controlEffect(c.ActorID, 1, CategoryUntyped), StatAttack, rng)
		return err
	case "npc-job-97-position-4":
		if _, err := s.ApplyAreaDamage(&c.DamageContext, 300, CategoryPhysical, true, rng); err != nil {
			return err
		}
		s.actor(c.ActorID).Temporary = TemporaryDouble
	case "npc-job-97-position-5":
		r, err := s.ApplyDamage(&c.DamageContext, dualAgilityEffect(c.shift(), float64(s.actor(c.ActorID).Attack)*2.5, CategoryPhysical, false), rng)
		if err != nil || r.Amount <= 0 {
			return err
		}
		_, err = s.ApplyRecoil(&c.EffectContext, &c.End, float64(r.Amount)*.2, rng)
		return err
	case "npc-job-97-position-6":
		s.actor(c.ActorID).Temporary = TemporaryDouble
		for range 2 {
			if err := s.statTension(&c.EffectContext, s.actor(c.ActorID), false, rng); err != nil {
				return err
			}
		}
	case "npc-job-97-position-7":
		_, err := s.ApplyAreaDamage(&c.DamageContext, 400, CategoryBreath, true, rng)
		return err
	case "npc-job-97-position-8", "npc-job-97-position-10":
		power, chance, status := 250.0, 20.0, StatusParalyze
		if id == "npc-job-97-position-10" {
			power, chance, status = 260, 30, StatusSleep
		}
		c.AdditionalEffect = true
		if _, err := s.ApplyAreaDamage(&c.DamageContext, power, CategoryMagic, true, rng); err != nil {
			return err
		}
		return withStatus(&c.EffectContext, nil, func(sc *StatusContext) error {
			_, err := s.ApplyAreaStatus(sc, controlSymbol("", status, CategoryMagic), chance, false, false, rng)
			return err
		})
	case "npc-job-97-position-9":
		r, err := s.ResolveEnemyTarget(c.TargetContext, controlSymbol(c.shift(), "life-reduction", CategoryMagic), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		if r.Resolved {
			t := s.actor(r.TargetID)
			if t.MaxHP > 999 || t.BaseStats.Defense > 999 {
				s.Narrate(Narration{Kind: NarrateResisted, Target: t.ID})
				return nil
			}
			if _, err := s.ApplyStatDown(&c.EffectContext, controlEffect(r.TargetID, .75, CategoryMagic), StatHP, rng); err != nil {
				return err
			}
			s.actor(r.TargetID).Status = StatusDeadlyPoison
		}
	}
	return nil
}
