package battle

import (
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

// DefeatRewards composes the reward owner after native reset/equipment hooks.
// Validation is pure; Apply runs once per reached defeat, never on prevention.
type DefeatRewards struct {
	// AdjustRowEXP updates only the defeated row, before reset and credit
	// eligibility. Admission runs the same calculation on an isolated copy.
	AdjustRowEXP func(actor, target *LifetimeActor, partySize int) error
	Validate     func(*LifetimeState, TargetContext, string) error
	Apply        func(*LifetimeState, TargetContext, string) error
	// Project describes combat scalar changes on a validation copy, without
	// external effects/RNG. Nil means combat-neutral rewards; ordered fortress
	// continuations require an explicit projection from their field owner.
	// Return every conservative continuation, including healing's independent
	// lower/upper HP bounds. A single lower bound can hide surviving paths.
	Project func(*LifetimeState, TargetContext, string) ([]LifetimeState, error)
}

type DefeatContext struct {
	EquipmentResetContext
	ToolCategory ToolCategoryContext
	Rewards      *DefeatRewards
	FieldAtLoad  string
	// Fortress belongs to the field owner; the load snapshot and current anti
	// predicate are checked here only after the source reward reachability guard.
	Fortress *DefeatRewards
}

type DefeatResult struct {
	Prevented, Defeated, RewardsReached bool
	FinalStrike                         *EffectApplication
}

func (s *LifetimeState) ValidateDefeat(c *DefeatContext, targetID string, rng random.Generator) error {
	if s == nil || c == nil {
		return ErrInvalidRequest
	}
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	_, err := s.projectDefeatContinuation(c, targetID, rng, map[string]bool{}, false)
	return err
}

func (s *LifetimeState) defeatStrikeCandidates(c *DefeatContext, id string, rng random.Generator) ([]TargetEffect, error) {
	e := TargetEffect{Payload: CallbackPayload{Symbol: "last_strike"}}
	if slices.Contains(c.EnemyIDs, id) {
		if err := s.validatePartyTarget(c.TargetContext, e, rng); err != nil {
			return nil, err
		}
		return s.partyTargetCandidates(c.TargetContext, e, nil), nil
	}
	converted, _, err := s.actor(c.ActorID).ConvertEnemyCategory(c.TargetContext, e)
	if err != nil {
		return nil, err
	}
	// Source still calls tool damage after a missing helper result. The
	// resulting empty-record defeat is not a represented participant.
	if len(c.EnemyIDs) == 0 {
		return nil, ErrUnsupportedEffect
	}
	if s.actor(c.ActorID).Status != StatusConfusion {
		for _, enemy := range c.EnemyIDs {
			if s.actor(enemy).HP <= 0 {
				return nil, ErrUnsupportedEffect
			}
		}
	}
	return s.damageCandidates(&DamageContext{EffectContext: EffectContext{TargetContext: c.TargetContext}}, converted), nil
}

// ApplyDefeat composes revival, row EXP, reset, final strike/inheritance,
// credit eligibility, rewards and fortress.
// The caller's transaction owns rollback on an external callback failure.
func (s *LifetimeState) ApplyDefeat(c *DefeatContext, targetID string, rng random.Generator) (DefeatResult, error) {
	if err := s.ValidateDefeat(c, targetID, rng); err != nil {
		return DefeatResult{}, err
	}
	return s.applyDefeat(c, targetID, c.ActorID, rng)
}

func (s *LifetimeState) applyDefeat(c *DefeatContext, id, killerID string, rng random.Generator) (DefeatResult, error) {
	r := DefeatResult{}
	auto := AutomaticRevivalContext{TargetContext: c.TargetContext, Reset: func(id string) error { return s.ApplyEquipmentReset(&c.EquipmentResetContext, id, rng) }}
	revival, err := s.ApplyAutomaticRevival(&auto, id, rng)
	if err != nil || revival.Prevented {
		r.Prevented = revival.Prevented
		return r, err
	}
	if err := s.adjustDefeatRowEXP(c, id); err != nil {
		return r, err
	}
	a := s.actor(id)
	tmp := a.Temporary
	status := a.Status
	a.HP = 0
	if err := s.ApplyEquipmentReset(&c.EquipmentResetContext, id, rng); err != nil {
		return r, err
	}
	a = s.actor(id)
	if tmp == TemporaryDeathMark {
		a.Temporary = tmp
	}
	r.Defeated = true
	if s.npcResponse != nil {
		s.npcResponse.defeats = append(s.npcResponse.defeats, NPCDefeat{TargetID: id, KillerID: killerID})
	}
	if hasItem(a.ItemDefinitionIDs, "item-212") {
		e := TargetEffect{Payload: CallbackPayload{Symbol: "last_strike"}}
		var target TargetResolution
		if slices.Contains(c.PartyIDs, id) {
			target, err = s.ResolveEnemyTarget(c.TargetContext, e, rng)
		} else if slices.Contains(c.EnemyIDs, id) {
			target, err = s.ResolvePartyTarget(c.TargetContext, e, rng)
		}
		if err != nil {
			return r, err
		}
		if !target.Resolved {
			return r, ErrUnsupportedEffect
		}
		applyStatusResources(s, target)
		s.Narrate(Narration{Kind: NarrateLastStrike, Target: id})
		damage := DamageContext{
			EffectContext: EffectContext{TargetContext: c.TargetContext},
			ToolCategory:  c.ToolCategory,
			// The hit comes from the holder; targeting and rewards still use the operation actor.
			Defeat:       c,
			strikeHolder: id,
		}
		strike, err := s.ApplyToolDamage(&damage, target.TargetID, float64(s.actor(id).Attack)*1.5, false, false, rng)
		if err != nil {
			return r, err
		}
		r.FinalStrike = &strike
	}
	s.applyDefeatInheritance(c, id)
	if s.actor(c.ActorID).NPC || id == c.ActorID {
		return r, nil
	}
	targets := c.TargetContext
	targets.DefeatedStatus = status
	if err := c.Rewards.Apply(s, targets, id); err != nil {
		return r, err
	}
	r.RewardsReached = true
	if c.FieldAtLoad == "fortress" && s.Fields.AntiTurns == 0 {
		if err := c.Fortress.Apply(s, c.TargetContext, id); err != nil {
			return r, err
		}
	}
	return r, nil
}

func (s *LifetimeState) adjustDefeatRowEXP(c *DefeatContext, id string) error {
	if c.Rewards == nil || c.Rewards.AdjustRowEXP == nil {
		return nil
	}
	return c.Rewards.AdjustRowEXP(s.actor(c.ActorID), s.actor(id), len(c.PartyIDs))
}

func (s *LifetimeState) applyDefeatInheritance(c *DefeatContext, id string) {
	for side, ids := range [][]string{c.PartyIDs, c.EnemyIDs} {
		if len(ids) == 0 || s.actor(id).TeamID != s.actor(ids[0]).TeamID {
			continue
		}
		for _, other := range ids {
			member := s.actor(other)
			if other == id || !hasItem(member.ItemDefinitionIDs, "item-212") {
				continue
			}
			s.Narrate(Narration{Kind: NarrateInheritAnger, Actor: other, Target: id})
			member.Attack += 100
			member.Defense += 100
			member.Agility += 100
			if side == 0 {
				member.Attack = min(999, member.Attack)
				member.Defense = min(999, member.Defense)
				member.Agility = min(999, member.Agility)
			}
		}
	}
}
