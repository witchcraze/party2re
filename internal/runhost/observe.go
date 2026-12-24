package runhost

import (
	"context"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/skill"
)

// roomResetKey carries the active operation's callback into nested room
// creation (e.g. a special boss field). Executable ports never enter State.
type roomResetKey struct{}

// combatSetup is one operation's ports on the actor's projected combat
// state. Execution and discovery share it, so a listed choice is admitted by
// the same definitions that execute it. Ports hold pointers into the setup.
type combatSetup struct {
	def        job.Definition
	state      corebattle.LifetimeState
	seals      corebattle.WeaponSealTable
	reset      corebattle.EquipmentResetContext
	resetLevel int
	level      int
	room       RoomCombat
	choices    []Choice
	rewards    *corebattle.DefeatRewards
	ports      runPorts
	contexts   skill.PlayerCallbackContexts
	rooms      *roomPorts
	defs       skill.BattleDefinitions
	callback   corebattle.CallbackContext
}

func (su *combatSetup) operation(requester *corecharacter.Character, jobs job.DefinitionProvider) OperationContext {
	return OperationContext{Definitions: su.defs, Callback: su.callback, Requester: requester, Jobs: jobs, Arithmetic: su.contexts.Arithmetic, Fields: su.contexts.Fields, ToolInputs: su.room.ToolInputs}
}

// setupCombat builds the ports for actor on run. Room callbacks mutate only
// run; fx receives defeat earnings when the operation executes.
func (s *Service[R, P]) setupCombat(ctx context.Context, run *R, actor string, requester *corecharacter.Character, assets *corebattle.JobAssets, fx *Effects) (*combatSetup, error) {
	if s.cfg.Jobs == nil {
		return nil, ErrUnavailable
	}
	def, err := s.cfg.Jobs.FindByID(requester.JobID)
	if err != nil {
		return nil, err
	}
	su, err := s.setupTurn(ctx, run, actor, requester, assets, fx)
	if err != nil {
		return nil, err
	}
	su.def = def
	return su, nil
}

func (s *Service[R, P]) setupTurn(ctx context.Context, run *R, actor string, requester *corecharacter.Character, assets *corebattle.JobAssets, fx *Effects) (*combatSetup, error) {
	r := P(run).Host()
	blessing, err := battle.ActiveBlessing(ctx, s.cfg.Blessings, actor)
	if err != nil {
		return nil, err
	}
	requesterIcon, err := battle.ResolveActorAppearance(ctx, s.cfg.Appearances, *requester)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	su := &combatSetup{resetLevel: requester.Level, level: requester.Level}
	var frame corebattle.TargetContext
	var inspection map[string]corebattle.InspectionContent
	if su.state, frame, inspection, err = r.ProjectCombat(actor); err != nil {
		return nil, err
	}
	if su.seals, err = battle.BuildWeaponSealTable(findActor(su.state.Actors, actor).Participant, s.cfg.RNG); err != nil {
		return nil, err
	}
	if su.reset, err = r.ResetContext(ctx, actor, &su.resetLevel); err != nil {
		return nil, err
	}
	ctx = context.WithValue(ctx, roomResetKey{}, &su.reset)
	if s.cfg.CombatRoom != nil {
		if su.room, err = s.cfg.CombatRoom.Combat(ctx, run, actor, &su.reset, assets != nil); err != nil {
			return nil, err
		}
		su.choices = s.cfg.CombatRoom.Choices(run, actor)
	}
	su.rewards = defeatRewards(r, su.room, *requester, blessing, s.cfg.Room.Conditional(run), s.cfg.RNG, fx)
	su.ports = newRunPorts(frame, &su.level, &su.seals, su.state.Fields.Current(), su.rewards, false, s.cfg.RNG)
	su.reset.Deaths, su.reset.Seals = su.ports.status, &su.seals
	su.ports.requesterIcon = requesterIcon
	su.ports.damage.Defeat = su.ports.defeat
	if s.cfg.BattleSummary && fx != nil {
		su.ports.damage.OnDamage = func(actorID string, amount int) {
			if slices.Contains(r.Roster, actorID) {
				fx.recordDamage(actorID, amount)
			}
		}
	}
	su.contexts = su.ports.callbacks(su.room, &su.state, requester, inspection, &su.ports.damage)
	su.contexts.Tools.RequesterMaxHP = &requester.Stats.MaxHP
	su.rooms = bindRoomPorts(r, su.room, &su.state, frame, &su.reset, &su.contexts, &su.ports, assets)
	var base skill.BattleDefinitions
	base.RegisterPlayerCallbacks(su.contexts, len(frame.PartyIDs))
	base.RegisterGemCallbacks(su.contexts, &su.ports.damage)
	// Job50's stored child reads base's catalog, so effect overrides go there.
	for id, effect := range su.room.ToolEffects {
		base.Invocations.Entries[toolEntry(id)] = effect
	}
	su.defs = withHeldTravel(r, base, su.room.Tools, su.rooms)
	su.callback = corebattle.CallbackContext{TargetContext: frame, Damage: &su.ports.damage, Status: su.ports.status, Defeat: su.ports.defeat, Inspection: inspection, Assets: assets}
	return su, nil
}

// Observation is an actor's read-only view of its run: public encounter
// facts, the actor's own ledger and the operations it can submit now.
type Observation struct {
	ActorRun
	Speed int
	// ReadyAt is when the actor's action interval elapses; IdleAt is when the
	// room becomes due for idle cleanup. Both use the server clock.
	ReadyAt, IdleAt, Now time.Time
	Actors               []ObservedActor
	Boxes                []ObservedBox
	Choices              []OperationChoice
	// SecondOperation reports whether a battle operation may carry an
	// additional one now.
	SecondOperation bool
	Mode            string
	Field           ObservedField
	// Log is the room log the actor may see, newest first.
	Log  []LogRow
	Room any
}

// ObservedBox hides an unopened box's content.
type ObservedBox struct {
	ID, Name, OpenedBy, ItemName string
	Defeated                     bool
}

// ObserveRun reads actor's run without a lock and without changing it.
// Discovery runs on a decoded copy; nil means no owned run.
func (s *Service[R, P]) ObserveRun(ctx context.Context, player, actor string) (*Observation, error) {
	run, r, err := s.ownedActorRun(ctx, player, actor)
	if err != nil || run == nil {
		return nil, err
	}
	if r.Kind != s.cfg.Kind {
		return nil, nil
	}
	now := s.cfg.Clock.Now()
	obs := &Observation{
		ActorRun: *actorRun(r, actor, now),
		Speed:    r.Admission.Speed,
		ReadyAt:  r.LastActions[actor].Add(time.Duration(r.Admission.Speed) * time.Second),
		IdleAt:   r.LastActivity.Add(idleTimeout),
		Now:      now,
		Mode:     r.Admission.Mode,
		Field:    observedField(r.Battle.Fields),
	}
	if r.LastActions[actor].IsZero() {
		obs.ReadyAt = now // not acted yet: ready now, not at year 1 plus the speed
	}
	if s.cfg.ObserveRoom != nil {
		obs.Room = s.cfg.ObserveRoom(run, actor)
	}
	obs.Actors, obs.Boxes, obs.Log = observedActors(r), observedBoxes(r), r.visibleLog(actor)
	if r.TimedOut {
		return obs, nil
	}
	if r.Watching(actor) {
		// A watcher has a spectator's choices; its にげる is a run command.
		if obs.Choices, err = r.DiscoverOperations(Command{ActorID: actor}, OperationContext{}, nil); err != nil {
			return nil, err
		}
		for i, c := range obs.Choices {
			obs.Choices[i].Submittable = c.Action == "exit" || c.Kind.Talk()
		}
		return obs, nil
	}
	requester, err := s.cfg.Characters.FindByID(ctx, actor)
	if err != nil {
		return nil, err
	}
	assets, err := s.observedJobAssets(ctx, actor, requester)
	if err != nil {
		return nil, err
	}
	su, err := s.setupCombat(ctx, run, actor, &requester, assets, &Effects{})
	if err != nil {
		return nil, err
	}
	op := su.operation(&requester, s.cfg.Jobs)
	if obs.Choices, err = r.DiscoverOperations(Command{ActorID: actor}, op, su.choices); err != nil {
		return nil, err
	}
	obs.SecondOperation = acceptsSecond(r.Actor(actor))
	chest, err := r.chestAdmitted(actor, op, su.choices)
	if err != nil {
		return nil, err
	}
	// The Gateway's run_invite writes invite outside the run.
	for i, c := range obs.Choices {
		obs.Choices[i].Submittable = c.Kind.Talk() || c.Kind == OperationBattle && !c.Gated || (c.Action == "exit" || c.Action == "invite" || c.Action == "kick") && !c.Gated || c.Action == "chest" && chest ||
			c.Kind == OperationRoom && !c.Gated && slices.Contains(s.cfg.Room.Actions(), c.Action)
	}
	return obs, nil
}

func observedActors(r *State) []ObservedActor {
	var actors []ObservedActor
	for _, a := range r.Battle.Actors {
		member := ObserveActor(a)
		member.Enemy, member.Leader = slices.Contains(r.Enemies, a.ID), a.ID == r.LeaderID
		actors = append(actors, member)
	}
	return actors
}

func observedBoxes(r *State) []ObservedBox {
	var boxes []ObservedBox
	for _, b := range r.Boxes {
		box := ObservedBox{ID: b.ID, Name: b.Name, OpenedBy: b.OpenedBy, Defeated: b.Defeated}
		if b.OpenedBy != "" {
			box.ItemName = b.ItemName
		}
		boxes = append(boxes, box)
	}
	return boxes
}

// chestAdmitted reports whether しらべる admits some unopened box. Untargeted
// discovery gates the chest choice because it binds no box.
func (r *State) chestAdmitted(actor string, ctx OperationContext, room []Choice) (bool, error) {
	ops, err := r.operations(Command{ActorID: actor}, ctx, room)
	if err != nil {
		return false, err
	}
	c, ok := ops.typed("chest")
	if !ok {
		return false, nil
	}
	for _, b := range r.Boxes {
		if !b.IsUnopened() {
			continue
		}
		_, err := ops.bind(c, b.ID, "")
		if err == nil {
			return true, nil
		}
		if !isChoiceRejection(err) {
			return false, err
		}
	}
	return false, nil
}
