package battle

import "github.com/witchcraze/party2re/internal/core/random"

// NPCJob503Variant reads the caster's HP when the table is built, before NPC
// start-of-action cures and poison.
func NPCJob503Variant(s *LifetimeState, f *CallbackContext) int {
	if a := s.actor(f.ActorID); a != nil && float64(a.HP) <= float64(a.MaxHP)*.75 {
		return 1
	}
	return 0
}

// npc503Side is `$#partys + 1`, the caster's side in the response frame.
func npc503Side(c *DamageContext) float64 { return float64(len(c.PartyIDs)) }

// NPCJob503Definition binds skill_503. The roster carries the stage payloads
// that しゅつげきめいれい summons from.
func NPCJob503Definition(id string, roster *RosterContext) CallbackDefinition {
	switch id {
	case "npc-job-503-position-0":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			for range 2 {
				if _, err := s.ApplyDamage(c, dualAgilityEffect("", 80+rng.Float64()*80*npc503Side(c), CategoryUntyped, true), rng); err != nil {
					return err
				}
			}
			return nil
		})
	case "npc-job-503-position-0-wounded":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			for range 2 {
				if _, err := s.ApplyAreaDamage(c, 120+rng.Float64()*100*npc503Side(c), CategoryUntyped, true, rng); err != nil {
					return err
				}
			}
			return nil
		})
	case "npc-job-503-position-1":
		return npcBody(applyNPCCruelRay)
	case "npc-job-503-position-2", "npc-job-503-position-2-wounded":
		power, reset := 1.4, false
		if id == "npc-job-503-position-2-wounded" {
			power, reset = 1.8, true
		}
		volley := func(a *LifetimeActor, c *DamageContext) TargetEffect {
			return dualAgilityEffect("", float64(a.Attack)*power*(1+npc503Side(c)*.1), CategoryPhysical, false)
		}
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			for range int(3 + rng.Float64()*3) {
				r, err := s.ApplyDamage(c, volley(s.actor(c.ActorID), c), rng)
				if err != nil {
					return err
				}
				// A guarded, missed or powerless hit returns no member to reset.
				if !reset || !r.Returned || r.TargetID == "" {
					continue
				}
				if err := s.applyDamageReset(c, r.TargetID, rng); err != nil {
					return err
				}
				c.Cursor = c.Defeat.Cursor
			}
			return nil
		})
	case "npc-job-503-position-3":
		return npcBody(applyNPCWideBarrier)
	case "npc-job-503-position-4":
		return npcBody(applyNPCMirrorShot)
	case "npc-job-503-position-5", "npc-job-503-position-6":
		return npcBody(func(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
			if roster == nil {
				return ErrUnsupportedEffect
			}
			child := *roster
			child.DamageContext = *c
			if err := s.validateEnemySummon(&child, id); err != nil {
				return err
			}
			if err := s.validateToolCursor(c.Cursor); err != nil {
				return err
			}
			if _, err := s.summonEnemy(&child, id, rng); err != nil {
				return err
			}
			if rng.Float64()*3 < 1 {
				if _, err := s.summonEnemy(&child, id, rng); err != nil {
					return err
				}
			}
			c.TargetContext = child.TargetContext
			// The source writes an unset `$y`: the request's leaked cursor,
			// or no member when nothing set it (the empty-key record).
			if a := s.actor(c.ActorID); float64(a.HP) <= float64(a.MaxHP)*.5 {
				if t := s.actor(c.Cursor.ActorID); t != nil {
					t.Temporary = TemporaryOneHitDefense
				}
			}
			return nil
		})
	}
	return CallbackDefinition{}
}

// applyNPCCruelRay dissolves each opponent's temporary effect without a line,
// then strikes, raises the caster's tension and takes recoil capped at 500.
func applyNPCCruelRay(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	for _, id := range c.EnemyIDs {
		s.actor(id).Temporary = ""
	}
	if _, err := s.ApplyAreaDamage(c, 300+rng.Float64()*150, CategoryUntyped, true, rng); err != nil {
		return err
	}
	a := s.actor(c.ActorID)
	if err := s.statTension(&c.EffectContext, a, false, rng); err != nil {
		return err
	}
	_, err := s.ApplyRecoil(&c.EffectContext, &c.End, min(float64(a.MaxHP)*.3, 500), rng)
	return err
}

var npc503Counters = [...]TemporaryEffect{TemporaryReflectAttack, TemporaryReflectMagic, TemporaryReflectBreath, TemporaryReflectDance}

// applyNPCWideBarrier braces every living member of the caster's side for two
// interceptions and gives each a random counter, dance included.
func applyNPCWideBarrier(s *LifetimeState, c *DamageContext, _ string, rng random.Generator) error {
	if _, err := s.ApplyPartyStat(&c.EffectContext, 1, CategoryUntyped, StatDefense, false, rng); err != nil {
		return err
	}
	if _, err := s.ApplyPartyHealing(&c.EffectContext, 700, CategoryUntyped, rng); err != nil {
		return err
	}
	for _, id := range c.PartyIDs {
		t := s.actor(id)
		if t.HP <= 0 {
			continue
		}
		t.Extended, t.ExtendedTurns = ExtendedInterception, 2
		t.Temporary = npc503Counters[int(rng.Float64()*float64(len(npc503Counters)))]
		s.Narrate(Narration{Kind: NarrateInterception, Target: id})
	}
	return nil
}

// applyNPCMirrorShot turns its pick's attack on every opponent; an unresolved
// pick ends it.
func applyNPCMirrorShot(s *LifetimeState, c *DamageContext, target string, rng random.Generator) error {
	pick, err := s.npcPick(c, controlSymbol(target, "mirror", CategoryUntyped), rng)
	if err != nil || pick == "" {
		return err
	}
	power := float64(int(float64(s.actor(pick).Attack)*.75 + 50*npc503Side(c)))
	_, err = s.ApplyAreaDamage(c, power, CategoryPhysical, true, rng)
	return err
}
