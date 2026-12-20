package battle

import "github.com/witchcraze/party2re/internal/core/random"

// DuelCrownContext carries operation facts; descendant hooks share the existing
// damage owner's admission contract. Arguments belong to the invocation frame.
type DuelCrownContext struct {
	DamageContext
	Arguments
}

// DuelCrownEntries preserves the six positions at _skill.cgi:5594–5720.
func DuelCrownEntries() []CallbackEntry {
	return []CallbackEntry{
		{ID: "job-74-entry-0", Name: "provoke", RequiredSP: 10},
		{ID: "job-74-entry-1", Name: "buckler", RequiredSP: 30, MPCost: 2},
		{ID: "job-74-entry-2", Name: "duel", RequiredSP: 50, MPCost: 10},
		{ID: "job-74-entry-3", Name: "neutral-charge", RequiredSP: 70, MPCost: 40},
		{ID: "job-74-entry-4", Name: "verdict", RequiredSP: 120, MPCost: 14},
		{ID: "job-74-entry-5", Name: "crown-flurry", RequiredSP: 150, MPCost: 45},
	}
}

// ApplyDuelCrown executes intrinsic bodies. Listed costs belong to the outer
// command; delegated/random invocations keep their existing cost semantics.
func (s *LifetimeState) ApplyDuelCrown(c *DuelCrownContext, id string, rng random.Generator) error {
	if err := s.ValidateDuelCrown(c, id, rng); err != nil {
		return err
	}
	defer s.ownTargetResources(&c.EffectContext)()
	a := s.actor(c.ActorID)
	switch id {
	case "job-74-entry-0":
		for _, memberID := range s.appendMemberIDs(nil) {
			member := s.actor(memberID)
			if member.HP <= 0 || member.ID == c.ActorID || rng.Float64()*2 < 1 {
				continue
			}
			if err := s.statTension(&c.EffectContext, member, false, rng); err != nil {
				return err
			}
		}
	case "job-74-entry-1":
		a.Temporary = TemporaryReduceAttack
		s.Narrate(Narration{Kind: NarrateFortified, Target: c.ActorID})
	case "job-74-entry-2":
		return s.applyDuel(c, rng)
	case "job-74-entry-3":
		_, err := s.ApplyAreaDamage(&c.DamageContext, 150, CategoryUntyped, true, rng)
		return err
	case "job-74-entry-4":
		if rng.Float64()*3 < 1 {
			a.Temporary = TemporaryRevival
			s.Narrate(Narration{Kind: NarrateThumb, Amount: 1}, Narration{Kind: NarrateAngelGuard, Target: c.ActorID})
		} else {
			a.Status = []StatusEffect{StatusDeadlyPoison, StatusDofuu}[int(rng.Float64()*2)]
			a.Tension = 1
			s.Narrate(Narration{Kind: NarrateThumb}, Narration{Kind: NarrateStatus, Target: c.ActorID, Status: string(a.Status)})
		}
	case "job-74-entry-5":
		return s.applyCrownFlurry(c, rng)
	}
	return nil
}

func (s *LifetimeState) applyDuel(c *DuelCrownContext, rng random.Generator) error {
	r, err := s.ResolveEnemyTarget(c.TargetContext, TargetEffect{TargetID: c.shift(), Payload: CallbackPayload{Symbol: "duel"}}, rng)
	if err != nil {
		return err
	}
	if c.targetResources != nil {
		c.targetResources(r)
	}
	target := ""
	if r.Resolved {
		target = r.TargetID
	}
	if s.actor(target) == nil {
		// The source indexes members by enemy count; rand(0) still draws rand(1).
		members := s.appendMemberIDs(nil)
		i := int(rng.Float64() * float64(max(1, len(c.EnemyIDs))))
		if i >= len(members) {
			return nil
		}
		target = members[i]
	}
	actor := c.ActorID
	a, t := s.actor(actor), s.actor(target)
	actorHP, targetHP, attack := a.HP, t.HP, a.Attack
	a.Attack = int(float64(attack) * 1.1)
	s.Narrate(Narration{Kind: NarrateDuel, Actor: actor, Target: target})
	restored := false
	defer func() {
		if !restored {
			s.actor(actor).Attack = attack
		}
	}()
	for range 2 {
		s.Narrate(Narration{Kind: NarrateDuelStrike, Actor: actor})
		if _, err := s.applyNormalStrike(&c.DamageContext, target, rng); err != nil {
			return err
		}
		if s.actor(actor).HP <= 0 || s.actor(target).HP <= 0 {
			break
		}
		s.Narrate(Narration{Kind: NarrateDuelStrike, Actor: target})
		if err := s.duelReply(c, target, actor, rng); err != nil {
			return err
		}
		if s.actor(actor).HP <= 0 || s.actor(target).HP <= 0 {
			break
		}
	}
	a, t = s.actor(actor), s.actor(target)
	a.Attack, restored = attack, true
	outcome, crowned := NarrateDuelLost, false
	switch {
	case a.HP <= 0:
		t.HP = targetHP
	case t.HP <= 0:
		a.HP, outcome, crowned = actorHP, NarrateDuelWon, true
	case targetHP-t.HP > actorHP-a.HP:
		a.HP, outcome = actorHP, NarrateDuelWon
		crowned = rng.Float64()*4 < 1
	case actorHP-a.HP > targetHP-t.HP:
		t.HP = targetHP
	default:
		a.HP, t.HP, outcome = actorHP, targetHP, NarrateDuelDraw
	}
	s.Narrate(Narration{Kind: outcome, Actor: actor})
	if crowned {
		if _, err := s.ApplyStatUp(&c.EffectContext, TargetEffect{TargetID: actor, Payload: CallbackPayload{Number: .2}}, StatAttack, rng); err != nil {
			return err
		}
		a = s.actor(actor)
		a.Extended, a.ExtendedTurns = ExtendedCrown, 5
		s.Narrate(Narration{Kind: NarrateCrowned, Actor: actor})
	}
	return nil
}

func (s *LifetimeState) duelReply(c *DuelCrownContext, actor, target string, rng random.Generator) error {
	original, npc := c.TargetContext, c.ActorNPC
	c.TargetContext = duelReplyContext(original, actor)
	c.ActorNPC = s.actor(actor).NPC
	defer func() {
		original.Item195Activated = c.Item195Activated
		c.TargetContext, c.ActorNPC = original, npc
	}()
	_, err := s.applyNormalStrike(&c.DamageContext, target, rng)
	return err
}

func duelReplyContext(c TargetContext, actor string) TargetContext {
	c.sideSwapOriginID, c.ActorID = c.ActorID, actor
	c.PartyIDs, c.EnemyIDs = c.EnemyIDs, c.PartyIDs
	return c
}

func (s *LifetimeState) applyCrownFlurry(c *DuelCrownContext, rng random.Generator) error {
	count, target := 3, ""
	if s.actor(c.ActorID).Extended == ExtendedCrown {
		count, target = 6, c.shift()
	}
	coefficient := .9
	for hit := 1; hit <= count; hit++ {
		a := s.actor(c.ActorID)
		if a.HP <= 0 {
			break
		}
		r, err := s.ApplyDamage(&c.DamageContext, TargetEffect{TargetID: target, Payload: CallbackPayload{Number: float64(a.Attack) * coefficient}, Category: CategoryPhysical}, rng)
		if err != nil {
			return err
		}
		if r.Returned && r.TargetID != "" {
			coefficient *= 1 + rng.Float64()*.1
			if rng.Float64()*2 < 1 && hit <= 3 && s.actor(c.ActorID).Extended != ExtendedCrown {
				count++
			}
			if rng.Float64()*3 < 1 {
				if _, err := s.ApplyRecoil(&c.EffectContext, &c.End, float64(s.actor(c.ActorID).Attack)*.075*coefficient, rng); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
