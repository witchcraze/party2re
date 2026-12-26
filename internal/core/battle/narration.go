package battle

import "slices"

// NarrationKind names one legacy narration fact ($com/$npc_com) that a shared
// effect produced. HTTP owns the wording.
type NarrationKind string

// Narration kinds, by the legacy routine that writes them.
const (
	// kougeki, tenshon (_skill.cgi:863–997).
	NarrateCritical       NarrationKind = "critical"
	NarrateFollowUp       NarrationKind = "follow_up"
	NarrateTension        NarrationKind = "tension" // Amount: the new tension percent.
	NarrateTensionMax     NarrationKind = "tension_max"
	NarrateTensionBound   NarrationKind = "tension_bound"
	NarrateDefenseStance  NarrationKind = "defense_stance"
	NarrateConfusionOnset NarrationKind = "confusion_onset"
	// %tmps reactions and the phantom field (_skill.cgi:9464–9573,9661–9714).
	NarrateCover        NarrationKind = "cover" // Actor covers Target.
	NarrateReflect      NarrationKind = "reflect"
	NarrateParry        NarrationKind = "parry"
	NarrateParryFailed  NarrationKind = "parry_failed"
	NarrateAbsorbMP     NarrationKind = "absorb_mp"
	NarrateNullify      NarrationKind = "nullify"
	NarratePhantom      NarrationKind = "phantom"
	NarratePhantomCatch NarrationKind = "phantom_catch"
	NarratePhantomSway  NarrationKind = "phantom_sway"
	// _damage, _item_damage (_skill.cgi:8826–9004,10588–10630).
	NarrateSelfAttack NarrationKind = "self_attack"
	NarrateGuard      NarrationKind = "guard"
	NarrateMiss       NarrationKind = "miss"
	NarrateDispel     NarrationKind = "dispel"
	NarrateDamage     NarrationKind = "damage"
	NarrateItemGlow   NarrationKind = "item_glow"
	NarrateDefeated   NarrationKind = "defeated"
	NarrateStatUp     NarrationKind = "stat_up"   // Amount of Stat, as legacy prints it.
	NarrateStatDown   NarrationKind = "stat_down" // Amount of Stat, as legacy prints it.
	NarrateCounter    NarrationKind = "counter"
	NarrateMeteor     NarrationKind = "meteor"
	NarrateStumble    NarrationKind = "stumble"
	// _death (_skill.cgi:9206–9232).
	NarrateDeathImmune NarrationKind = "death_immune"
	NarrateShieldRaise NarrationKind = "shield_raise"
	NarrateDied        NarrationKind = "died"
	NarrateDodged      NarrationKind = "dodged"
	// is_bad_state (_skill.cgi:9575–9610), by Category.
	NarrateSealCured NarrationKind = "seal_cured"
	NarrateSealed    NarrationKind = "sealed"
	// _risk to _st_h (_skill.cgi:9011–9420), also by _item_heal and _item_mp_heal.
	NarrateRecoil      NarrationKind = "recoil"
	NarrateHealed      NarrationKind = "healed" // Amount of Stat, as legacy prints it.
	NarrateRageCleared NarrationKind = "rage_cleared"
	NarrateStatCapped  NarrationKind = "stat_capped"
	NarrateStatBound   NarrationKind = "stat_bound"
	NarrateStatFloored NarrationKind = "stat_floored"
	NarrateStatus      NarrationKind = "status"
	NarrateStatusCured NarrationKind = "status_cured"
	NarrateNoEffect    NarrationKind = "no_effect"
	// Revival callbacks (_skill.cgi, _data.cgi).
	NarrateRevival       NarrationKind = "revival"
	NarrateRevivalFailed NarrationKind = "revival_failed"
	NarrateBackToLife    NarrationKind = "back_to_life"
	NarrateResetRevival  NarrationKind = "reset_revival" // reset_status_all, item 188.
	NarrateFullRecovery  NarrationKind = "full_recovery" // Stat MP: both HP and MP.
	NarrateLifeOffered   NarrationKind = "life_offered"
	NarrateLifeDance     NarrationKind = "life_dance"
	NarrateExhausted     NarrationKind = "exhausted"
	NarrateRebirthFlame  NarrationKind = "rebirth_flame"
	NarrateSelfDestruct  NarrationKind = "self_destruct"
	// dougu, exe_alacarte and _seach_book_to_depot (_skill.cgi:758–764,10433–10536).
	NarrateToolUsed  NarrationKind = "tool_used"
	NarrateToolDrawn NarrationKind = "tool_drawn"
	// Protective stances of tools, books, gems and extensions on Target.
	NarrateGolemGuard    NarrationKind = "golem_guard"
	NarrateMagicWall     NarrationKind = "magic_wall"
	NarrateMagicWalled   NarrationKind = "magic_walled" // gem48's own particle.
	NarrateMagicLight    NarrationKind = "magic_light"
	NarrateMysticLight   NarrationKind = "mystic_light"
	NarrateMysticWind    NarrationKind = "mystic_wind"
	NarrateGentleLight   NarrationKind = "gentle_light"
	NarrateRevivalHerb   NarrationKind = "revival_herb"
	NarrateWeakened      NarrationKind = "weakened"
	NarrateBraced        NarrationKind = "braced"
	NarrateGuardStance   NarrationKind = "guard_stance"
	NarrateFortified     NarrationKind = "fortified"
	NarrateLight         NarrationKind = "light"
	NarrateMagicProof    NarrationKind = "magic_proof"
	NarrateCounterStance NarrationKind = "counter_stance"
	NarrateTailwind      NarrationKind = "tailwind"
	NarrateAngelGuard    NarrationKind = "angel_guard"
	NarrateCovering      NarrationKind = "covering" // Actor covers Target from now on.
	NarrateAwakened      NarrationKind = "awakened"
	NarrateInterception  NarrationKind = "interception"
	NarrateIncense       NarrationKind = "incense"
	NarrateWarGod        NarrationKind = "war_god"
	NarrateMirrorShare   NarrationKind = "mirror_share" // Actor's state on Target.
	// Other tool and gem callbacks (_data.cgi), extensions (_skill.cgi:321–477).
	NarrateCalmed        NarrationKind = "calmed"
	NarrateTensionReset  NarrationKind = "tension_reset"
	NarrateTensionDrop   NarrationKind = "tension_drop"
	NarrateHitRestored   NarrationKind = "hit_restored"
	NarrateAgilityReset  NarrationKind = "agility_reset"
	NarrateTimeRewound   NarrationKind = "time_rewound"
	NarrateRegret        NarrationKind = "regret"
	NarrateNetted        NarrationKind = "netted"
	NarrateHurled        NarrationKind = "hurled"
	NarrateHelperVanish  NarrationKind = "helper_vanish"
	NarrateHelperJoined  NarrationKind = "helper_joined"
	NarrateHelperFailed  NarrationKind = "helper_failed"
	NarrateEnemyAppeared NarrationKind = "enemy_appeared"
	NarrateNothing       NarrationKind = "nothing"
	NarrateMonsterForm   NarrationKind = "monster_form"
	NarrateScrollImage   NarrationKind = "scroll_image"
	NarrateFormFailed    NarrationKind = "form_failed"
	NarrateTransformed   NarrationKind = "transformed" // Actor becomes Target.
	NarrateJobMemory     NarrationKind = "job_memory"  // Actor recalls Job.
	// Travel tools (_data.cgi:1060–1130,1244–1640), to Place.
	NarrateTravelInto    NarrationKind = "travel_into" // Into Item or, without one, Place.
	NarrateTravelInvited NarrationKind = "travel_invited"
	NarrateTravelReached NarrationKind = "travel_reached"
	NarrateTravelSky     NarrationKind = "travel_sky"
	NarrateKeyRaised     NarrationKind = "key_raised"
	NarrateWingThrown    NarrationKind = "wing_thrown"
	NarrateErased        NarrationKind = "erased"
	NarrateWarped        NarrationKind = "warped" // Amount: the floor. An NPC-row notice.
	// defeat up to its rewards (_battle.cgi:28–137).
	NarrateRevived       NarrationKind = "revived"
	NarrateUndying       NarrationKind = "undying"
	NarrateItemShattered NarrationKind = "item_shattered"
	NarrateItemShine     NarrationKind = "item_shine"
	NarrateItemEerie     NarrationKind = "item_eerie"
	NarrateCursed        NarrationKind = "cursed"
	NarrateLastStrike    NarrationKind = "last_strike"
	NarrateInheritAnger  NarrationKind = "inherit_anger" // Actor inherits Target's anger.
	// defeat's rewards, get_try_exp_and_money and success_try (_battle.cgi:185–258,
	// 1915–1949). Settlement decides whether a risen monster joins or turns away.
	NarrateGoldBlessed       NarrationKind = "gold_blessed"
	NarrateEXPBlessed        NarrationKind = "exp_blessed"
	NarrateEarned            NarrationKind = "earned"     // Reward; Amount 1: a crystal dropped, even when halved to none.
	NarrateTryEarned         NarrationKind = "try_earned" // Actor's total Reward.
	NarrateMonsterRose       NarrationKind = "monster_rose"
	NarrateMonsterJoined     NarrationKind = "monster_joined"
	NarrateMonsterTurnedAway NarrationKind = "monster_turned_away"
	// add_monster_book (_add_monster_book.cgi:36–59) for a joined monster.
	NarrateMonsterBookCompleted  NarrationKind = "monster_book_completed"
	NarrateMonsterBookRegistered NarrationKind = "monster_book_registered"
	// lv_up and stock_lv_up (_battle.cgi:308–383).
	NarrateSkillOrb     NarrationKind = "skill_orb"
	NarrateLevelUp      NarrationKind = "level_up"       // Amount: the new level.
	NarrateStockLevelUp NarrationKind = "stock_level_up" // Amount: the new level.
	NarrateStatGrowth   NarrationKind = "stat_growth"
	NarrateSkillLearned NarrationKind = "skill_learned" // Actor learns Name.
	// Room notices (vs_monster.cgi:79,104,223; vs_challenge.cgi:52,87; vs_king.cgi:60).
	NarrateStageAdvanced    NarrationKind = "stage_advanced"
	NarratePathAhead        NarrationKind = "path_ahead"
	NarrateWorldDarkened    NarrationKind = "world_darkened"
	NarrateChallengeStarted NarrationKind = "challenge_started" // Amount: the round of Name.
	NarrateRecordRaised     NarrationKind = "record_raised"     // Amount: the round of Name.
	NarrateResealed         NarrationKind = "resealed"
	// action's death mark, before its NarrateDied (_battle.cgi:1155–1161).
	NarrateDeathMark NarrationKind = "death_mark"
	// Turn-start status handling (_battle.cgi:686–739; _npc_action.cgi:234–310).
	NarrateImmobile       NarrationKind = "immobile"
	NarrateParalysisCured NarrationKind = "paralysis_cured"
	NarrateParalyzed      NarrationKind = "paralyzed"
	NarrateWoke           NarrationKind = "woke"
	NarrateAsleep         NarrationKind = "asleep"
	NarrateChainFreed     NarrationKind = "chain_freed"
	NarrateConfusionCured NarrationKind = "confusion_cured"
	NarrateConfused       NarrationKind = "confused"
	NarrateStatusDamage   NarrationKind = "status_damage" // Amount from Status.
	NarrateFell           NarrationKind = "fell"
	NarratePoisonCured    NarrationKind = "poison_cured"
	// Operation tails (_battle.cgi:861–1140; _npc_action.cgi:366–464).
	NarrateAbsorbed       NarrationKind = "absorbed"  // Target's Status into Item.
	NarrateBurntOut       NarrationKind = "burnt_out" // Target's Status.
	NarrateReappeared     NarrationKind = "reappeared"
	NarrateItemRadiant    NarrationKind = "item_radiant"
	NarrateItemActivated  NarrationKind = "item_activated"
	NarrateFrenzyStrike   NarrationKind = "frenzy_strike"
	NarrateBecame         NarrationKind = "became" // Target's new Status.
	NarrateFieldExpired   NarrationKind = "field_expired"
	NarrateAntiFieldEnded NarrationKind = "anti_field_ended"
	// Inspection skills (_skill.cgi:1306–1323,1490–1499,6015–6114) and tool 151
	// (_data.cgi:1641–1669). An empty chest has no Item.
	NarrateInspectContent   NarrationKind = "inspect_content"
	NarrateInspectBox       NarrationKind = "inspect_box"       // Tool 151's content, naming Target.
	NarrateInspectScent     NarrationKind = "inspect_scent"     // Amount: wording index 0–7.
	NarrateInspectStats     NarrationKind = "inspect_stats"     // Stats of Target.
	NarrateInspectValue     NarrationKind = "inspect_value"     // Amount: price band 0–5.
	NarrateInspectCharacter NarrationKind = "inspect_character" // Amount: wording index 0–7.
	// The searched name: a member's as Target, else Item.
	NarrateSearchFound   NarrationKind = "search_found"
	NarrateSearchMissing NarrationKind = "search_missing"
	// Specialist job skills (_skill.cgi skill_29–58), their fields and _rainbow.
	NarrateRevivalSpaced NarrationKind = "revival_spaced"
	NarrateDeathRoulette NarrationKind = "death_roulette" // Amount 1: skill_46's trailing space.
	NarrateFatBird       NarrationKind = "fat_bird"
	NarrateBirdKick      NarrationKind = "bird_kick"
	NarrateHealingWind   NarrationKind = "healing_wind"
	NarrateGuardWall     NarrationKind = "guard_wall"
	NarrateRubyLight     NarrationKind = "ruby_light"
	NarrateMegaFlare     NarrationKind = "mega_flare"
	NarrateEnlightened   NarrationKind = "enlightened"
	NarrateAllyPower     NarrationKind = "ally_power"
	NarrateAllDispelled  NarrationKind = "all_dispelled"
	NarrateMimic         NarrationKind = "mimic" // Status: the reflecting temporary effect.
	NarrateGearSealed    NarrationKind = "gear_sealed"
	NarrateArmorSealed   NarrationKind = "armor_sealed"
	NarrateHitRecovered  NarrationKind = "hit_recovered"
	NarrateFrog          NarrationKind = "frog"
	NarrateSlot          NarrationKind = "slot" // Amount: the three reels 0–4 as decimal digits.
	NarrateDice          NarrationKind = "dice" // Amount: the three dice 1–6 as decimal digits.
	NarrateWeaponShine   NarrationKind = "weapon_shine"
	NarrateResisted      NarrationKind = "resisted"
	NarrateLifeLost      NarrationKind = "life_lost"
	NarrateSpecialThread NarrationKind = "special_thread"
	NarratePuppet        NarrationKind = "puppet" // Actor makes Target attack.
	NarrateBlindfold     NarrationKind = "blindfold"
	NarrateGag           NarrationKind = "gag"
	NarrateTrance        NarrationKind = "trance"
	NarrateArrowLight    NarrationKind = "arrow_light" // Actor's Status fades.
	NarrateCosmic        NarrationKind = "cosmic"
	NarrateTimeFlowed    NarrationKind = "time_flowed" // An NPC-row notice.
	NarrateAntlion       NarrationKind = "antlion"
	NarrateRainbow       NarrationKind = "rainbow" // Amount: the colour 0–6.
	NarrateRainbowGuard  NarrationKind = "rainbow_guard"
	// Base and advanced job skills (_skill.cgi skill_0–28, 38, 42, 54).
	NarrateParryStance   NarrationKind = "parry_stance"
	NarrateReckless      NarrationKind = "reckless"
	NarrateComposed      NarrationKind = "composed"
	NarrateSpirited      NarrationKind = "spirited"
	NarrateMPGiven       NarrationKind = "mp_given" // Actor gives Target Amount.
	NarrateFellAsleep    NarrationKind = "fell_asleep"
	NarrateBlownKiss     NarrationKind = "blown_kiss" // Actor paralyses Target.
	NarrateLured         NarrationKind = "lured"      // Actor stops Target.
	NarrateDangerousPlay NarrationKind = "dangerous_play"
	NarrateJoke          NarrationKind = "joke" // Amount: the joke 0–6.
	NarrateLaughing      NarrationKind = "laughing"
	NarrateBowDrawn      NarrationKind = "bow_drawn"
	NarrateFelled        NarrationKind = "felled"
	NarrateFrenzied      NarrationKind = "frenzied"
	NarrateStatLowered   NarrationKind = "stat_lowered" // Amount of Stat, in the pact's wording.
	NarrateDarkness      NarrationKind = "darkness"
	NarrateFollowThrough NarrationKind = "follow_through" // Actor continues with the Name command.
	NarrateMagicSword    NarrationKind = "magic_sword"
	NarrateStandGuard    NarrationKind = "stand_guard"
	NarrateDeathAura     NarrationKind = "death_aura"
	NarrateCloneMade     NarrationKind = "clone_made"
	NarrateCloneDamage   NarrationKind = "clone_damage"
	NarrateCloneStatus   NarrationKind = "clone_status" // Actor's Status moves to the clone.
	NarrateWeaponSealed  NarrationKind = "weapon_sealed"
	// Calling and familiar job skills (_skill.cgi skill_59–72, 87).
	NarrateOrder        NarrationKind = "order" // Actor, a helper, takes the Name move.
	NarrateHelperFled   NarrationKind = "helper_fled"
	NarrateHelperBraced NarrationKind = "helper_braced"
	NarrateMerged       NarrationKind = "merged"     // Actor merges with Target.
	NarrateMultiplied   NarrationKind = "multiplied" // Actor brings forth Target.
	NarrateDoused       NarrationKind = "doused"
	NarrateGhostFlood   NarrationKind = "ghost_flood"
	NarrateHaunted      NarrationKind = "haunted"       // Actor haunts Target, which attacks.
	NarrateStatusBecame NarrationKind = "status_became" // Target's Status, in skill_70's wording.
	NarrateChantFailed  NarrationKind = "chant_failed"
	NarrateHPQuartered  NarrationKind = "hp_quartered"
	NarrateHPReversed   NarrationKind = "hp_reversed"
	NarrateMolted       NarrationKind = "molted" // skill_87's _dappi.
	// Extended combat job skills (_skill.cgi skill_74–77, 83–86).
	NarrateDuel           NarrationKind = "duel"        // Actor duels Target.
	NarrateDuelStrike     NarrationKind = "duel_strike" // Actor's turn in the duel.
	NarrateDuelWon        NarrationKind = "duel_won"
	NarrateDuelLost       NarrationKind = "duel_lost"
	NarrateDuelDraw       NarrationKind = "duel_draw"
	NarrateCrowned        NarrationKind = "crowned"
	NarrateThumb          NarrationKind = "thumb" // Amount 1: up, 0: down.
	NarratePierced        NarrationKind = "pierced"
	NarrateCurseReturned  NarrationKind = "curse_returned" // Target receives Status.
	NarrateHPOffered      NarrationKind = "hp_offered"     // Actor offers Amount.
	NarrateLotusLeaf      NarrationKind = "lotus_leaf"
	NarrateDance          NarrationKind = "dance"
	NarrateSharpDance     NarrationKind = "sharp_dance"
	NarrateFiredUp        NarrationKind = "fired_up"
	NarrateBurnAll        NarrationKind = "burn_all"
	NarrateEffectReleased NarrationKind = "effect_released" // Target's temporary Status.
	NarrateLibrary        NarrationKind = "library"
	// Treasure, machine, fairy and librarian job skills (_skill.cgi skill_7,
	// 56, 78–82, 86, 300, douguAlpha). An empty Item reads なし.
	NarrateGoldGained       NarrationKind = "gold_gained" // Amount.
	NarrateNoReaction       NarrationKind = "no_reaction"
	NarrateToolBought       NarrationKind = "tool_bought" // Actor buys Item.
	NarrateToolUnaffordable NarrationKind = "tool_unaffordable"
	NarrateEffectsErased    NarrationKind = "effects_erased"
	NarratePassageFound     NarrationKind = "passage_found"
	NarratePassageMissing   NarrationKind = "passage_missing"
	NarrateMisfired         NarrationKind = "misfired"
	NarrateBlownAway        NarrationKind = "blown_away"
	NarratePickedUp         NarrationKind = "picked_up" // Actor picks up Item.
	NarrateTreasureScented  NarrationKind = "treasure_scented"
	NarrateNoTreasure       NarrationKind = "no_treasure"
	NarrateTimeMoves        NarrationKind = "time_moves"
	NarrateDragonForm       NarrationKind = "dragon_form"
	NarrateAttackSpread     NarrationKind = "attack_spread" // Target's attack.
	NarrateFormShifted      NarrationKind = "form_shifted"
	NarrateFormReverted     NarrationKind = "form_reverted"
	NarrateNothingAtAll     NarrationKind = "nothing_at_all"
	NarrateBookReturned     NarrationKind = "book_returned"
	NarrateAllTemporary     NarrationKind = "all_temporary" // Status: the temporary effect.
	NarrateAllStatus        NarrationKind = "all_status"
	NarrateRevivedPlain     NarrationKind = "revived_plain"
	NarrateAllHealed        NarrationKind = "all_healed"
	NarrateAllHeavy         NarrationKind = "all_heavy"
	NarrateAllDying         NarrationKind = "all_dying"
	// NPC-only job skills (_skill.cgi skill_93–507, _obgene).
	NarratePuppetMade        NarrationKind = "puppet_made" // Target becomes Actor's puppet.
	NarrateEscaped           NarrationKind = "escaped"
	NarrateHatched           NarrationKind = "hatched"
	NarrateShadowDance       NarrationKind = "shadow_dance"
	NarrateBlackMist         NarrationKind = "black_mist"
	NarrateIllusionDispelled NarrationKind = "illusion_dispelled"
	NarrateSoulMarked        NarrationKind = "soul_marked"
	NarrateFading            NarrationKind = "fading"
	NarrateThoughtsCollapsed NarrationKind = "thoughts_collapsed"
	NarrateBarrierBlown      NarrationKind = "barrier_blown"
	NarrateSoulPurified      NarrationKind = "soul_purified"
	NarrateNewWorld          NarrationKind = "new_world"
	NarrateWorldCracked      NarrationKind = "world_cracked"
	NarrateBarrierCut        NarrationKind = "barrier_cut"
	NarrateMaelstrom         NarrationKind = "maelstrom"
	NarratePhantomFailed     NarrationKind = "phantom_failed"
	NarratePhantomMade       NarrationKind = "phantom_made"
	NarrateVanished          NarrationKind = "vanished"
	NarrateSnowfall          NarrationKind = "snowfall"
	NarrateSnowman           NarrationKind = "snowman"
	NarrateGoddessDescends   NarrationKind = "goddess_descends"
	NarrateIceVanished       NarrationKind = "ice_vanished"
	NarrateNetScattered      NarrationKind = "net_scattered"
	NarrateMelted            NarrationKind = "melted" // Target's temporary Status.
	NarrateCurseStarted      NarrationKind = "curse_started"
	NarrateCurseWeakened     NarrationKind = "curse_weakened"
	NarrateCurseEnded        NarrationKind = "curse_ended"
	NarrateCurseReleased     NarrationKind = "curse_released"
	NarrateSoulExtracted     NarrationKind = "soul_extracted"
	NarrateSpecterAbsorbed   NarrationKind = "specter_absorbed"
	NarrateDreadStance       NarrationKind = "dread_stance"
	NarrateShield            NarrationKind = "shield"
	// Sealing-room boss banishment (vs_king.cgi:80–98).
	NarrateBanished NarrationKind = "banished"
)

// NPCRow reports a $npc_com notice, which a responding NPC's text replaces.
func (k NarrationKind) NPCRow() bool {
	switch k {
	case NarrateWarped, NarrateTimeFlowed, NarrateMonsterRose,
		NarrateSkillOrb, NarrateLevelUp, NarrateStockLevelUp, NarrateStatGrowth, NarrateSkillLearned,
		NarrateStageAdvanced, NarratePathAhead, NarrateWorldDarkened,
		NarrateChallengeStarted, NarrateRecordRaised, NarrateResealed:
		return true
	}
	return false
}

// InspectedStats are current resources and equipment-free baselines.
type InspectedStats struct {
	HP, MaxHP, MP, MaxMP int
	Base                 BattleBaseStats
}

// Narration is one fact in execution order. Actor and Target are participant
// IDs; Item and Job are definition IDs; Name is the display name of a place, a
// risen monster, a learned skill or a submitted command, or a commanded helper's
// move key; Field is a named field; Category qualifies reflect, nullify and
// seals. Status is a status, temporary or extended effect value.
type Narration struct {
	Kind     NarrationKind
	Actor    string
	Target   string
	Amount   int
	Item     string
	Stat     BattleStat
	Category CallbackCategory
	Status   string
	Job      string
	Name     string
	Field    string
	Stats    *InspectedStats
	Reward   *Reward
}

// Narrate records a fact on this state. Copies may share the backing array,
// including spare capacity, and stay safe because every copy that narrates is
// either discarded before its source narrates again (admission and projection
// copies) or replaces its source (snapshot restore, NPC response work). Live
// headers therefore share one prefix, and an append writes only past the
// writer's length, never into facts a kept state still shows.
func (s *LifetimeState) Narrate(n ...Narration) {
	s.narration = append(s.narration, n...)
}

// HasNarration reports whether the current operation recorded any of kinds.
func (s *LifetimeState) HasNarration(kinds ...NarrationKind) bool {
	for _, n := range s.narration {
		if slices.Contains(kinds, n.Kind) {
			return true
		}
	}
	return false
}

// TakeNarration returns the facts recorded since the last take and clears them.
func (s *LifetimeState) TakeNarration() []Narration {
	n := s.narration
	s.narration = nil
	return n
}
