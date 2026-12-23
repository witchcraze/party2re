package runhost

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/skill"
	"github.com/witchcraze/party2re/internal/economy"
)

// ResetContext is actor's all-member reset frame on the saved run: actor's
// side, the living members of the current encounter and everyone else as
// member-only.
func (r *State) ResetContext(ctx context.Context, actorID string, requesterLevel *int) (corebattle.EquipmentResetContext, error) {
	actor := r.Actor(actorID)
	if actor == nil {
		return corebattle.EquipmentResetContext{}, ErrNotParticipant
	}
	frame := corebattle.TargetContext{ActorID: actorID}
	for _, a := range r.Battle.Actors {
		if a.TeamID == actor.TeamID {
			frame.PartyIDs = append(frame.PartyIDs, a.ID)
		} else if slices.Contains(r.frameEnemies(actor.TeamID), a.ID) && a.HP > 0 {
			frame.EnemyIDs = append(frame.EnemyIDs, a.ID)
		} else {
			frame.MemberOnlyIDs = append(frame.MemberOnlyIDs, a.ID)
		}
	}
	var deaths *corebattle.StatusContext
	if reset, _ := ctx.Value(roomResetKey{}).(*corebattle.EquipmentResetContext); reset != nil {
		deaths = reset.Deaths
	}
	return corebattle.EquipmentResetContext{TargetContext: frame, RequesterLevel: requesterLevel, Deaths: deaths}, nil
}

func (s *Service[R, P]) responds(run *R) bool {
	return s.cfg.CombatRoom == nil || s.cfg.CombatRoom.Responds(run)
}

// executeCombat runs one parsed submission through the source-ordered player
// step, then at most one interval-ready NPC response, inside the requester's
// asset session when one is configured. Any rejection or execution error is
// returned so Command commits nothing.
// Transaction: delegated to Command. Lock Order: all party inventories(3)
// before withJobAssets's requester depot(5), under Command's run and characters.
func (s *Service[R, P]) executeCombat(ctx context.Context, run *R, cmd Command) (Effects, error) {
	if s.cfg.JobAssetRunner == nil {
		requester, err := s.cfg.Characters.FindByID(ctx, cmd.ActorID)
		if err != nil {
			return Effects{}, err
		}
		level := requester.Level
		fx, err := s.execute(ctx, run, cmd, &requester, nil)
		if err == nil && requester.Level != level {
			err = s.cfg.Characters.Update(ctx, requester)
		}
		return fx, err
	}
	var fx Effects
	err := s.withCombatAssets(ctx, P(run).Host(), cmd, func(assets *corebattle.JobAssets, requester *corecharacter.Character) error {
		var err error
		fx, err = s.execute(ctx, run, cmd, requester, assets)
		return err
	})
	return fx, err
}

func (s *Service[R, P]) withCombatAssets(ctx context.Context, r *State, cmd Command, apply func(*corebattle.JobAssets, *corecharacter.Character) error) error {
	if len(r.Roster) > 1 {
		if err := economy.LockInOrder(ctx, r.Roster, func(ctx context.Context, id string) error {
			_, err := s.cfg.Inventories.FindByCharacterIDForUpdate(ctx, id)
			return err
		}); err != nil {
			return err
		}
	}
	return s.withJobAssets(ctx, r, cmd, apply)
}

func (su *combatSetup) playerOperation(responseEnabled bool) corebattle.PlayerOperation {
	return corebattle.PlayerOperation{
		Tail: corebattle.PlayerTailContext{DamageContext: su.ports.damage, DefeatContext: su.ports.defeat},
		Field: corebattle.NamedFieldContext{
			DamageContext: su.ports.damage, Death: su.ports.defeat, Roster: su.contexts.Roster, Catalog: su.defs.Invocations,
			RequesterGender: su.contexts.Fields.RequesterGender, RequesterIcon: su.contexts.Fields.RequesterIcon,
		},
		ResponseEnabled: responseEnabled,
	}
}

func (s *Service[R, P]) execute(ctx context.Context, run *R, cmd Command, requester *corecharacter.Character, assets *corebattle.JobAssets) (Effects, error) {
	r := P(run).Host()
	fx := Effects{RoomActivity: true, ActorActivity: true, ReleaseStock: true}
	su, err := s.setupCombat(ctx, run, cmd.ActorID, requester, assets, &fx)
	if err != nil {
		return fx, err
	}
	state, room, contexts, rooms, defs, callback := &su.state, su.room, &su.contexts, su.rooms, su.defs, su.callback
	conditional := s.cfg.Room.Conditional(run)
	parsed, err := r.parseOperation(cmd, su.operation(requester, s.cfg.Jobs), su.choices)
	if err != nil {
		return fx, err
	}
	// Room actions and talk have their own paths.
	if parsed.Kind != OperationBattle || parsed.First.EntryID == StockLevelAction {
		return fx, ErrUnavailable
	}
	now := s.cfg.Clock.Now()
	if err := r.Ready(cmd.ActorID, now); err != nil {
		return fx, err
	}
	if assets != nil && parsed.First.EntryID == "job-50-entry-7" {
		assets.StoredItem, assets.StoredTarget = parsed.First.TargetID, parsed.First.Input
	}
	bindRunAction(&parsed.First, callback, defs)
	if parsed.First.Action == "tool" {
		inv, err := s.cfg.Inventories.FindByCharacterID(ctx, cmd.ActorID)
		if err != nil {
			return fx, err
		}
		held, ok := inv.HeldTool()
		if !ok || held.ID == "" || toolEntry(held.DefinitionID) != parsed.First.EntryID {
			return fx, ErrConflict
		}
		if held.DefinitionID == jobRecallItem {
			bindJobRecall(&parsed.First, cmd.ActorID, s.cfg.Jobs)
		}
		consumeHeld(&parsed.First.PlayerAction, cmd.ActorID, held.DefinitionID, held.ID)
	}
	rooms.reportSelection(&parsed.First.PlayerAction, assets)
	reportFieldSuppression(&parsed.First.PlayerAction, contexts.Fields, rooms)
	op := su.playerOperation(s.responds(run))
	op.First = parsed.First.PlayerAction
	if second := parsed.Second; second != nil {
		bindRunAction(second, callback, defs)
		reportFieldSuppression(&second.PlayerAction, contexts.Fields, rooms)
		op.Second = &second.PlayerAction
	}
	released := 0
	if !conditional {
		_, due, err := s.retainedDue(ctx, cmd.ActorID, r.Recipients[cmd.ActorID].Pending)
		if err != nil {
			return fx, err
		}
		released = due.EXP
	}
	op.LevelUp = func(b *corebattle.LifetimeState, rng random.Generator) (bool, error) {
		return s.growTail(b, requester, su, conditional, released, fx.Earnings[requester.ID].EXP, rng)
	}
	op.NPCComment = func() bool {
		// The tame notice precedes delivery, even when the monster box is full.
		return slices.ContainsFunc(fx.Defeats, func(d battle.ExplicitDefeat) bool { return d.Capture }) ||
			state.HasNarration(corebattle.NarrateWarped, corebattle.NarratePassageFound, corebattle.NarrateTreasureScented, corebattle.NarrateTimeFlowed)
	}
	fx.Operation = r.loggedOperation(parsed)
	hadEnemies := r.LivingEnemies()
	consumed, names := consumedCounts(*state), roomNames(state)
	result, err := state.ApplyPlayerOperation(&op, s.cfg.RNG)
	if err != nil {
		return fx, err
	}
	if !result.Accepted {
		if rooms.selection {
			// Only the stored-tool history survives a selection message.
			r.Battle.StoredToolHistory = rooms.history
			return Effects{}, nil
		}
		return fx, ErrUnavailable
	}
	fx.Consumed = addConsumed(fx.Consumed, *state, consumed)
	fx.narrate(r, state, names, s.cfg.Jobs)
	rooms.finishEncounterReplacement(state, &result.Target)
	if err := r.ReconcileCombat(*state, result.Target); err != nil {
		return fx, err
	}
	if result.NormalAction && (op.First.EntryID == "front" || op.First.EntryID == "back") {
		r.syncFormation()
	}
	// Enemies a callback moved out of the frame sit out this operation's
	// response and return last for the next request.
	var memberOnly []string
	for _, id := range result.Target.MemberOnlyIDs {
		if a := r.Actor(id); a != nil && a.HP > 0 && a.TeamID != r.Actor(cmd.ActorID).TeamID && !slices.Contains(r.Enemies, id) && !r.HasBox(id) {
			memberOnly = append(memberOnly, id)
		}
	}
	if result.ResponseReached && !result.Suppressed {
		if npc := r.NextNPC(now); npc != "" {
			if err := s.answerNPC(run, npc, cmd, requester, su, assets, result, now, &fx); err != nil {
				return fx, err
			}
		}
	}
	defeated := hadEnemies && len(memberOnly) == 0 && !r.LivingEnemies()
	for _, id := range memberOnly {
		if a := r.Actor(id); a != nil && a.HP > 0 && !slices.Contains(r.Enemies, id) {
			r.Enemies = append(r.Enemies, id)
		}
	}
	if room.Settle != nil {
		if fx.UnsealDemonKing, err = room.Settle(defeated); err != nil {
			return fx, err
		}
	}
	return fx, nil
}

func (s *Service[R, P]) answerNPC(run *R, npc string, cmd Command, requester *corecharacter.Character, su *combatSetup, assets *corebattle.JobAssets, result corebattle.PlayerOperationResult, now time.Time, fx *Effects) error {
	r := P(run).Host()
	fx.Responder = r.Actor(npc).Name
	converted, err := s.respond(run, npc, cmd.ActorID, su.ports.requesterIcon, requester, &su.level, &su.seals, su.rewards, assets, result.ArithmeticDivisor, result.GuaranteedHit, result.Cursor, su.room, fx)
	if err != nil {
		return err
	}
	if err := r.RecordNPCResponse(npc, now); err != nil {
		return err
	}
	r.adoptConverted(converted, cmd.ActorID, now)
	return nil
}

// respond runs the selected NPC's response on the saved state. Its opponents
// are the living members of other teams in member order. It returns the
// members the response converted to the NPC's side.
func (s *Service[R, P]) respond(run *R, npc, requesterID, requesterIcon string, requester *corecharacter.Character, level *int, seals *corebattle.WeaponSealTable, rewards *corebattle.DefeatRewards, assets *corebattle.JobAssets, divisor int, guaranteedHit bool, cursor corebattle.TargetCursor, room RoomCombat, fx *Effects) ([]string, error) {
	r := P(run).Host()
	team := r.Actor(npc).TeamID
	frame := corebattle.TargetContext{ActorID: npc}
	before := make(map[string]bool, len(r.Battle.Actors))
	for _, a := range r.Battle.Actors {
		before[a.ID] = true
		switch {
		case a.TeamID == team:
			frame.PartyIDs = append(frame.PartyIDs, a.ID)
		case a.HP > 0:
			frame.EnemyIDs = append(frame.EnemyIDs, a.ID)
		default:
			frame.MemberOnlyIDs = append(frame.MemberOnlyIDs, a.ID)
		}
	}
	ports := newRunPorts(frame, level, seals, r.Battle.Fields.Current(), rewards, true, s.cfg.RNG)
	ports.damage.GuaranteedHit = guaranteedHit
	ports.damage.Cursor, ports.defeat.Cursor = cursor, cursor
	op := corebattle.NPCOperation{Damage: ports.damage, Defeat: ports.defeat, Field: corebattle.NamedFieldContext{DamageContext: ports.damage, Death: ports.defeat}, Assets: assets, ArithmeticDivisor: divisor}
	saved := cloneBattle(r.Battle)
	actor := findActor(saved.Actors, npc)
	if assets != nil && actor.HeldToolID == nil && actor.Gear != nil {
		// Encounter payloads store the NPC's hand as its accessory, including an empty slot.
		actor.HeldToolID = new(actor.Gear.AccessoryID)
	}
	burn := false
	register := func(d *skill.BattleDefinitions, work *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		p := runPorts{damage: *f.Damage, defeat: f.Defeat, status: &corebattle.StatusContext{EffectContext: f.Damage.EffectContext, Defeat: f.Defeat}, requesterID: requesterID, requesterIcon: requesterIcon}
		// Boxes are not projected into a response, so every member is empty.
		inspection := make(map[string]corebattle.InspectionContent, len(work.Actors))
		for _, a := range work.Actors {
			inspection[a.ID] = corebattle.InspectionContent{Empty: true}
		}
		callbacks := p.callbacks(room, work, requester, inspection, f.Damage)
		// Selection keys job-84-entry-2 by this flag; its line must match.
		burn = callbacks.LateBreathSong != nil && callbacks.LateBreathSong.BurnStrike
		callbacks.RequesterKills = requester.MonsterKills
		for _, defeat := range fx.Defeats {
			if defeat.StrongKill && !defeat.PvP {
				callbacks.RequesterKills++ // settled after the command
			}
		}
		callbacks.JobEncounters = s.npcEncounters(r, work, f, room.NormalStage)
		if callbacks.JobEncounters != nil {
			p.bindEffectDamage(work, f.Damage, &callbacks.JobEncounters.EffectContext)
		}
		if f.Assets != nil {
			callbacks.JobAssets = &corebattle.JobAssetContext{DamageContext: *f.Damage, DefeatContext: p.defeat, Roster: callbacks.Roster}
			p.bindEffectDamage(work, f.Damage, &callbacks.JobAssets.EffectContext)
		}
		d.RegisterNPCCallbacks(callbacks, f)
		maps.Copy(d.Invocations.Entries, room.NPCEntries)
	}
	seed := skill.NPCDefaultSeed()
	if room.NPCSkills != nil {
		seed = room.NPCSkills
	}
	names := roomNames(&saved)
	res, err := skill.ApplyNPCOperation(&saved, op, seed, register, s.cfg.RNG)
	if err != nil {
		return nil, err
	}
	if label := skill.BindingLabel(res.Choice, burn); label != "" {
		fx.Response = &LoggedOperation{First: LoggedStep{Name: label}}
	}
	// npc_turn replaces $npc_com, its own callback's notices included (_npc_action.cgi:139).
	said := slices.DeleteFunc(loggedNarration(&saved, names, s.cfg.Jobs), func(f LoggedNarration) bool { return f.Kind.NPCRow() })
	fx.ResponseNarration = nameRequesterAccessory(said, findActor(saved.Actors, requesterID))
	r.Battle = saved
	for id, items := range res.Consumed {
		if r.Actor(id).NPC {
			continue // An NPC line's item is battle-local (_battle.cgi:66–69): no inventory to settle.
		}
		if fx.Consumed == nil {
			fx.Consumed = make(map[string][]corebattle.ConsumedItem)
		}
		fx.Consumed[id] = append(fx.Consumed[id], items...)
	}
	// Members the response removed leave the order before the head rotates.
	r.Enemies = slices.DeleteFunc(r.Enemies, func(id string) bool {
		a := r.Actor(id)
		return slices.Contains(frame.PartyIDs, id) && !slices.Contains(res.Target.PartyIDs, id) && (a == nil || a.HP <= 0)
	})
	// Members the response generated join the opposing order last; members it
	// converted go to the caller, whose head rotation must come first.
	var converted []string
	for _, id := range res.Target.PartyIDs {
		a := r.Actor(id)
		switch {
		case a == nil || a.HP <= 0 || slices.Contains(frame.PartyIDs, id):
		case before[id] || a.PuppetOf != "":
			converted = append(converted, id)
		default:
			r.Enemies = append(r.Enemies, id)
		}
	}
	return converted, nil
}

// adoptConverted puts members a response converted at the head of the
// opposing order, after its head rotated: legacy keeps the converted member's
// line in the requester's party block, ahead of the encounter (_npc_action.cgi:
// 146–151). A puppet keeps its player's action time, which for the requester
// is this action's.
func (r *State) adoptConverted(ids []string, requester string, now time.Time) {
	if len(ids) == 0 {
		return
	}
	r.Enemies = append(slices.Clone(ids), r.Enemies...)
	for _, id := range ids {
		switch from := r.Actor(id).PuppetOf; from {
		case "":
		case requester:
			r.LastActions[id] = now
		default:
			r.LastActions[id] = r.LastActions[from] // RecordNPCResponse made the map.
		}
	}
}

// npcEncounters binds job78's room bodies for a response. npc_turn restores
// the members after the body (_npc_action.cgi:141–151), discarding set_monster's
// list, so an NPC's bypass jump keeps the encounter: only the all-member reset
// (its revival pass on the NPC's side) and the floor counter remain
// (_skill.cgi:6116–6133). The NPC's enemies are never boxes, so treasure retry
// finds none. f is the working frame the response executes on.
func (s *Service[R, P]) npcEncounters(r *State, work *corebattle.LifetimeState, f *corebattle.CallbackContext, normalStage bool) *corebattle.JobEncounterContext {
	if f.Defeat == nil {
		return nil
	}
	room := &corebattle.JobRoomContext{ActorID: f.ActorID, NormalStage: normalStage, Floor: r.Round}
	reset := func() corebattle.EquipmentResetContext {
		reset := f.Defeat.EquipmentResetContext
		reset.TargetContext = f.TargetContext
		return reset
	}
	room.Validate = func(id string) error {
		if id != "job-78-entry-2" {
			return corebattle.ErrUnsupportedEffect
		}
		current := reset()
		return battle.ValidateResetAll(work, &current, random.Default())
	}
	room.Apply = func(id string) (corebattle.TargetContext, error) {
		if id != "job-78-entry-2" {
			return f.TargetContext, corebattle.ErrUnsupportedEffect
		}
		current := reset()
		if err := battle.ResetAll(work, &current, s.cfg.RNG); err != nil {
			return f.TargetContext, err
		}
		r.Round++
		room.Floor, room.Cursor = r.Round, current.Cursor
		return f.TargetContext, nil
	}
	return &corebattle.JobEncounterContext{DamageContext: *f.Damage, DefeatContext: f.Defeat, Room: room}
}

func consumedCounts(s corebattle.LifetimeState) map[string]int {
	counts := make(map[string]int, len(s.Actors))
	for _, a := range s.Actors {
		counts[a.ID] = len(a.ConsumedItems)
	}
	return counts
}

func addConsumed(dst map[string][]corebattle.ConsumedItem, s corebattle.LifetimeState, before map[string]int) map[string][]corebattle.ConsumedItem {
	for _, a := range s.Actors {
		if n := before[a.ID]; !a.NPC && len(a.ConsumedItems) > n {
			if dst == nil {
				dst = make(map[string][]corebattle.ConsumedItem)
			}
			dst[a.ID] = append(dst[a.ID], a.ConsumedItems[n:]...)
		}
	}
	return dst
}
