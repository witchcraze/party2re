package battle

import (
	"maps"
	"slices"
)

func cloneCallbackContext(c CallbackContext) CallbackContext {
	originalDefeat := c.Defeat
	c.PartyIDs = slices.Clone(c.PartyIDs)
	c.EnemyIDs = slices.Clone(c.EnemyIDs)
	c.MemberOnlyIDs = slices.Clone(c.MemberOnlyIDs)
	c.PhantomEnemyIDs = slices.Clone(c.PhantomEnemyIDs)
	c.Arguments = slices.Clone(c.Arguments)
	c.Inspection = maps.Clone(c.Inspection)
	c.Invoke = nil
	c.rollbacks = nil
	if c.Assets != nil {
		assets := *c.Assets
		assets.HelperToolIDs = slices.Clone(assets.HelperToolIDs)
		assets.StoredTools = slices.Clone(assets.StoredTools)
		assets.StoredOutcomes = slices.Clone(assets.StoredOutcomes)
		if assets.HeldToolID != nil {
			held := *assets.HeldToolID
			assets.HeldToolID = &held
		}
		c.Assets = &assets
	}
	if c.Defeat != nil {
		defeat := *c.Defeat
		f := cloneCallbackContext(CallbackContext{TargetContext: defeat.TargetContext})
		defeat.TargetContext = f.TargetContext
		if defeat.RequesterLevel != nil {
			level := *defeat.RequesterLevel
			defeat.RequesterLevel = &level
		}
		if defeat.Seals != nil {
			seals := *defeat.Seals
			defeat.Seals = &seals
		}
		if defeat.Rewards != nil {
			rewards := *defeat.Rewards
			defeat.Rewards = &rewards
		}
		if defeat.Fortress != nil {
			fortress := *defeat.Fortress
			defeat.Fortress = &fortress
		}
		if defeat.Deaths != nil {
			deaths := *defeat.Deaths
			deaths.Defeat = &defeat
			defeat.Deaths = &deaths
		}
		c.Defeat = &defeat
	}
	if c.Status != nil {
		status := *c.Status
		f := cloneCallbackContext(CallbackContext{Damage: &DamageContext{EffectContext: status.EffectContext}})
		status.EffectContext = f.Damage.EffectContext
		if status.Defeat != nil {
			if status.Defeat == originalDefeat {
				status.Defeat = c.Defeat
			} else {
				status.Defeat = cloneCallbackContext(CallbackContext{Defeat: status.Defeat}).Defeat
			}
		}
		c.Status = &status
	}
	if c.Damage != nil {
		damage := *c.Damage
		if damage.Defeat != nil {
			if damage.Defeat == originalDefeat {
				damage.Defeat = c.Defeat
			} else {
				damage.Defeat = cloneCallbackContext(CallbackContext{Defeat: damage.Defeat}).Defeat
			}
		}
		damage.PartyIDs = slices.Clone(damage.PartyIDs)
		damage.EnemyIDs = slices.Clone(damage.EnemyIDs)
		damage.MemberOnlyIDs = slices.Clone(damage.MemberOnlyIDs)
		damage.PhantomEnemyIDs = slices.Clone(damage.PhantomEnemyIDs)
		if damage.RequesterLevel != nil {
			level := *damage.RequesterLevel
			damage.RequesterLevel = &level
		}
		if damage.End.DarknessDebit != nil {
			debit := *damage.End.DarknessDebit
			damage.End.DarknessDebit = &debit
		}
		c.Damage = &damage
	}
	return c
}

// callbackCopy isolates validation/projection branches while sharing immutable
// or copy-on-write actor metadata and nested history maps (RecordFirstUse and
// recordStoredTool copy on write; Abilities and ConsumedItems are clipped so
// appends never alias sibling branches).
func (s LifetimeState) callbackCopy() LifetimeState {
	s.npcResponse = nil
	s.Actors = slices.Clone(s.Actors)
	s.SkillBans = maps.Clone(s.SkillBans)
	for i := range s.Actors {
		a := &s.Actors[i]
		a.Abilities = slices.Clip(a.Abilities)
		a.ConsumedItems = slices.Clip(a.ConsumedItems)
	}
	s.rollbacks = nil
	return s
}

func (s LifetimeState) executionCopy() LifetimeState {
	copy := s
	copy.npcResponse = nil
	copy.Actors = slices.Clone(s.Actors)
	copy.SkillBans = maps.Clone(s.SkillBans)
	copy.SkillHistory = maps.Clone(s.SkillHistory)
	for id, history := range copy.SkillHistory {
		copy.SkillHistory[id] = maps.Clone(history)
	}
	copy.StoredToolHistory = maps.Clone(s.StoredToolHistory)
	for color, history := range copy.StoredToolHistory {
		copy.StoredToolHistory[color] = maps.Clone(history)
	}
	for i := range copy.Actors {
		copy.Actors[i] = copy.Actors[i].Clone()
	}
	copy.rollbacks = nil
	if s.npcResponse != nil {
		facts := *s.npcResponse
		facts.defeats = slices.Clone(facts.defeats)
		copy.npcResponse = &facts
	}
	return copy
}

// Clone isolates mutable encounter/template facts from validation copies.
func (actor LifetimeActor) Clone() LifetimeActor {
	a := &actor
	if a.HeldToolID != nil {
		held := *a.HeldToolID
		a.HeldToolID = &held
	}
	if a.NPCLoadout != nil {
		loadout := *a.NPCLoadout
		a.NPCLoadout = &loadout
	}
	if a.Custom != nil {
		custom := *a.Custom
		a.Custom = &custom
	}
	a.Abilities = slices.Clone(a.Abilities)
	a.ItemDefinitionIDs = slices.Clone(a.ItemDefinitionIDs)
	a.ConsumedItems = slices.Clone(a.ConsumedItems)
	a.JobHistory = maps.Clone(a.JobHistory)
	for id, sp := range a.JobHistory {
		if sp != nil {
			value := *sp
			a.JobHistory[id] = &value
		}
	}
	if a.Gear != nil {
		gear := *a.Gear
		a.Gear = &gear
		if gear.WeaponAttack != nil {
			value := *gear.WeaponAttack
			a.Gear.WeaponAttack = &value
		}
	}
	return actor
}
