package runhost

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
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
	var left []string
	var kickAttempt string
	if cmd.Action == "kick" {
		kickAttempt = id.New()
	}
	err := s.cfg.Store.WithRunForUpdate(ctx, cmd.RunID, false, func(ctx context.Context) error {
		old, err := s.cfg.Store.FindRunReceipt(ctx, cmd.RunID, cmd.ID)
		if err != nil {
			return err
		}
		if old != nil {
			if old.Command.PlayerID != cmd.PlayerID || old.Command.ActorID != cmd.ActorID {
				return ErrForbidden
			}
			if old.Command != cmd {
				return ErrConflict
			}
			result = *old
			return nil
		}
		run, err := s.cfg.Store.FindRun(ctx, cmd.RunID)
		if err != nil {
			return err
		}
		if run == nil {
			return ErrNotFound
		}
		r := P(run).Host()
		if r.Encoding != 1 || r.Kind != s.cfg.Kind {
			return ErrRecovery
		}
		// A banished player is no longer enrolled; its exit comes from LeaveRoom,
		// where a spectator holds no current version.
		place := cmd.Action == "exit" && r.HoldsPlace(cmd.ActorID)
		if !place && !r.Enrolled(cmd.ActorID) || r.Recipients[cmd.ActorID].PlayerID != cmd.PlayerID {
			return ErrForbidden
		}
		version := r.Version
		if !place && version != cmd.Version {
			return ErrConflict
		}
		if r.TimedOut {
			if place {
				return ErrNotFound // auto_delete_quest removed the room and its lines
			}
			return ErrRecovery
		}
		if r.Watching(cmd.ActorID) {
			if err := r.leaveWatching(cmd); err != nil {
				return err
			}
			r.Version++
			if err := s.cfg.Store.SaveRunRecipient(ctx, r.ID, cmd.ActorID, r.Recipients[cmd.ActorID]); err != nil {
				return err
			}
			if err := s.cfg.Store.SaveRun(ctx, *run, cmd.Version); err != nil {
				return err
			}
			result = Receipt{Command: cmd, Version: r.Version, Round: r.Round, Recipient: r.Recipients[cmd.ActorID], Disposition: r.Recipients[cmd.ActorID].Disposition}
			return s.cfg.Store.SaveRunReceipt(ctx, result)
		}
		var ids []string
		var deleted map[string]bool
		var requester corecharacter.Character
		ctx = commandContext(ctx, r.ID)
		// A standing place may be charged or settled too.
		if err := economy.LockInOrder(ctx, slices.Concat(r.Roster, r.places()), func(ctx context.Context, id string) error {
			c, err := s.cfg.Characters.FindByIDForUpdate(ctx, id)
			if errors.Is(err, corecharacter.ErrNotFound) && id != cmd.ActorID {
				if deleted == nil {
					deleted = make(map[string]bool)
				}
				deleted[id] = true
				return nil // a deleted member is skipped (system.cgi regist_you_data)
			}
			if err != nil {
				return err
			}
			if c.PlayerID != r.Recipients[id].PlayerID {
				return ErrForbidden
			}
			if id == cmd.ActorID {
				requester = c
			}
			if id == cmd.ActorID || !r.HoldsPlace(id) {
				ids = append(ids, id)
			}
			return nil
		}); err != nil {
			return err
		}
		if place {
			active, err := s.cfg.Store.FindActorRun(ctx, cmd.ActorID)
			if err != nil {
				return err
			}
			if active != nil {
				return ErrBusy
			}
			// The ledger, not this snapshot, owns a removed recipient. Its
			// claims hold the character lock, so this read is current; the
			// retained claim below pays the stock counted as applied here.
			p, err := s.cfg.Store.FindRunRecipient(ctx, r.ID, cmd.ActorID)
			if err != nil {
				return err
			}
			if p.Applied, err = AddEarnings(p.Applied, p.Pending); err != nil {
				return err
			}
			p.Pending = Earnings{}
			r.Recipients[cmd.ActorID] = p
		}
		now := s.cfg.Clock.Now()
		scene := s.beginScene(run, cmd.ID, cmd.ActorID)
		replayCopy := ""
		releaseStock := !s.cfg.Room.Conditional(run)
		effects := Effects{}
		// Releases credit EXP without growth; only an action tail levels (get_stock).
		request := battle.ApplyPostBattleRequest{CharacterIDs: ids, PreserveEarnedRewards: true, RecipientRewards: map[string]corebattle.Reward{}, DeferGrowth: true}
		var box *TreasureBox
		var tames []battle.MonsterTameResult
		var blockedByStatus string
		var delivery *DeliveryOutcome
		var summary *BattleSummary
		var kick *KickNotice
		kicked := ""
		exited := false
		wasLeader := r.LeaderID == cmd.ActorID
		var op *LoggedOperation
		switch {
		case cmd.Action == "cleanup":
			if !now.After(r.LastActivity.Add(s.cfg.Idle.Timeout)) {
				return ErrConflict
			}
			if err := s.timeout(ctx, run, now); err != nil {
				return err
			}
		case cmd.Action == StockLevelAction:
			if err := s.stockLevel(ctx, run, cmd, requester, now, &effects); err != nil {
				return err
			}
			effects.RoomActivity, effects.ActorActivity = true, true
			op = &LoggedOperation{First: r.loggedStep(stockLabel, "", "")}
		case cmd.Action == "chest" || cmd.Action == "exit" || cmd.Action == "kick" || slices.Contains(s.cfg.Room.Actions(), cmd.Action):
			if err := s.ready(r, cmd.ActorID, now); err != nil {
				return err
			}
			// Names are taken before the operation changes the room.
			op = &LoggedOperation{First: r.loggedStep(s.roomLabel(run, cmd.ActorID, cmd.Action), cmd.TargetID, cmd.Input)}
			room, err := s.executeRoomOperation(ctx, run, cmd, &requester, &request, now)
			if err != nil {
				return err
			}
			effects, box, exited, blockedByStatus, kicked = room.Effects, room.box, room.exited, room.blockedByStatus, room.kicked
			request.RecipientCharacterID, request.ExplicitDefeats = cmd.ActorID, effects.Defeats
			request.UnsealDemonKing = effects.UnsealDemonKing
		default:
			var err error
			effects, err = s.executeCombat(ctx, run, cmd)
			if err != nil {
				return err
			}
			request.UnsealDemonKing = effects.UnsealDemonKing
			request.RecipientCharacterID, request.ExplicitDefeats = cmd.ActorID, effects.Defeats
		}
		if cmd.Action != "cleanup" && cmd.Action != StockLevelAction {
			releaseStock = (releaseStock && effects.ReleaseStock) || exited
			if exited && s.cfg.Room.Conditional(run) {
				delete(effects.Earnings, cmd.ActorID)
			}
			if err := r.RecordEarnings(effects.Earnings, s.cfg.Room.Conditional(run)); err != nil {
				return err
			}
			if s.cfg.BattleSummary {
				if err := r.recordBattle(effects); err != nil {
					return err
				}
				if !s.cfg.Room.Conditional(run) {
					if err := r.recordBattleEarnings(effects.Earnings); err != nil {
						return err
					}
				}
			}
			var retained []RetainedEarnings
			if releaseStock {
				recipient := r.Recipients[cmd.ActorID]
				var due Earnings
				var err error
				retained, due, err = s.retainedDue(ctx, cmd.ActorID, recipient.Pending)
				if err != nil {
					return err
				}
				request.RecipientRewards[cmd.ActorID] = Reward(due)
			}
			for id := range deleted {
				delete(effects.Consumed, id)
			}
			if err := s.resolveConsumed(ctx, r, cmd.ActorID, effects.Consumed); err != nil {
				return err
			}
			request.BattleResult.ConsumedItems = effects.Consumed
			response, err := s.cfg.Settler.ApplyPostBattleResult(ctx, request)
			if err != nil {
				return err
			}
			tames = response.MonsterTames[cmd.ActorID]
			effects.ResponseNarration = concludeTames(effects.ResponseNarration, tames)
			if effects.Settled != nil {
				if err := effects.Settled(ctx); err != nil {
					return err
				}
				// A record raised by settlement precedes the advance (vs_challenge.cgi:46–52).
				advance := effects.ResponseNarration
				effects.ResponseNarration = nil
				effects.narrate(r, &r.Battle, nil, s.cfg.Jobs)
				effects.ResponseNarration = append(effects.ResponseNarration, advance...)
			}
			if releaseStock {
				recipient := r.Recipients[cmd.ActorID]
				recipient.Applied, err = AddEarnings(recipient.Applied, recipient.Pending)
				if err != nil {
					return err
				}
				recipient.Pending = Earnings{}
				r.Recipients[cmd.ActorID] = recipient
				if err := s.settleRetained(ctx, cmd.ActorID, retained); err != nil {
					return err
				}
			}
			if left, err = s.banish(ctx, run, effects.freesPlaces()); err != nil {
				return err
			}
			if kicked != "" {
				if err := s.removeKicked(ctx, r, kicked, now); err != nil {
					return err
				}
				left = append(left, kicked)
				kick = &KickNotice{Room: r.Admission.Name, Leader: requester.Name, TargetID: kicked}
			}
			r.releasePuppets()
			if exited {
				var err error
				// nigeru copies before its own rows and scene.
				if s.cfg.Scenes != nil {
					if replayCopy, err = s.cfg.Scenes.StageExitCopy(ctx, r.ID, cmd.ID, cmd.ActorID); err != nil {
						return err
					}
				}
				if s.cfg.BattleSummary {
					summary = r.exitBattleSummary(cmd.ActorID, now)
				}
				if delivery, err = s.finishExit(ctx, run, cmd.ActorID); err != nil {
					return err
				}
			}
		}
		// Legacy $mes paths (no RoomActivity) and a disposing exit write no row (party.cgi:25).
		if effects.RoomActivity && (len(r.Roster) > 0 || r.Retained) {
			if effects.Operation != nil {
				op = effects.Operation
			}
			r.logCommand(s.logLimit(), now, requester, op, effects, box, exited && wasLeader)
			if err := s.stageScene(ctx, r, scene, r.visibleLog("")); err != nil {
				return err
			}
		}
		r.PruneFallenNPCs(cmd.ActorID)
		if effects.UnsealDemonKing {
			unsealers, runName = r.unsealingParty(), r.Admission.Name
		}
		committed = effects.Committed
		if effects.RoomActivity && (len(r.Roster) > 0 || r.Retained) {
			r.LastActivity = now
		}
		// A member puppeted by this command no longer has an action time.
		if effects.ActorActivity && slices.Contains(r.Roster, cmd.ActorID) {
			r.LastActions[cmd.ActorID] = now
		}
		if r.TimedOut || len(r.Roster) == 0 && !r.Retained {
			left = append(left, r.releaseWatchers()...)
		}
		r.Version++
		recipients := make([]string, 0, len(r.Recipients))
		for id := range r.Recipients {
			recipients = append(recipients, id)
		}
		slices.Sort(recipients)
		for _, id := range recipients {
			// After removal the ledger owns the recipient's stock: a retained
			// claim or a rejoin changes the row, never this snapshot.
			if r.Recipients[id].Disposition == DispositionRemoved && !slices.Contains(left, id) {
				continue
			}
			if deleted[id] {
				continue
			}
			if !slices.Contains(ids, id) {
				if _, err := s.cfg.Characters.FindByID(ctx, id); errors.Is(err, corecharacter.ErrNotFound) {
					continue // a deleted watcher or departed recipient is skipped (system.cgi regist_you_data)
				} else if err != nil {
					return err
				}
			}
			if err := s.cfg.Store.SaveRunRecipient(ctx, r.ID, id, r.Recipients[id]); err != nil {
				return err
			}
		}
		if err := s.cfg.Store.SaveRun(ctx, *run, version); err != nil {
			return err
		}
		savedKickAttempt := ""
		if kick != nil {
			savedKickAttempt = kickAttempt
		}
		result = Receipt{Command: cmd, Version: r.Version, Round: r.Round, Box: box, Recipient: r.Recipients[cmd.ActorID], Disposition: r.Recipients[cmd.ActorID].Disposition, MonsterTames: tames, BlockedByStatus: blockedByStatus, Delivery: delivery, BattleSummary: summary, ReplayCopy: replayCopy, Kick: kick, KickAttempt: savedKickAttempt}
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

// offered rejects a command the room's add_battle_action does not list for the
// actor, which legacy's dispatcher refuses (_battle.cgi:640), and applies the
// choice's target check.
func (s *Service[R, P]) offered(run *R, cmd Command) error {
	if s.cfg.CombatRoom == nil {
		return nil
	}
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

// resolveConsumed validates settlement consumptions and resolves definition-only
// entries (such as ドクロのお守り revival) against each member's held inventory row.
func (s *Service[R, P]) resolveConsumed(ctx context.Context, r *State, actorID string, consumed map[string][]corebattle.ConsumedItem) error {
	for id, entries := range consumed {
		if !slices.Contains(r.Roster, id) && id != actorID {
			return ErrForbidden
		}
		var inv *coreinventory.Inventory
		resolvedHeld := false
		for i, entry := range entries {
			if entry.Quantity <= 0 {
				return ErrConflict
			}
			if entry.InstanceID != "" {
				continue
			}
			if entry.ID == "" || entry.Quantity != 1 || resolvedHeld {
				return ErrConflict
			}
			if inv == nil {
				loaded, err := s.cfg.Inventories.FindByCharacterID(ctx, id)
				if err != nil {
					return err
				}
				inv = &loaded
			}
			held, ok := inv.HeldTool()
			if !ok || held.ID == "" || held.DefinitionID != entry.ID {
				return ErrConflict
			}
			if slices.ContainsFunc(entries, func(other corebattle.ConsumedItem) bool { return other.InstanceID == held.ID }) {
				return ErrConflict
			}
			entries[i].InstanceID = held.ID
			resolvedHeld = true
		}
	}
	return nil
}
