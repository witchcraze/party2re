package http

import (
	"slices"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Kinds of a log part. An ailment is bad and a boost good for whoever it befalls.
const (
	partPlain    = "plain"
	partDamage   = "damage"
	partRecovery = "recovery"
	partAilment  = "ailment"
	partBoost    = "boost"
	partReward   = "reward"
)

// PlaceLogPart is a stretch of a log line that tells one kind of event.
type PlaceLogPart struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// runParts builds a line out of parts; neighbours of one kind are one part.
type runParts []PlaceLogPart

func (p *runParts) add(kind, text string) {
	if text == "" {
		return
	}
	if n := len(*p); n > 0 && (*p)[n-1].Kind == kind {
		(*p)[n-1].Text += text
		return
	}
	if kind != partPlain {
		// A part begins at its first word, so a mark before it stands on the word's line.
		words := strings.TrimLeft(text, " \n")
		p.add(partPlain, text[:len(text)-len(words)])
		if words == "" {
			return
		}
		text = words
	}
	*p = append(*p, PlaceLogPart{Kind: kind, Text: text})
}

// narrate adds battle narration facts in order.
func (p *runParts) narrate(facts []runhost.LoggedNarration) {
	for i, f := range facts {
		// These open a new line after earlier $npc_com text (_battle.cgi:250,375).
		if i > 0 && (f.Kind == corebattle.NarrateMonsterRose || f.Kind == corebattle.NarrateStockLevelUp) {
			p.add(partPlain, "\n")
		}
		p.add(runPartKind(f), runNarrationFact(f))
	}
}

func (p runParts) text() string {
	var text strings.Builder
	for _, part := range p {
		text.WriteString(part.Text)
	}
	return text.String()
}

// published is nil for a line that tells no kind of event, such as speech.
func (p runParts) published() []PlaceLogPart {
	if !slices.ContainsFunc(p, func(part PlaceLogPart) bool { return part.Kind != partPlain }) {
		return nil
	}
	return p
}

// runBadEffect tells the effects that harm whoever has them.
func runBadEffect(v string) bool {
	return runStatusLabels[v] != "" || v == string(corebattle.TemporaryDouble) || v == string(corebattle.TemporaryDeathMark)
}

// runPartKind sorts every narration fact by what it tells, never by its words.
// TestBattleEffectsNarrate requires each kind to be listed.
func runPartKind(f runhost.LoggedNarration) string {
	switch f.Kind {
	// The end of an effect.
	case corebattle.NarrateAbsorbed, corebattle.NarrateArrowLight, corebattle.NarrateBurntOut, corebattle.NarrateEffectReleased, corebattle.NarrateMelted:
		if runBadEffect(f.Status) {
			return partRecovery
		}
		return partAilment

	case corebattle.NarrateAllTemporary:
		if runBadEffect(f.Status) {
			return partAilment
		}
		return partBoost

	case corebattle.NarrateDamage, corebattle.NarrateStatusDamage, corebattle.NarrateRecoil,
		corebattle.NarrateHPQuartered, corebattle.NarrateHPOffered, corebattle.NarrateLifeLost, corebattle.NarrateAllDying:
		return partDamage

	case corebattle.NarrateHealed, corebattle.NarrateFullRecovery, corebattle.NarrateAllHealed, corebattle.NarrateTimeRewound,
		corebattle.NarrateAbsorbMP, corebattle.NarrateMPGiven,
		corebattle.NarrateHitRestored, corebattle.NarrateHitRecovered, corebattle.NarrateComposed,
		corebattle.NarrateStatusCured, corebattle.NarrateSealCured, corebattle.NarrateParalysisCured, corebattle.NarrateWoke,
		corebattle.NarrateChainFreed, corebattle.NarrateConfusionCured, corebattle.NarratePoisonCured, corebattle.NarrateCurseWeakened,
		corebattle.NarrateRevival, corebattle.NarrateBackToLife, corebattle.NarrateResetRevival, corebattle.NarrateRevived,
		corebattle.NarrateUndying, corebattle.NarrateRevivalSpaced, corebattle.NarrateRevivedPlain,
		dungeon.NarrateRemedyBrewed:
		return partRecovery

	case corebattle.NarrateStatDown, corebattle.NarrateStatLowered, corebattle.NarrateWeakened, corebattle.NarrateBlindfold,
		corebattle.NarrateStatus, corebattle.NarrateStatusBecame, corebattle.NarrateAllStatus, corebattle.NarrateConfusionOnset,
		corebattle.NarrateSealed, corebattle.NarrateImmobile, corebattle.NarrateParalyzed, corebattle.NarrateAsleep, corebattle.NarrateConfused,
		corebattle.NarrateStumble, corebattle.NarrateNetted, corebattle.NarrateGag, corebattle.NarrateBlownKiss, corebattle.NarrateLured,
		corebattle.NarrateDangerousPlay, corebattle.NarrateLaughing, corebattle.NarrateFellAsleep, corebattle.NarrateFrenzied,
		corebattle.NarrateReckless, corebattle.NarrateDoused, corebattle.NarrateAllHeavy,
		corebattle.NarrateFrog, corebattle.NarrateSnowman, corebattle.NarratePuppetMade,
		corebattle.NarrateGearSealed, corebattle.NarrateArmorSealed, corebattle.NarrateWeaponSealed,
		corebattle.NarrateCursed, corebattle.NarrateCurseReturned, corebattle.NarrateDeathMark, corebattle.NarrateSoulMarked,
		corebattle.NarrateDispel, corebattle.NarrateEffectsErased,
		corebattle.NarrateCalmed, corebattle.NarrateTensionReset, corebattle.NarrateTensionDrop,
		corebattle.NarrateDefeated, corebattle.NarrateDied, corebattle.NarrateFell, corebattle.NarrateFelled, corebattle.NarrateExhausted,
		corebattle.NarrateSelfDestruct, corebattle.NarrateLifeOffered, corebattle.NarrateBanished,
		dungeon.NarrateGoldLost:
		return partAilment

	case corebattle.NarrateStatUp, corebattle.NarrateTension, corebattle.NarrateBecame, corebattle.NarrateMirrorShare,
		corebattle.NarrateDefenseStance, corebattle.NarrateGolemGuard, corebattle.NarrateMagicWall, corebattle.NarrateMagicWalled,
		corebattle.NarrateMagicLight, corebattle.NarrateMysticLight, corebattle.NarrateMysticWind, corebattle.NarrateGentleLight,
		corebattle.NarrateRevivalHerb, corebattle.NarrateBraced, corebattle.NarrateGuardStance, corebattle.NarrateFortified,
		corebattle.NarrateLight, corebattle.NarrateMagicProof, corebattle.NarrateCounterStance, corebattle.NarrateTailwind,
		corebattle.NarrateAngelGuard, corebattle.NarrateRainbowGuard, corebattle.NarrateCovering, corebattle.NarrateStandGuard,
		corebattle.NarrateParryStance, corebattle.NarrateDreadStance, corebattle.NarrateHelperBraced, corebattle.NarrateMimic,
		corebattle.NarrateSpecialThread, corebattle.NarrateLotusLeaf, corebattle.NarrateShield, corebattle.NarrateBlackMist, corebattle.NarrateFading,
		corebattle.NarrateAwakened, corebattle.NarrateInterception, corebattle.NarrateIncense, corebattle.NarrateSoulPurified,
		corebattle.NarrateWarGod, corebattle.NarrateEnlightened, corebattle.NarrateTrance, corebattle.NarrateSpirited, corebattle.NarrateBowDrawn,
		corebattle.NarrateMagicSword, corebattle.NarrateDeathAura, corebattle.NarrateFiredUp, corebattle.NarrateCrowned,
		corebattle.NarrateWeaponShine, corebattle.NarrateAllyPower, corebattle.NarrateAttackSpread, corebattle.NarrateInheritAnger,
		corebattle.NarrateDragonForm, corebattle.NarrateMolted, corebattle.NarrateCloneMade, corebattle.NarratePhantomMade:
		return partBoost

	case corebattle.NarrateGoldBlessed, corebattle.NarrateEXPBlessed, corebattle.NarrateEarned, corebattle.NarrateTryEarned,
		corebattle.NarrateMonsterJoined, corebattle.NarrateMonsterBookCompleted, corebattle.NarrateMonsterBookRegistered,
		corebattle.NarrateLevelUp, corebattle.NarrateStockLevelUp, corebattle.NarrateStatGrowth, corebattle.NarrateSkillLearned,
		corebattle.NarrateRecordRaised, corebattle.NarrateGoldGained, corebattle.NarratePickedUp,
		dungeon.NarrateGoldFound, dungeon.NarrateKeyFound, dungeon.NarrateTombKey:
		return partReward

	case corebattle.NarrateCritical, corebattle.NarrateFollowUp, corebattle.NarrateTensionMax, corebattle.NarrateTensionBound, corebattle.NarrateCover,
		corebattle.NarrateReflect, corebattle.NarrateParry, corebattle.NarrateParryFailed, corebattle.NarrateNullify, corebattle.NarratePhantom,
		corebattle.NarratePhantomCatch, corebattle.NarratePhantomSway, corebattle.NarrateSelfAttack, corebattle.NarrateGuard, corebattle.NarrateMiss,
		corebattle.NarrateItemGlow, corebattle.NarrateCounter, corebattle.NarrateMeteor, corebattle.NarrateDeathImmune, corebattle.NarrateShieldRaise,
		corebattle.NarrateDodged, corebattle.NarrateRageCleared, corebattle.NarrateStatCapped, corebattle.NarrateStatBound, corebattle.NarrateStatFloored,
		corebattle.NarrateNoEffect, corebattle.NarrateRevivalFailed, corebattle.NarrateLifeDance, corebattle.NarrateRebirthFlame, corebattle.NarrateToolUsed,
		corebattle.NarrateToolDrawn, corebattle.NarrateAgilityReset, corebattle.NarrateRegret, corebattle.NarrateHurled, corebattle.NarrateHelperVanish,
		corebattle.NarrateHelperJoined, corebattle.NarrateHelperFailed, corebattle.NarrateEnemyAppeared, corebattle.NarrateNothing, corebattle.NarrateScrollImage,
		corebattle.NarrateFormFailed, corebattle.NarrateTransformed, corebattle.NarrateJobMemory, corebattle.NarrateTravelInto, corebattle.NarrateTravelInvited,
		corebattle.NarrateTravelReached, corebattle.NarrateTravelSky, corebattle.NarrateKeyRaised, corebattle.NarrateWingThrown, corebattle.NarrateErased,
		corebattle.NarrateWarped, corebattle.NarrateItemShattered, corebattle.NarrateItemShine, corebattle.NarrateItemEerie, corebattle.NarrateLastStrike,
		corebattle.NarrateMonsterRose, corebattle.NarrateMonsterTurnedAway, corebattle.NarrateSkillOrb, corebattle.NarrateStageAdvanced, corebattle.NarratePathAhead, corebattle.NarrateWorldDarkened,
		corebattle.NarrateChallengeStarted, corebattle.NarrateResealed, corebattle.NarrateReappeared, corebattle.NarrateItemRadiant, corebattle.NarrateItemActivated,
		corebattle.NarrateFrenzyStrike, corebattle.NarrateFieldExpired, corebattle.NarrateAntiFieldEnded, corebattle.NarrateInspectContent, corebattle.NarrateInspectBox,
		corebattle.NarrateInspectScent, corebattle.NarrateInspectStats, corebattle.NarrateInspectValue, corebattle.NarrateInspectCharacter, corebattle.NarrateSearchFound,
		corebattle.NarrateSearchMissing, corebattle.NarrateDeathRoulette, corebattle.NarrateFatBird, corebattle.NarrateBirdKick, corebattle.NarrateHealingWind,
		corebattle.NarrateGuardWall, corebattle.NarrateRubyLight, corebattle.NarrateMegaFlare, corebattle.NarrateAllDispelled, corebattle.NarrateSlot,
		corebattle.NarrateDice, corebattle.NarrateResisted, corebattle.NarratePuppet, corebattle.NarrateCosmic, corebattle.NarrateTimeFlowed,
		corebattle.NarrateAntlion, corebattle.NarrateRainbow, corebattle.NarrateJoke, corebattle.NarrateDarkness, corebattle.NarrateFollowThrough,
		corebattle.NarrateCloneDamage, corebattle.NarrateCloneStatus, corebattle.NarrateOrder, corebattle.NarrateHelperFled, corebattle.NarrateMerged,
		corebattle.NarrateMultiplied, corebattle.NarrateGhostFlood, corebattle.NarrateHaunted, corebattle.NarrateChantFailed, corebattle.NarrateHPReversed,
		corebattle.NarrateDuel, corebattle.NarrateDuelStrike, corebattle.NarrateDuelWon, corebattle.NarrateDuelLost, corebattle.NarrateDuelDraw,
		corebattle.NarrateThumb, corebattle.NarratePierced, corebattle.NarrateDance, corebattle.NarrateSharpDance, corebattle.NarrateBurnAll,
		corebattle.NarrateLibrary, corebattle.NarrateNoReaction, corebattle.NarrateToolBought, corebattle.NarrateToolUnaffordable, corebattle.NarratePassageFound,
		corebattle.NarratePassageMissing, corebattle.NarrateMisfired, corebattle.NarrateBlownAway, corebattle.NarrateTreasureScented, corebattle.NarrateNoTreasure,
		corebattle.NarrateTimeMoves, corebattle.NarrateFormShifted, corebattle.NarrateFormReverted, corebattle.NarrateNothingAtAll, corebattle.NarrateBookReturned,
		corebattle.NarrateEscaped, corebattle.NarrateHatched, corebattle.NarrateShadowDance, corebattle.NarrateIllusionDispelled, corebattle.NarrateThoughtsCollapsed,
		corebattle.NarrateBarrierBlown, corebattle.NarrateNewWorld, corebattle.NarrateWorldCracked, corebattle.NarrateBarrierCut, corebattle.NarrateMaelstrom,
		corebattle.NarratePhantomFailed, corebattle.NarrateVanished, corebattle.NarrateSnowfall, corebattle.NarrateGoddessDescends, corebattle.NarrateIceVanished,
		corebattle.NarrateNetScattered, corebattle.NarrateCurseStarted, corebattle.NarrateCurseEnded, corebattle.NarrateCurseReleased, corebattle.NarrateSoulExtracted,
		corebattle.NarrateSpecterAbsorbed, dungeon.NarrateStep, dungeon.NarrateEnemyListed, dungeon.NarrateTreasureFound, dungeon.NarrateBossPresence,
		dungeon.NarrateHiddenPassage, dungeon.NarrateNextFloor, dungeon.NarrateLoginMessage, dungeon.NarrateRemedyTable, dungeon.NarrateMagicCircle,
		dungeon.NarrateRecoveryDevice, dungeon.NarrateUpstairs, dungeon.NarrateDownstairs, dungeon.NarrateDeeperIn, dungeon.NarrateDoorPicked,
		dungeon.NarrateDoorUnlocked, dungeon.NarrateDoorStuck, dungeon.NarrateFloorBossPresence, dungeon.NarratePitfall, dungeon.NarrateIllusionMist,
		dungeon.NarrateMazeWarning, dungeon.NarrateDeadEndGift, dungeon.NarrateLeverPulled, dungeon.NarrateLeverUsed, dungeon.NarrateLeverDisliked,
		dungeon.NarrateLeverLoved, dungeon.NarratePoisonGas, dungeon.NarrateArrowRain, dungeon.NarrateSign, dungeon.NarrateRockfall,
		dungeon.NarrateRockfallForeseen, dungeon.NarrateRockfallDodged, dungeon.NarrateCircleReacted, dungeon.NarrateDeadEndPassage, dungeon.NarrateSwitchStepped,
		dungeon.NarrateRockSmashed, dungeon.NarrateRockBlocked, dungeon.NarrateParalysisGas, dungeon.NarrateHotGas, dungeon.NarrateStrongerPresence,
		dungeon.NarrateMagicReleased, dungeon.NarrateFadedCircle, dungeon.NarrateLightWrapped, dungeon.NarrateDarkLightWrapped, dungeon.NarrateChannelLit,
		dungeon.NarrateChannelDimmed, dungeon.NarrateMagicShifted, dungeon.NarrateShipFound, dungeon.NarrateDeeperSea, dungeon.NarrateFloorLeft,
		dungeon.NarrateExitNear, dungeon.NarratePowderRoom, dungeon.NarrateSpring, dungeon.NarrateFeetGlow, dungeon.NarrateOddHollow,
		dungeon.NarrateMineDepleted, dungeon.NarrateMineNothing, dungeon.NarrateMineMonster, dungeon.NarrateHiddenStairs, dungeon.NarrateHollowPushed,
		dungeon.NarrateWallsLowered, dungeon.NarrateHollowNothing, dungeon.NarrateWallsRaised, dungeon.NarrateHollowWarp, dungeon.NarrateChestFell,
		dungeon.NarrateWallAppeared, dungeon.NarrateTombDoorLocked, dungeon.NarrateTombDoorOpened, dungeon.NarrateDreadAscent, dungeon.NarrateEerieAhead,
		dungeon.NarrateAmbush, dungeon.NarrateAmbushDodged, dungeon.NarrateGraveRobber, dungeon.NarrateRested, dungeon.NarrateRestedWell:
	}
	return partPlain
}
