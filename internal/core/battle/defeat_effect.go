package battle

import (
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

// DefeatRewards composes the reward owner after native reset/equipment hooks.
// Validation is pure; Apply runs once per reached defeat, never on prevention.
type DefeatRewards struct {
	// AdjustRowEXP updates only the defeated row, before reset and credit
	// eligibility.
	AdjustRowEXP func(actor, target *LifetimeActor, partySize int) error
	Validate     func(*LifetimeState, TargetContext, string) error
	Apply        func(*LifetimeState, TargetContext, string) error
}

type DefeatContext struct {
	EquipmentResetContext
	ToolCategory ToolCategoryContext
	Rewards      *DefeatRewards
	FieldAtLoad  string
	// Fortress belongs to the field owner; the load snapshot and current anti
	// predicate are checked here only after the source reward reachability guard.
	Fortress *DefeatRewards
	strikes  int // Final strikes in progress, each inside the previous one.
}

// maxNestedStrikes rejects a chain of final strikes that would fell the same
// fallen members forever. A chain that can still end needs far fewer.
const maxNestedStrikes = 100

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
	if s.actor(targetID) == nil {
		return ErrInvalidParticipant
	}
	return nil
}

func (s *LifetimeState) validateDefeatRewards(c *DefeatContext, id string) error {
	if s.actor(c.ActorID).NPC || id == c.ActorID {
		return nil
	}
	if c.Rewards == nil || c.Rewards.Validate == nil || c.Rewards.Apply == nil {
		return ErrUnsupportedEffect
	}
	if err := c.Rewards.Validate(s, c.TargetContext, id); err != nil {
		return err
	}
	if id != "" && c.FieldAtLoad == "fortress" && s.Fields.AntiTurns == 0 {
		if c.Fortress == nil || c.Fortress.Validate == nil || c.Fortress.Apply == nil {
			return ErrUnsupportedEffect
		}
		return c.Fortress.Validate(s, c.TargetContext, id)
	}
	return nil
}

func lastStrikeAim(c *DefeatContext) (TargetContext, TargetEffect) {
	aim := c.TargetContext
	aim.symbolicConversion = true // The strike keeps only the picked name.
	return aim, TargetEffect{Payload: CallbackPayload{Symbol: "last_strike"}}
}

// strikeNobody is a final strike without a target. The original still rolls the
// damage, fells a blank name and credits that defeat, but no member is hit.
func (s *LifetimeState) strikeNobody(c *DefeatContext, power float64, rng random.Generator) error {
	s.Narrate(Narration{Kind: NarrateDamage, Amount: rollDamage(power, 0, false, 0, rng)}, Narration{Kind: NarrateDefeated})
	s.raiseDefeatGear("", 0)
	if s.actor(c.ActorID).NPC {
		return nil
	}
	if err := s.validateDefeatRewards(c, ""); err != nil {
		return err
	}
	return c.Rewards.Apply(s, c.TargetContext, "")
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
		aim, e := lastStrikeAim(c)
		var target TargetResolution
		if slices.Contains(c.PartyIDs, id) {
			target, err = s.ResolveEnemyTarget(aim, e, rng)
		} else if slices.Contains(c.EnemyIDs, id) {
			target, err = s.ResolvePartyTarget(aim, e, rng)
		}
		if err != nil {
			return r, err
		}
		applyStatusResources(s, target)
		s.Narrate(Narration{Kind: NarrateLastStrike, Target: id})
		power := float64(s.actor(id).Attack) * 1.5
		if target.TargetID == "" {
			if err := s.strikeNobody(c, power, rng); err != nil {
				return r, err
			}
		} else {
			damage := DamageContext{
				EffectContext: EffectContext{TargetContext: c.TargetContext},
				ToolCategory:  c.ToolCategory,
				// The hit comes from the holder; targeting and rewards still use the operation actor.
				Defeat:       c,
				strikeHolder: id,
			}
			if c.strikes == maxNestedStrikes {
				return r, ErrUnsupportedEffect
			}
			c.strikes++
			strike, err := s.ApplyToolDamage(&damage, target.TargetID, power, false, false, rng)
			c.strikes--
			if err != nil {
				return r, err
			}
			r.FinalStrike = &strike
		}
	}
	s.applyDefeatInheritance(c, id)
	if s.actor(c.ActorID).NPC || id == c.ActorID {
		return r, nil
	}
	if err := s.validateDefeatRewards(c, id); err != nil { // A strike's own defeats have no admission.
		return r, err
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
