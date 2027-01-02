package runhost

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
)

// StockLevelAction applies saved-EXP stock levels as an operation (system.cgi:49–67).
const StockLevelAction = "stock-level"

// Command serializes one explicit operation; observation never calls it.
// Transaction: WithRunForUpdate. Lock Order: runs(0) -> all characters(2, sorted) -> settler(3/4/5/8) -> room records (Effects.Settled) -> retained recipients(8) -> exit effects(8) -> Replay source.
func (s *Service[R, P]) Command(ctx context.Context, cmd Command) (Receipt, error) {
	if err := s.authorize(ctx, cmd.PlayerID, cmd.ActorID); err != nil {
		return Receipt{}, err
	}
	if strings.TrimSpace(cmd.ID) == "" || len(cmd.ID) > 128 || cmd.RunID == "" || cmd.Action == "enroll" || cmd.Action == "join" {
		return Receipt{}, ErrConflict
	}
	var result Receipt
	var unsealers []corebattle.LifetimeActor
	var runName string
	var committed func(context.Context)
	var kickAttempt string
	if cmd.Action == "kick" {
		kickAttempt = id.New()
	}
	err := s.cfg.Store.WithRunForUpdate(ctx, cmd.RunID, false, func(ctx context.Context) error {
		if old, err := s.findCommandReceipt(ctx, cmd); err != nil || old != nil {
			if old != nil {
				result = *old
			}
			return err
		}
		run, version, place, err := s.loadCommandRun(ctx, cmd)
		if err != nil {
			return err
		}
		r := P(run).Host()
		if r.Watching(cmd.ActorID) {
			result, err = s.exitWatching(ctx, run, cmd, version)
			return err
		}
		ctx = commandContext(ctx, r.ID)
		locked, err := s.lockCommandCharacters(ctx, r, cmd.ActorID)
		if err != nil {
			return err
		}
		if place {
			if err := s.loadPlaceRecipient(ctx, r, cmd.ActorID); err != nil {
				return err
			}
		}
		now := s.cfg.Clock.Now()
		round, stageID := r.Round, r.StageID
		scene := s.beginScene(run, cmd.ID, cmd.ActorID)
		releaseStock := !s.cfg.Room.Conditional(run)
		wasLeader := r.LeaderID == cmd.ActorID
		dispatched, err := s.dispatchCommand(ctx, run, cmd, &locked.requester, locked.ids, now)
		if err != nil {
			return err
		}
		var tames []battle.MonsterTameResult
		var departures commandDepartures
		if cmd.Action != "cleanup" && cmd.Action != StockLevelAction {
			tames, err = s.settleCommand(ctx, run, cmd.ActorID, releaseStock, dispatched.room.exited, locked.deleted, &dispatched.room.Effects, dispatched.request)
			if err != nil {
				return err
			}
			departures, err = s.applyDepartures(ctx, run, cmd, locked.requester, dispatched.room, now)
			if err != nil {
				return err
			}
		}
		fx := dispatched.room.Effects
		// Legacy $mes paths (no RoomActivity) and a disposing exit write no row (party.cgi:25).
		if fx.RoomActivity && (len(r.Roster) > 0 || r.Retained) {
			op := dispatched.op
			if fx.Operation != nil {
				op = fx.Operation
			}
			r.logCommand(s.logLimit(), now, locked.requester, op, fx, dispatched.room.box, dispatched.room.exited && wasLeader)
			if err := s.stageScene(ctx, r, scene, r.visibleLog("")); err != nil {
				return err
			}
		}
		r.PruneFallenNPCs(cmd.ActorID)
		if fx.UnsealDemonKing {
			unsealers, runName = r.unsealingParty(), r.Admission.Name
		}
		committed = fx.Committed
		if fx.RoomActivity && (len(r.Roster) > 0 || r.Retained) {
			r.LastActivity = now
		}
		// A member puppeted by this command no longer has an action time.
		if fx.ActorActivity && slices.Contains(r.Roster, cmd.ActorID) {
			r.LastActions[cmd.ActorID] = now
		}
		if r.TimedOut || len(r.Roster) == 0 && !r.Retained {
			departures.left = append(departures.left, r.releaseWatchers()...)
		}
		r.commit(cmd.ActorID, round, stageID)
		if err := s.saveCommandRecipients(ctx, r, locked.ids, locked.deleted, departures.left); err != nil {
			return err
		}
		if err := s.cfg.Store.SaveRun(ctx, *run, version); err != nil {
			return err
		}
		savedKickAttempt := ""
		if departures.kick != nil {
			savedKickAttempt = kickAttempt
		}
		result = Receipt{Command: cmd, Version: r.Version, Round: r.Round, Box: dispatched.room.box, Recipient: r.Recipients[cmd.ActorID], Disposition: r.Recipients[cmd.ActorID].Disposition, MonsterTames: tames, BlockedByStatus: dispatched.room.blockedByStatus, Delivery: departures.delivery, BattleSummary: departures.summary, ReplayCopy: departures.replayCopy, Kick: departures.kick, KickAttempt: savedKickAttempt}
		return s.cfg.Store.SaveRunReceipt(ctx, result)
	})
	if err == nil && len(unsealers) > 0 && s.cfg.Unsealed != nil {
		s.cfg.Unsealed(ctx, runName, unsealers)
	}
	if err == nil && committed != nil {
		committed(ctx)
	}
	result, err = s.resolveReceipt(ctx, cmd, result, err)
	if err == nil {
		// Only the call that committed the kick notifies, also after a lost acknowledgement.
		if k := result.Kick; k != nil && result.KickAttempt == kickAttempt {
			s.cfg.PublishKick(ctx, placelog.Kick{Lobby: placelog.QuestLobbyPlace, RoomName: k.Room, LeaderID: cmd.ActorID, LeaderName: k.Leader, TargetID: k.TargetID})
		}
		s.publishReplay(ctx, &result)
	}
	if err == nil && cmd.Action == "cleanup" {
		err = s.RecoverTimeout(ctx, cmd.PlayerID, cmd.ActorID, cmd.RunID)
	}
	return result, err
}

type lockedCharacters struct {
	ids       []string
	deleted   map[string]bool
	requester corecharacter.Character
}

type commandDispatch struct {
	room    roomOperation
	op      *LoggedOperation
	request battle.ApplyPostBattleRequest
}

func (s *Service[R, P]) findCommandReceipt(ctx context.Context, cmd Command) (*Receipt, error) {
	old, err := s.cfg.Store.FindRunReceipt(ctx, cmd.RunID, cmd.ID)
	if err != nil || old == nil {
		return nil, err
	}
	if old.Command.PlayerID != cmd.PlayerID || old.Command.ActorID != cmd.ActorID {
		return nil, ErrForbidden
	}
	if old.Command != cmd {
		return nil, ErrConflict
	}
	return old, nil
}

func (s *Service[R, P]) loadCommandRun(ctx context.Context, cmd Command) (*R, int, bool, error) {
	run, err := s.cfg.Store.FindRun(ctx, cmd.RunID)
	if err != nil {
		return nil, 0, false, err
	}
	if run == nil {
		return nil, 0, false, ErrNotFound
	}
	r := P(run).Host()
	if r.Encoding != 1 || r.Kind != s.cfg.Kind {
		return nil, 0, false, ErrRecovery
	}
	// A banished player is no longer enrolled; its exit comes from LeaveRoom,
	// where a spectator holds no current version.
	place := cmd.Action == "exit" && r.HoldsPlace(cmd.ActorID)
	if !place && !r.Enrolled(cmd.ActorID) || r.Recipients[cmd.ActorID].PlayerID != cmd.PlayerID {
		return nil, 0, false, ErrForbidden
	}
	version := r.Version
	if !place && !r.accepts(cmd) {
		return nil, 0, false, ErrConflict
	}
	if r.TimedOut {
		if place {
			return nil, 0, false, ErrNotFound // auto_delete_quest removed the room and its lines
		}
		return nil, 0, false, ErrRecovery
	}
	return run, version, place, nil
}

func (s *Service[R, P]) exitWatching(ctx context.Context, run *R, cmd Command, version int) (Receipt, error) {
	r := P(run).Host()
	if err := r.leaveWatching(cmd); err != nil {
		return Receipt{}, err
	}
	r.Version++
	if err := s.cfg.Store.SaveRunRecipient(ctx, r.ID, cmd.ActorID, r.Recipients[cmd.ActorID]); err != nil {
		return Receipt{}, err
	}
	if err := s.cfg.Store.SaveRun(ctx, *run, version); err != nil {
		return Receipt{}, err
	}
	result := Receipt{Command: cmd, Version: r.Version, Round: r.Round, Recipient: r.Recipients[cmd.ActorID], Disposition: r.Recipients[cmd.ActorID].Disposition}
	return result, s.cfg.Store.SaveRunReceipt(ctx, result)
}

func (s *Service[R, P]) lockCommandCharacters(ctx context.Context, r *State, actorID string) (lockedCharacters, error) {
	var locked lockedCharacters
	// A standing place may be charged or settled too.
	err := economy.LockInOrder(ctx, slices.Concat(r.Roster, r.places()), func(ctx context.Context, id string) error {
		c, err := s.cfg.Characters.FindByIDForUpdate(ctx, id)
		if errors.Is(err, corecharacter.ErrNotFound) && id != actorID {
			if locked.deleted == nil {
				locked.deleted = make(map[string]bool)
			}
			locked.deleted[id] = true
			return nil // a deleted member is skipped (system.cgi regist_you_data)
		}
		if err != nil {
			return err
		}
		if c.PlayerID != r.Recipients[id].PlayerID {
			return ErrForbidden
		}
		if id == actorID {
			locked.requester = c
		}
		if id == actorID || !r.HoldsPlace(id) {
			locked.ids = append(locked.ids, id)
		}
		return nil
	})
	return locked, err
}

func (s *Service[R, P]) loadPlaceRecipient(ctx context.Context, r *State, actorID string) error {
	active, err := s.cfg.Store.FindActorRun(ctx, actorID)
	if err != nil {
		return err
	}
	if active != nil {
		return ErrBusy
	}
	// The ledger, not this snapshot, owns a removed recipient. Its
	// claims hold the character lock, so this read is current; the
	// retained claim below pays the stock counted as applied here.
	p, err := s.cfg.Store.FindRunRecipient(ctx, r.ID, actorID)
	if err != nil {
		return err
	}
	if p.Applied, err = AddEarnings(p.Applied, p.Pending); err != nil {
		return err
	}
	p.Pending = Earnings{}
	r.Recipients[actorID] = p
	return nil
}

func (s *Service[R, P]) dispatchCommand(ctx context.Context, run *R, cmd Command, requester *corecharacter.Character, ids []string, now time.Time) (commandDispatch, error) {
	r := P(run).Host()
	// Releases credit EXP without growth; only an action tail levels (get_stock).
	out := commandDispatch{
		request: battle.ApplyPostBattleRequest{
			CharacterIDs:          ids,
			PreserveEarnedRewards: true,
			RecipientRewards:      map[string]corebattle.Reward{},
			DeferGrowth:           true,
		},
	}
	switch {
	case cmd.Action == "cleanup":
		if !now.After(r.LastActivity.Add(s.cfg.Idle.Timeout)) {
			return commandDispatch{}, ErrConflict
		}
		if err := s.timeout(ctx, run, now); err != nil {
			return commandDispatch{}, err
		}
	case cmd.Action == StockLevelAction:
		if err := s.stockLevel(ctx, run, cmd, *requester, now, &out.room.Effects); err != nil {
			return commandDispatch{}, err
		}
		out.room.RoomActivity, out.room.ActorActivity = true, true
		out.op = &LoggedOperation{First: r.loggedStep(stockLabel, "", "")}
	case cmd.Action == "chest" || cmd.Action == "exit" || cmd.Action == "kick" || slices.Contains(s.cfg.Room.Actions(), cmd.Action):
		if err := s.ready(r, cmd.ActorID, now); err != nil {
			return commandDispatch{}, err
		}
		// Names are taken before the operation changes the room.
		out.op = &LoggedOperation{First: r.loggedStep(s.roomLabel(run, cmd.ActorID, cmd.Action), cmd.TargetID, cmd.Input)}
		room, err := s.executeRoomOperation(ctx, run, cmd, requester, &out.request, now)
		if err != nil {
			return commandDispatch{}, err
		}
		out.room = room
		out.request.RecipientCharacterID, out.request.ExplicitDefeats = cmd.ActorID, out.room.Defeats
		out.request.UnsealDemonKing = out.room.UnsealDemonKing
	default:
		effects, err := s.executeCombat(ctx, run, cmd)
		if err != nil {
			return commandDispatch{}, err
		}
		out.room.Effects = effects
		out.request.UnsealDemonKing = effects.UnsealDemonKing
		out.request.RecipientCharacterID, out.request.ExplicitDefeats = cmd.ActorID, effects.Defeats
	}
	return out, nil
}

// offered rejects a command the room's add_battle_action does not list for the
// actor, which legacy's dispatcher refuses (_battle.cgi:640), and applies the
// choice's target check.
func (s *Service[R, P]) offered(run *R, cmd Command) error {
	for _, c := range s.cfg.CombatRoom.Choices(run, cmd.ActorID) {
		if c.Action != cmd.Action {
			continue
		}
		if c.Check != nil {
			return c.Check(cmd.TargetID)
		}
		return nil
	}
	return ErrInvalidAction
}
