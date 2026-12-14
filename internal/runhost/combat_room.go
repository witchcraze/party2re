package runhost

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/skill"
)

// Choice is one add_battle_action entry: Action is its command, Source its
// legacy name, and Check rejects a target the room forbids.
type Choice struct {
	Action, Source string
	Check          func(target string) error
	// Fallen lets a fallen actor submit it, as an arena's かいし (_battle.cgi:654–662).
	Fallen bool
}

// CombatRoom supplies a room library's branches of the shared battle routines
// (legacy `$m{lib}`). Without one the host keeps legacy's non-vs_monster
// branch: NPCs respond, job78 finds no passage or chest room, nothing travels
// or summons from a pool, defeat rewards are unmodified and the room records
// nothing.
type CombatRoom[R any] interface {
	// Choices are add_battle_action's entries for actor, after the shared ones.
	Choices(r *R, actor string) []Choice
	// Responds reports whether NPCs respond in the current room.
	Responds(r *R) bool
	// Combat binds one player operation's seams to the locked run. reset is the
	// operation's all-member reset frame; stored reports a requester asset session.
	Combat(ctx context.Context, r *R, actor string, reset *corebattle.EquipmentResetContext, stored bool) (RoomCombat, error)
}

// RoomCombat is one operation's room seams. Callbacks mutate only the locked
// run; the host adopts their result into the working combat state.
type RoomCombat struct {
	// NormalStage is vs_monster, where job78's bypass jump can find a passage
	// (_skill.cgi:6120): the requester's through JobRoom, an NPC's in the
	// response. JobRoom also serves the treasure retry, which every room
	// library with chests supplies (_skill.cgi:6201–6219).
	NormalStage bool
	JobRoom     JobRoom
	// Tools bind held travel tools by definition ID; StoredTravel is job50's
	// stored invocation of them (_data.cgi:1060–1130,1249,1623–1632).
	Tools map[string]corebattle.CallbackDefinition
	// ToolProbeInputs supplies representative valid inputs per held tool ID so
	// ObserveRun can check whether an input-requiring tool is admissible when
	// untargeted discovery passes empty input. Command still validates caller input.
	ToolProbeInputs map[string][]string
	StoredTravel    *corebattle.StoredToolTravel
	// ToolEffects replace a shared tool's own effect by definition ID for every
	// use, held or job50's stored; they change only the battle state.
	ToolEffects map[string]corebattle.CallbackDefinition
	// Summons reads the roster callbacks' room inputs when ports are built.
	Summons func() Summons
	// ScaleRowEXP adjusts the defeated row after the accessory. Scale modifies
	// credit before shared bonuses. CooperativeBonus applies after them.
	ScaleRowEXP      func(exp, partySize int) (int, error)
	Scale            func(Earnings) Earnings
	CooperativeBonus func(Earnings) (Earnings, error)
	// Habitat names defeat facts. Credited observes each credited defeat in order.
	Habitat  func() string
	Credited func(identity string, rng random.Generator)
	// Settle records the room's facts once the operation succeeded; defeated
	// reports that this operation felled the whole encounter.
	Settle func(defeated bool) (unseal bool, err error)
	// Win is legacy $win (_battle.cgi:232–241, _skill.cgi:9835): defeats count
	// as PvP wins, nothing is captured and enemy summons do nothing.
	Win bool
	// NPCSkills replaces the mode's @npc_skills seed (default こうげき);
	// NPCEntries binds its entries that the shared catalog lacks.
	NPCSkills  []corebattle.CallbackBinding
	NPCEntries map[string]corebattle.CallbackDefinition
}

// Summons are the encounter pool, appearance positions and Hard flag that
// summoning callbacks draw from.
type Summons struct {
	EnemyPool           []corebattle.LifetimeActor
	AppearancePositions []int
	Hard                bool
	// EnemyTeamID is the room's opponent team when no opposing actor exists.
	EnemyTeamID string
	// Blocked makes enemy summons do nothing, as $win does, without $win's
	// defeat branches (vs_dungeon stages 13 and 17, _skill.cgi:9835–9838).
	Blocked bool
	// EXPool/EXXPool, ReloadDraws, RebuildPool and StageLoaded feed
	// request-scoped stage-file reloads in enemy summon and job407.
	EXPool, EXXPool []corebattle.LifetimeActor
	ReloadDraws     int
	RebuildPool     func(summoner corebattle.LifetimeActor, rng random.Generator) []corebattle.LifetimeActor
	StageLoaded     *bool
}

// JobRoom is job78's room mutation; Apply runs on the locked run.
type JobRoom struct {
	Validate func(id string) error
	Apply    func(id string) error
}

// roomPorts binds the requester's assets and the room's travel/encounter
// mutations to one operation.
type roomPorts struct {
	assets     *corebattle.JobAssetContext
	encounters *corebattle.JobEncounterContext
	// selection is the first callback's source selection message; history is
	// the stored-tool history it keeps (_battle.cgi:761 `return if $mes`).
	selection bool
	history   map[string]map[string]bool
	// retainedOldEnemies and replacedNewEnemies hold the pre-replacement enemy
	// view for pre-level-up tails while keeping the generated encounter to save.
	retainedOldEnemies []string
	replacedNewEnemies []string
}

// adoptRoom runs a room mutation inside the player step: r first receives the
// working combat, then the working state adopts r's result.
func (r *State) adoptRoom(work *corebattle.LifetimeState, frame corebattle.TargetContext, mutate func() error) (corebattle.TargetContext, error) {
	if err := r.ReconcileCombat(*work, frame); err != nil {
		return frame, err
	}
	r.Battle.TakeNarration() // work keeps its own facts; only the room's are carried back.
	if err := mutate(); err != nil {
		return frame, err
	}
	next, projected, _, err := r.ProjectCombat(frame.ActorID)
	if err != nil {
		return frame, err
	}
	work.Narrate(r.Battle.TakeNarration()...)
	// Field-wise copy keeps core's unexported operation bookkeeping.
	work.Actors, work.Fields, work.SkillBans, work.SkillHistory = next.Actors, next.Fields, next.SkillBans, next.SkillHistory
	work.DroppedCrystals, work.SpecialBossField, work.RosterSequence, work.StoredToolHistory = next.DroppedCrystals, next.SpecialBossField, next.RosterSequence, next.StoredToolHistory
	return projected, nil
}

// adoptCombatRoom runs adoptRoom for a player combat callback. When the room
// replaces the encounter, it keeps the original enemy array for pre-level-up
// tails, maps colliding EncounterIdentities onto the new payload (matching
// legacy `%ms` overwrites), and records the generated encounter for save.
func (r *State) adoptCombatRoom(work *corebattle.LifetimeState, frame corebattle.TargetContext, rooms *roomPorts, mutate func() error) (corebattle.TargetContext, error) {
	beforeActors := slices.Clone(work.Actors)
	beforeEnemies := slices.Clone(frame.EnemyIDs)
	beforeBoxes := slices.Clone(r.Boxes)
	projected, err := r.adoptRoom(work, frame, mutate)
	if err != nil || rooms == nil {
		return projected, err
	}
	boxesChanged := len(beforeBoxes) != len(r.Boxes)
	if !boxesChanged {
		for i := range beforeBoxes {
			if beforeBoxes[i].ID != r.Boxes[i].ID || beforeBoxes[i].Name != r.Boxes[i].Name {
				boxesChanged = true
				break
			}
		}
	}
	if slices.Equal(projected.EnemyIDs, beforeEnemies) && !boxesChanged {
		return projected, nil
	}
	newEnemies := slices.Clone(projected.EnemyIDs)
	newByIdentity := make(map[string]string, len(newEnemies))
	for _, id := range newEnemies {
		if a := findActor(work.Actors, id); a != nil && a.EncounterIdentity != "" {
			newByIdentity[a.EncounterIdentity] = id
		}
	}
	originalView := make([]string, 0, len(beforeEnemies))
	usedNew := make(map[string]bool, len(beforeEnemies))
	var retainedOld []string
	for _, oldID := range beforeEnemies {
		oa := findActor(beforeActors, oldID)
		if oa == nil {
			continue
		}
		if oa.EncounterIdentity != "" {
			if newID, ok := newByIdentity[oa.EncounterIdentity]; ok && !usedNew[newID] {
				originalView = append(originalView, newID)
				usedNew[newID] = true
				continue
			}
		}
		retainedID := oldID
		for findActor(work.Actors, retainedID) != nil {
			retainedID += "#retained"
		}
		clone := oa.Clone()
		clone.ID = retainedID
		originalView = append(originalView, retainedID)
		retainedOld = append(retainedOld, retainedID)
		work.Actors = append(work.Actors, clone)
	}
	for _, newID := range newEnemies {
		if !usedNew[newID] {
			projected.MemberOnlyIDs = append(projected.MemberOnlyIDs, newID)
		}
	}
	projected.EnemyIDs = originalView
	projected.PhantomTargetID, projected.PhantomEnemyIDs = "", nil
	rooms.retainedOldEnemies = retainedOld
	rooms.replacedNewEnemies = newEnemies
	return projected, nil
}

func (rooms *roomPorts) finishEncounterReplacement(state *corebattle.LifetimeState, target *corebattle.TargetContext) {
	if rooms == nil || (len(rooms.retainedOldEnemies) == 0 && len(rooms.replacedNewEnemies) == 0) {
		return
	}
	state.Actors = slices.DeleteFunc(state.Actors, func(a corebattle.LifetimeActor) bool {
		return slices.Contains(rooms.retainedOldEnemies, a.ID)
	})
	target.MemberOnlyIDs = slices.DeleteFunc(target.MemberOnlyIDs, func(id string) bool {
		return slices.Contains(rooms.retainedOldEnemies, id) || slices.Contains(rooms.replacedNewEnemies, id)
	})
	target.EnemyIDs = slices.Clone(rooms.replacedNewEnemies)
}

// bindRoomPorts supplies the asset, stored-travel and encounter contexts. work
// is the state the player step executes on.
func bindRoomPorts(r *State, room RoomCombat, work *corebattle.LifetimeState, frame corebattle.TargetContext, reset *corebattle.EquipmentResetContext, contexts *skill.PlayerCallbackContexts, p *runPorts, assets *corebattle.JobAssets) *roomPorts {
	rooms := &roomPorts{}
	if assets != nil {
		var travel *corebattle.StoredToolTravel
		if room.StoredTravel != nil {
			stored := *room.StoredTravel
			apply := stored.Apply
			stored.Apply = func(s *corebattle.LifetimeState, tool, target string, at corebattle.TargetContext) (corebattle.TargetContext, error) {
				return r.adoptCombatRoom(work, at, rooms, func() error {
					_, err := apply(s, tool, target, at)
					return err
				})
			}
			travel = &stored
		}
		rooms.assets = &corebattle.JobAssetContext{DamageContext: p.damage, DefeatContext: p.defeat, Roster: contexts.Roster, Travel: travel}
		p.bindEffectDamage(work, &rooms.assets.EffectContext)
		contexts.JobAssets = rooms.assets
	}
	jobRoom := &corebattle.JobRoomContext{ActorID: frame.ActorID, NormalStage: room.NormalStage, Floor: r.Round, Cursor: reset.Cursor}
	for _, box := range r.Boxes {
		if box.IsUnopened() {
			jobRoom.TreasureIDs = append(jobRoom.TreasureIDs, box.ID)
		}
	}
	if room.JobRoom.Validate != nil && room.JobRoom.Apply != nil {
		jobRoom.Validate = room.JobRoom.Validate
		jobRoom.Apply = func(id string) (corebattle.TargetContext, error) {
			projected, err := r.adoptCombatRoom(work, frame, rooms, func() error { return room.JobRoom.Apply(id) })
			if err == nil {
				jobRoom.Floor, jobRoom.Cursor = r.Round, reset.Cursor
			}
			return projected, err
		}
	}
	rooms.encounters = &corebattle.JobEncounterContext{DamageContext: p.damage, DefeatContext: p.defeat, Room: jobRoom}
	p.bindEffectDamage(work, &rooms.encounters.EffectContext)
	contexts.JobEncounters = rooms.encounters
	return rooms
}

// withHeldTravel returns a catalog that also binds the room's held travel
// tools. Stored job50 travel keeps the base catalog so it reaches its own port.
func withHeldTravel(r *State, defs skill.BattleDefinitions, tools map[string]corebattle.CallbackDefinition, rooms *roomPorts) skill.BattleDefinitions {
	if len(tools) == 0 {
		return defs
	}
	held := defs
	held.Invocations.Entries = maps.Clone(defs.Invocations.Entries)
	for id, tool := range tools {
		apply := tool.Execute
		tool.Execute = func(s *corebattle.LifetimeState, f *corebattle.CallbackContext, rng random.Generator) error {
			projected, err := r.adoptCombatRoom(s, f.TargetContext, rooms, func() error { return apply(s, f, rng) })
			f.TargetContext = projected
			return err
		}
		held.Invocations.Entries[toolEntry(id)] = tool
	}
	return held
}

func toolEntry(definitionID string) string {
	n, err := strconv.Atoi(strings.TrimPrefix(definitionID, "item-"))
	if err != nil {
		return ""
	}
	return "tool-" + strconv.Itoa(n)
}

// suppressed reports the ports' `$npc_turn_skip` outputs.
func (rooms *roomPorts) suppressed() bool {
	return rooms.encounters.ResponseSuppressed || rooms.assets != nil && rooms.assets.ResponseSuppressed
}

// reportSelection makes the first callback's selection error inert, keeping
// only the stored-tool history it wrote.
func (rooms *roomPorts) reportSelection(action *corebattle.PlayerAction, assets *corebattle.JobAssets) {
	execute := action.Execute
	if execute == nil || assets == nil {
		return
	}
	action.Execute = func(s *corebattle.LifetimeState, rng random.Generator) (corebattle.PlayerActionFacts, error) {
		facts, err := execute(s, rng)
		if err == nil && assets.SelectionError {
			rooms.selection, facts.Inert = true, true
			rooms.history = make(map[string]map[string]bool, len(s.StoredToolHistory))
			for color, used := range s.StoredToolHistory {
				rooms.history[color] = maps.Clone(used)
			}
		}
		return facts, err
	}
}

// consumeHeld is dougu around the tool's own callback: it names the tool and,
// on a normal return, clears the hand and consumes the instance
// (_skill.cgi:758–764).
func consumeHeld(action *corebattle.PlayerAction, actorID, definitionID, instanceID string) {
	execute := action.Execute
	action.Execute = func(s *corebattle.LifetimeState, rng random.Generator) (corebattle.PlayerActionFacts, error) {
		s.Narrate(corebattle.Narration{Kind: corebattle.NarrateToolUsed, Item: definitionID})
		facts, err := execute(s, rng)
		if err != nil || facts.Inert {
			return facts, err
		}
		if a := findActor(s.Actors, actorID); a != nil {
			a.ClearConsumedHeldTool(definitionID)
			a.ConsumedItems = append(a.ConsumedItems, corebattle.ConsumedItem{ID: definitionID, InstanceID: instanceID, Quantity: 1})
		}
		return facts, nil
	}
}
