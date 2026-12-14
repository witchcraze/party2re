package dungeon

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Map narration kinds name what a move or さいくつ found; HTTP owns the
// wording. Unless noted, Actor is the mover and Name the quest name.
const (
	// _susumu's step (vs_dungeon.cgi:99): Actor is the quest, Name the direction.
	NarrateStep corebattle.NarrationKind = "map_step"
	// Shared by several maps.
	NarrateEnemyListed       corebattle.NarrationKind = "map_enemy_listed" // Target, before the last enemy's NarrateEnemyAppeared.
	NarrateTreasureFound     corebattle.NarrationKind = "map_treasure_found"
	NarrateBossPresence      corebattle.NarrationKind = "map_boss_presence"
	NarrateHiddenPassage     corebattle.NarrationKind = "map_hidden_passage"
	NarrateNextFloor         corebattle.NarrationKind = "map_next_floor"
	NarrateLoginMessage      corebattle.NarrationKind = "map_login_message" // Actor row; Name is the message.
	NarrateRemedyTable       corebattle.NarrationKind = "map_remedy_table"
	NarrateRemedyBrewed      corebattle.NarrationKind = "map_remedy_brewed"
	NarrateMagicCircle       corebattle.NarrationKind = "map_magic_circle"
	NarrateRecoveryDevice    corebattle.NarrationKind = "map_recovery_device"
	NarrateUpstairs          corebattle.NarrationKind = "map_upstairs"
	NarrateDownstairs        corebattle.NarrationKind = "map_downstairs"
	NarrateDeeperIn          corebattle.NarrationKind = "map_deeper_in"
	NarrateKeyFound          corebattle.NarrationKind = "map_key_found"
	NarrateDoorPicked        corebattle.NarrationKind = "map_door_picked"
	NarrateDoorUnlocked      corebattle.NarrationKind = "map_door_unlocked"
	NarrateDoorStuck         corebattle.NarrationKind = "map_door_stuck"
	NarrateFloorBossPresence corebattle.NarrationKind = "map_floor_boss_presence"
	NarratePitfall           corebattle.NarrationKind = "map_pitfall" // Actor is the leader.
	NarrateIllusionMist      corebattle.NarrationKind = "map_illusion_mist"
	NarrateMazeWarning       corebattle.NarrationKind = "map_maze_warning"
	NarrateDeadEndGift       corebattle.NarrationKind = "map_dead_end_gift"
	NarrateLeverPulled       corebattle.NarrationKind = "map_lever_pulled"
	NarrateLeverUsed         corebattle.NarrationKind = "map_lever_used"
	NarrateLeverDisliked     corebattle.NarrationKind = "map_lever_disliked"
	NarrateLeverLoved        corebattle.NarrationKind = "map_lever_loved"
	NarratePoisonGas         corebattle.NarrationKind = "map_poison_gas"
	NarrateArrowRain         corebattle.NarrationKind = "map_arrow_rain"
	NarrateSign              corebattle.NarrationKind = "map_sign" // Amount: map6's question 0–11.
	NarrateGoldFound         corebattle.NarrationKind = "map_gold_found"
	NarrateGoldLost          corebattle.NarrationKind = "map_gold_lost"
	NarrateRockfall          corebattle.NarrationKind = "map_rockfall"
	NarrateRockfallForeseen  corebattle.NarrationKind = "map_rockfall_foreseen"
	NarrateRockfallDodged    corebattle.NarrationKind = "map_rockfall_dodged"
	NarrateCircleReacted     corebattle.NarrationKind = "map_circle_reacted"
	NarrateDeadEndPassage    corebattle.NarrationKind = "map_dead_end_passage"
	NarrateSwitchStepped     corebattle.NarrationKind = "map_switch_stepped"
	NarrateRockSmashed       corebattle.NarrationKind = "map_rock_smashed"
	NarrateRockBlocked       corebattle.NarrationKind = "map_rock_blocked"
	NarrateParalysisGas      corebattle.NarrationKind = "map_paralysis_gas"
	NarrateHotGas            corebattle.NarrationKind = "map_hot_gas"
	NarrateStrongerPresence  corebattle.NarrationKind = "map_stronger_presence"
	NarrateMagicReleased     corebattle.NarrationKind = "map_magic_released"
	NarrateFadedCircle       corebattle.NarrationKind = "map_faded_circle" // Amount: map13's target channel bits 1–15.
	NarrateLightWrapped      corebattle.NarrationKind = "map_light_wrapped"
	NarrateDarkLightWrapped  corebattle.NarrationKind = "map_dark_light_wrapped"
	NarrateChannelLit        corebattle.NarrationKind = "map_channel_lit"    // Name: the channel.
	NarrateChannelDimmed     corebattle.NarrationKind = "map_channel_dimmed" // Name: the channel.
	NarrateMagicShifted      corebattle.NarrationKind = "map_magic_shifted"
	NarrateShipFound         corebattle.NarrationKind = "map_ship_found"
	NarrateDeeperSea         corebattle.NarrationKind = "map_deeper_sea"
	NarrateFloorLeft         corebattle.NarrationKind = "map_floor_left" // Actor is the quest, Name the floor.
	NarrateExitNear          corebattle.NarrationKind = "map_exit_near"
	NarratePowderRoom        corebattle.NarrationKind = "map_powder_room"
	NarrateSpring            corebattle.NarrationKind = "map_spring"
	NarrateFeetGlow          corebattle.NarrationKind = "map_feet_glow"
	NarrateOddHollow         corebattle.NarrationKind = "map_odd_hollow"
	NarrateMineDepleted      corebattle.NarrationKind = "map_mine_depleted"
	NarrateMineNothing       corebattle.NarrationKind = "map_mine_nothing"
	NarrateMineMonster       corebattle.NarrationKind = "map_mine_monster"
	NarrateHiddenStairs      corebattle.NarrationKind = "map_hidden_stairs"
	NarrateHollowPushed      corebattle.NarrationKind = "map_hollow_pushed"
	NarrateWallsLowered      corebattle.NarrationKind = "map_walls_lowered"
	NarrateHollowNothing     corebattle.NarrationKind = "map_hollow_nothing"
	NarrateWallsRaised       corebattle.NarrationKind = "map_walls_raised"
	NarrateHollowWarp        corebattle.NarrationKind = "map_hollow_warp"
	NarrateChestFell         corebattle.NarrationKind = "map_chest_fell"
	NarrateWallAppeared      corebattle.NarrationKind = "map_wall_appeared"
	NarrateTombDoorLocked    corebattle.NarrationKind = "map_tomb_door_locked" // Actor row.
	NarrateTombDoorOpened    corebattle.NarrationKind = "map_tomb_door_opened" // Actor row.
	NarrateDreadAscent       corebattle.NarrationKind = "map_dread_ascent"
	NarrateTombKey           corebattle.NarrationKind = "map_tomb_key"
	NarrateEerieAhead        corebattle.NarrationKind = "map_eerie_ahead"
	NarrateAmbush            corebattle.NarrationKind = "map_ambush"
	NarrateAmbushDodged      corebattle.NarrationKind = "map_ambush_dodged"
	NarrateGraveRobber       corebattle.NarrationKind = "map_grave_robber"
	NarrateRested            corebattle.NarrationKind = "map_rested"      // Actor row.
	NarrateRestedWell        corebattle.NarrationKind = "map_rested_well" // Actor row.
)

// say records one NPC-row line ($npc_com) with the mover and quest names.
func (n *nativeStep) say(kind corebattle.NarrationKind) {
	n.tell(runhost.LoggedNarration{Kind: kind, Actor: n.nameOf(n.actor.ID), Name: n.run.Admission.Name})
}

// tell records one NPC-row fact; battle narration on the run goes to the
// actor row ($com).
func (n *nativeStep) tell(f runhost.LoggedNarration) { n.found = append(n.found, f) }

// sayActor records one actor-row line.
func (n *nativeStep) sayActor(kind corebattle.NarrationKind) {
	n.run.Battle.Narrate(corebattle.Narration{Kind: kind, Actor: n.actor.ID})
}

func (n *nativeStep) quest() *runhost.LoggedName {
	return &runhost.LoggedName{Name: n.run.Admission.Name}
}

func (n *nativeStep) nameOf(id string) *runhost.LoggedName {
	a := n.run.Actor(id)
	if a == nil {
		return nil
	}
	return &runhost.LoggedName{Name: a.Name, NPC: a.NPC}
}

// trap is _trap_d: every roster member is hit and fallen members stay at 0;
// each row shows the full roll.
func (n *nativeStep) trap(base float64) {
	n.run.eachAlly(func(a *corebattle.LifetimeActor) {
		damage := trapRoll(base, n.rng)
		a.HP = max(a.HP-damage, 0)
		n.tell(runhost.LoggedNarration{Kind: corebattle.NarrateDamage, Target: n.nameOf(a.ID), Amount: damage})
		if a.HP == 0 {
			n.tell(runhost.LoggedNarration{Kind: corebattle.NarrateFell, Target: n.nameOf(a.ID)})
		}
	})
}

// fight enters a rolled group, listing its names as add_monster and add_boss do.
func (n *nativeStep) fight(enemies []corebattle.LifetimeActor) {
	n.battle = &nativeBattle{enemies: enemies}
	for i, a := range enemies {
		kind := NarrateEnemyListed
		if i == len(enemies)-1 {
			kind = corebattle.NarrateEnemyAppeared
		}
		n.tell(runhost.LoggedNarration{Kind: kind, Target: &runhost.LoggedName{Name: a.Name, NPC: true}})
	}
}

// findTreasure sets the step's chests (add_treasure, add_fixed_treasure).
func (n *nativeStep) findTreasure(t *nativeTreasure) {
	n.treasure = t
	n.say(NarrateTreasureFound)
}

// bump sets the mover's wall face, which replaces its state (vs_dungeon.cgi:86–89).
func (n *nativeStep) bump() { n.wallFace = bumpFace(n.run.Actor(n.actor.ID), n.rng) }

func bumpFace(actor *corebattle.LifetimeActor, rng RandomSource) string {
	faces := [...]string{"＞＜", "＞o＜", "＞_＜", "＝.＝", "×_×", "×o×", "×.×", "‾◇‾;", "‾□‾;"}
	actor.Status = ""
	actor.Face = faces[rng.Intn(len(faces))]
	return actor.Face
}

// narrated writes line, then runs event (nil: only speaks), while the cell's
// once-key is unspent.
type narrated struct {
	line  corebattle.NarrationKind
	event nativeEvent
}

func (ev narrated) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	n.say(ev.line)
	if ev.event == nil {
		return nil
	}
	return ev.event.apply(n)
}

// announcedBoss is the boss event most maps share.
var announcedBoss = narrated{NarrateBossPresence, bossEvent{}}
