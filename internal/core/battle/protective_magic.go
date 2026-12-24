package battle

import "github.com/witchcraze/party2re/internal/core/random"

// ProtectiveMagicContext retains operation facts; consumers rebuild ports after reload.
type ProtectiveMagicContext struct {
	DamageContext
	Arguments
}

func protectiveMagicTemporary(id string) TemporaryEffect {
	switch id {
	case "job-32-entry-2":
		return TemporaryReduceAttack
	case "job-32-entry-3":
		return TemporaryReflectMagic
	case "job-33-entry-0":
		return TemporaryReduceMagic
	case "job-33-entry-2":
		return TemporaryReduceBreath
	case "job-34-entry-4":
		return TemporaryNullMagic
	}
	return ""
}

func protectiveMagicDamage(id string) (float64, bool) {
	switch id {
	case "job-32-entry-5":
		return 220, true
	case "job-33-entry-1":
		return 70, true
	case "job-33-entry-5":
		return 160, true
	case "job-34-entry-1":
		return 110, false
	case "job-34-entry-3":
		return 180, true
	}
	return 0, false
}

func (s *LifetimeState) protectiveGroupPower(c *ProtectiveMagicContext) float64 {
	power := 100.0
	for _, id := range c.PartyIDs {
		if a := s.actor(id); id != c.ActorID && a.MP >= 15 {
			a.MP -= 15
			power += 85
		}
	}
	return power
}

// ApplyProtectiveMagic composes intrinsic bodies with the existing effect owners.
// Ordinary costs and random/tool MP restoration remain with the invoking owner.
func (s *LifetimeState) ApplyProtectiveMagic(c *ProtectiveMagicContext, id string, rng random.Generator) error {
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	defer s.ownTargetResources(&c.EffectContext)()
	a := s.actor(c.ActorID)
	if tmp := protectiveMagicTemporary(id); tmp != "" {
		allowed, err := s.checkCategorySeal(a, CategoryMagic, rng)
		if err != nil || !allowed {
			return err
		}
		if id == "job-34-entry-4" {
			a.Temporary = tmp
			s.Narrate(Narration{Kind: NarrateMagicProof, Target: a.ID})
			return nil
		}
		switch id {
		case "job-32-entry-2":
			s.Narrate(Narration{Kind: NarrateGuardWall})
		case "job-32-entry-3":
			s.Narrate(Narration{Kind: NarrateRubyLight})
		}
		guard := map[TemporaryEffect]NarrationKind{TemporaryReduceAttack: NarrateGolemGuard, TemporaryReflectMagic: NarrateMagicWalled, TemporaryReduceMagic: NarrateMagicLight, TemporaryReduceBreath: NarrateMysticWind}[tmp]
		for _, target := range c.PartyIDs {
			if t := s.actor(target); t.HP > 0 {
				t.Temporary = tmp
				s.Narrate(Narration{Kind: guard, Target: target})
			}
		}
		return nil
	}
	if power, area := protectiveMagicDamage(id); power != 0 {
		if id == "job-32-entry-5" {
			s.Narrate(Narration{Kind: NarrateMegaFlare})
		}
		if area {
			_, err := s.ApplyAreaDamage(&c.DamageContext, power, CategoryMagic, true, rng)
			return err
		}
		_, err := s.ApplyDamage(&c.DamageContext, dualAgilityEffect(c.shift(), power, CategoryMagic, true), rng)
		return err
	}
	switch id {
	case "job-32-entry-0":
		power, call := 30.0, NarrateBirdKick
		if rng.Float64() < .25 {
			power, call = 100, NarrateFatBird
		}
		s.Narrate(Narration{Kind: call})
		_, err := s.ApplyDamage(&c.DamageContext, dualAgilityEffect(c.shift(), power, CategoryMagic, true), rng)
		return err
	case "job-32-entry-1", "job-33-entry-3", "job-34-entry-5":
		power := 50.0
		if id == "job-33-entry-3" {
			power = 120
		} else if id == "job-34-entry-5" {
			power = 999
		} else {
			s.Narrate(Narration{Kind: NarrateHealingWind})
		}
		_, err := s.ApplyPartyHealing(&c.EffectContext, power, CategoryMagic, rng)
		return err
	case "job-33-entry-4":
		_, err := s.ApplyStatUp(&c.EffectContext, controlEffect(c.shift(), 1, CategoryMagic), StatAttack, rng)
		return err
	case "job-33-entry-7":
		if err := withStatus(&c.EffectContext, nil, func(sc *StatusContext) error {
			_, err := s.ApplyCure(sc, controlSymbol(c.ActorID, string(a.Status), CategoryUntyped), rng)
			return err
		}); err != nil {
			return err
		}
		a.Extended, a.ExtendedTurns = ExtendedAdditional, 5
		s.Narrate(Narration{Kind: NarrateEnlightened, Actor: a.ID})
	case "job-34-entry-0":
		r, err := s.ResolvePartyTarget(c.TargetContext, controlSymbol(c.shift(), "cover", CategoryPhysical), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		if r.Resolved && r.TargetID != c.ActorID {
			a.Temporary, s.actor(r.TargetID).Temporary = TemporaryCovering, TemporaryCover
			s.Narrate(Narration{Kind: NarrateCovering, Actor: a.ID, Target: r.TargetID})
		}
	case "job-34-entry-2":
		_, err := s.ApplyHealing(&c.EffectContext, controlEffect(c.ActorID, 300, CategoryUntyped), rng)
		return err
	case "job-34-entry-6":
		r, err := s.ResolveEnemyTarget(c.TargetContext, controlSymbol(c.shift(), "group", CategoryMagic), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		if r.Resolved {
			power := s.protectiveGroupPower(c)
			if power > 100 {
				s.Narrate(Narration{Kind: NarrateAllyPower, Actor: c.ActorID})
			}
			_, err = s.ApplyDamage(&c.DamageContext, dualAgilityEffect(r.TargetID, power, CategoryMagic, true), rng)
		}
		return err
	default:
		return ErrUnsupportedEffect
	}
	return nil
}
