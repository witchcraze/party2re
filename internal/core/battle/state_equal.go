package battle

import (
	"maps"
	"slices"
)

func intPtrEqual(a, b *int) bool {
	if a == b {
		return true
	}
	return a != nil && b != nil && *a == *b
}

func stringPtrEqual(a, b *string) bool {
	if a == b {
		return true
	}
	return a != nil && b != nil && *a == *b
}

func stringSliceEqual(a, b []string) bool {
	return (a == nil) == (b == nil) && slices.Equal(a, b)
}

func stringIntMapEqual(a, b map[string]int) bool {
	return (a == nil) == (b == nil) && maps.Equal(a, b)
}

func nestedBoolMapEqual(a, b map[string]map[string]bool) bool {
	if (a == nil) != (b == nil) || len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || (va == nil) != (vb == nil) || !maps.Equal(va, vb) {
			return false
		}
	}
	return true
}

func jobHistoryEqual(a, b map[string]*int) bool {
	if (a == nil) != (b == nil) || len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || !intPtrEqual(va, vb) {
			return false
		}
	}
	return true
}

func gearStatsEqual(a, b *BattleGearStats) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.ArmorDefense == b.ArmorDefense &&
		a.WeaponWeight == b.WeaponWeight &&
		a.ArmorWeight == b.ArmorWeight &&
		a.WeaponID == b.WeaponID &&
		a.ArmorID == b.ArmorID &&
		a.AccessoryID == b.AccessoryID &&
		intPtrEqual(a.WeaponAttack, b.WeaponAttack)
}

func endProcessingEqual(a, b EndProcessing) bool {
	return a.ImmediateRiskCalls == b.ImmediateRiskCalls &&
		a.SkipPrefilter == b.SkipPrefilter &&
		intPtrEqual(a.DarknessDebit, b.DarknessDebit)
}

func targetContextEqual(a, b *TargetContext) bool {
	return a.ActorID == b.ActorID &&
		a.Command == b.Command &&
		a.Custom == b.Custom &&
		a.Item195Activated == b.Item195Activated &&
		a.PhantomTargetID == b.PhantomTargetID &&
		a.DefeatedStatus == b.DefeatedStatus &&
		a.sideSwapOriginID == b.sideSwapOriginID &&
		a.possessionOriginID == b.possessionOriginID &&
		a.symbolicConversion == b.symbolicConversion &&
		intPtrEqual(a.admissionBudget, b.admissionBudget) &&
		stringSliceEqual(a.PartyIDs, b.PartyIDs) &&
		stringSliceEqual(a.EnemyIDs, b.EnemyIDs) &&
		stringSliceEqual(a.MemberOnlyIDs, b.MemberOnlyIDs) &&
		stringSliceEqual(a.PhantomEnemyIDs, b.PhantomEnemyIDs)
}

func effectContextFactsEqual(a, b *EffectContext) bool {
	return a.DamageCalls == b.DamageCalls &&
		a.AreaDamageCalls == b.AreaDamageCalls &&
		a.HealCalls == b.HealCalls &&
		a.PartyHealCalls == b.PartyHealCalls &&
		a.TensionCalls == b.TensionCalls &&
		a.Item185Activated == b.Item185Activated &&
		a.BowEffect == b.BowEffect &&
		a.AdditionalEffect == b.AdditionalEffect &&
		a.ActorNPC == b.ActorNPC &&
		intPtrEqual(a.RequesterLevel, b.RequesterLevel) &&
		targetContextEqual(&a.TargetContext, &b.TargetContext)
}

func statusContextFactsEqual(a, b *StatusContext) bool {
	return effectContextFactsEqual(&a.EffectContext, &b.EffectContext)
}

func npcResponseEqual(a, b *npcResponseFacts) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.effects.Damage != nil || b.effects.Damage != nil || a.effects.targetResources != nil || b.effects.targetResources != nil {
		return false
	}
	return (a.defeats == nil) == (b.defeats == nil) &&
		slices.Equal(a.defeats, b.defeats) &&
		endProcessingEqual(a.end, b.end) &&
		effectContextFactsEqual(&a.effects, &b.effects)
}

func narrationSliceEqual(a, b []Narration) bool {
	if (a == nil) != (b == nil) || len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := &a[i], &b[i]
		if x.Kind != y.Kind || x.Actor != y.Actor || x.Target != y.Target ||
			x.Amount != y.Amount || x.Item != y.Item || x.Stat != y.Stat ||
			x.Category != y.Category || x.Status != y.Status || x.Job != y.Job ||
			x.Name != y.Name || x.Field != y.Field {
			return false
		}
		if (x.Stats == nil) != (y.Stats == nil) || (x.Stats != nil && *x.Stats != *y.Stats) {
			return false
		}
		if (x.Reward == nil) != (y.Reward == nil) || (x.Reward != nil && *x.Reward != *y.Reward) {
			return false
		}
	}
	return true
}

func rollbacksEqual(a, b *[]func()) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	sa, sb := *a, *b
	if (sa == nil) != (sb == nil) || len(sa) != len(sb) {
		return false
	}
	for i := range sa {
		if sa[i] != nil || sb[i] != nil {
			return false
		}
	}
	return true
}

func lifetimeActorEqual(a, b *LifetimeActor) bool {
	// Compare frequently mutating fields first for fast rejection.
	if a.HP != b.HP || a.MP != b.MP || a.CMP != b.CMP ||
		a.Status != b.Status || a.Tension != b.Tension ||
		a.Defense != b.Defense || a.Attack != b.Attack || a.Agility != b.Agility ||
		a.Temporary != b.Temporary || a.Extended != b.Extended || a.ExtendedTurns != b.ExtendedTurns ||
		a.Banished != b.Banished || a.MaxHP != b.MaxHP || a.MaxMP != b.MaxMP || a.MaxCMP != b.MaxCMP ||
		a.ID != b.ID || a.Name != b.Name || a.TeamID != b.TeamID ||
		a.BaseStats != b.BaseStats || a.OverLevel != b.OverLevel ||
		a.Icon != b.Icon || a.ExperienceReward != b.ExperienceReward || a.GoldReward != b.GoldReward ||
		a.Jobs != b.Jobs || a.OriginalJobs != b.OriginalJobs || a.WeaponSeal != b.WeaponSeal ||
		a.NPC != b.NPC || a.EncounterIdentity != b.EncounterIdentity || a.SpeciesID != b.SpeciesID ||
		a.RosterIdentity != b.RosterIdentity || a.RosterDetached != b.RosterDetached ||
		a.PuppetOf != b.PuppetOf || a.SummonForm != b.SummonForm || a.CrystalReward != b.CrystalReward ||
		a.Curse != b.Curse || a.Hit != b.Hit || a.Face != b.Face ||
		a.CMPCharge != b.CMPCharge || a.CMPNeedCharge != b.CMPNeedCharge ||
		a.CrystalDropped != b.CrystalDropped || a.CrystalDropRolled != b.CrystalDropRolled {
		return false
	}
	if (a.NPCLoadout == nil) != (b.NPCLoadout == nil) || (a.NPCLoadout != nil && *a.NPCLoadout != *b.NPCLoadout) {
		return false
	}
	if (a.Custom == nil) != (b.Custom == nil) || (a.Custom != nil && *a.Custom != *b.Custom) {
		return false
	}
	return stringPtrEqual(a.HeldToolID, b.HeldToolID) &&
		gearStatsEqual(a.Gear, b.Gear) &&
		stringSliceEqual(a.Abilities, b.Abilities) &&
		stringSliceEqual(a.ItemDefinitionIDs, b.ItemDefinitionIDs) &&
		(a.ConsumedItems == nil) == (b.ConsumedItems == nil) && slices.Equal(a.ConsumedItems, b.ConsumedItems) &&
		jobHistoryEqual(a.JobHistory, b.JobHistory)
}

func lifetimeStateEqual(a, b *LifetimeState) bool {
	if (a.Actors == nil) != (b.Actors == nil) || len(a.Actors) != len(b.Actors) ||
		a.Fields != b.Fields ||
		a.DroppedCrystals != b.DroppedCrystals ||
		a.SpecialBossField != b.SpecialBossField ||
		a.RosterSequence != b.RosterSequence {
		return false
	}
	for i := range a.Actors {
		if !lifetimeActorEqual(&a.Actors[i], &b.Actors[i]) {
			return false
		}
	}
	return stringIntMapEqual(a.SkillBans, b.SkillBans) &&
		nestedBoolMapEqual(a.SkillHistory, b.SkillHistory) &&
		nestedBoolMapEqual(a.StoredToolHistory, b.StoredToolHistory) &&
		stringSliceEqual(a.RetainedEnemyIDs, b.RetainedEnemyIDs) &&
		npcResponseEqual(a.npcResponse, b.npcResponse) &&
		narrationSliceEqual(a.narration, b.narration) &&
		rollbacksEqual(a.rollbacks, b.rollbacks)
}
