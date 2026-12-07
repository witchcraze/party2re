package runhost

import (
	"context"
	"slices"
	"strings"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/economy"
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
		if !r.Enrolled(cmd.ActorID) || r.Recipients[cmd.ActorID].PlayerID != cmd.PlayerID {
			return ErrForbidden
		}
		if r.Version != cmd.Version {
			return ErrConflict
		}
		if r.TimedOut {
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
		var requester corecharacter.Character
		var legacyRewardSources map[string]corecharacter.Character
		ctx = commandContext(ctx, r.ID)
		if err := economy.LockInOrder(ctx, r.Roster, func(ctx context.Context, id string) error {
			c, err := s.cfg.Characters.FindByIDForUpdate(ctx, id)
			if err != nil {
				return err
			}
			if c.PlayerID != r.Recipients[id].PlayerID {
				return ErrForbidden
			}
			if id == cmd.ActorID {
				requester = c
			}
			// shortcut: Older rows lack join-time rewards. Keep their unseal fallback until those rows expire.
			if row := r.Actor(id); row != nil && row.ExperienceReward == 0 && row.GoldReward == 0 {
				if legacyRewardSources == nil {
					legacyRewardSources = make(map[string]corecharacter.Character)
				}
				legacyRewardSources[id] = c
			}
			ids = append(ids, id)
			return nil
		}); err != nil {
			return err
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
		tail, exited := false, false
		wasLeader := r.LeaderID == cmd.ActorID
		var op *LoggedOperation
		switch {
		case cmd.Action == "cleanup":
			if !now.After(r.LastActivity.Add(idleTimeout)) {
				return ErrConflict
			}
			if err := s.timeout(ctx, run, now); err != nil {
				return err
			}
		case cmd.Action == StockLevelAction:
			if err := s.stockLevel(ctx, run, cmd, requester, now); err != nil {
				return err
			}
			effects.RoomActivity, effects.ActorActivity = true, true
			op = &LoggedOperation{First: r.loggedStep(stockLabel, "", "")}
		case cmd.Action == "chest" || cmd.Action == "exit" || slices.Contains(s.cfg.Room.Actions(), cmd.Action):
			if err := r.Ready(cmd.ActorID, now); err != nil {
				return err
			}
			// Names are taken before the operation changes the room.
			op = &LoggedOperation{First: r.loggedStep(s.roomLabel(run, cmd.ActorID, cmd.Action), cmd.TargetID, cmd.Input)}
			a := r.Actor(cmd.ActorID)
			if a == nil {
				return ErrNotParticipant
			}
			// Fallen かいし and にげる use the early dispatch in _battle.cgi:654–665.
			living := a.HP > 0
			if living {
				status := a.Status
				decision, err := a.CheckPlayerIncapacitation(s.cfg.RNG)
				if err != nil {
					return err
				}
				if !decision.NormalAction {
					if cmd.Action != "exit" {
						if err := s.offered(run, cmd); err != nil {
							return err
						}
					}
					if decision.NeedsDefeat {
						if err := s.resolveRoomActionDefeat(ctx, run, &requester, &effects); err != nil {
							return err
						}
						request.RecipientCharacterID, request.ExplicitDefeats = cmd.ActorID, effects.Defeats
						request.UnsealDemonKing = effects.UnsealDemonKing
					}
					blockedByStatus, tail = status, true
					effects.RoomActivity, effects.ActorActivity, effects.ReleaseStock = true, true, true
					break
				}
				// shortcut: skip expiry draws for an empty temporary until room actions use the shared turn tail.
				if a.Temporary != "" {
					if err := a.BeginPlayerNormalAction(false, s.cfg.RNG); err != nil {
						return err
					}
				}
			}
			switch cmd.Action {
			case "chest":
				if err := s.offered(run, cmd); err != nil {
					return err
				}
				var err error
				box, effects.Consumed, err = r.ClaimChest(ctx, s.cfg.Inventories, cmd.ActorID, cmd.TargetID)
				if err != nil {
					return err
				}
				request.RecipientDrops = map[string][]string{cmd.ActorID: {box.ItemID}}
				request.BattleResult.Outcome = corebattle.OutcomeWin
				tail = true
			case "exit":
				if err := s.prepareExit(run, cmd.ActorID, &request); err != nil {
					return err
				}
				exited = true
			default:
				var err error
				if effects, err = s.cfg.Room.Act(ctx, run, cmd); err != nil {
					return err
				}
				request.UnsealDemonKing = effects.UnsealDemonKing
				tail = true
			}
			effects.RoomActivity, effects.ActorActivity, effects.ReleaseStock = true, living, true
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
			if err := r.RecordEarnings(effects.Earnings, s.cfg.Room.Conditional(run)); err != nil {
				return err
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
			if err := s.resolveConsumed(ctx, r, cmd.ActorID, effects.Consumed); err != nil {
				return err
			}
			request.BattleResult.ConsumedItems = effects.Consumed
			response, err := s.cfg.Settler.ApplyPostBattleResult(ctx, request)
			if err != nil {
				return err
			}
			tames = response.MonsterTames[cmd.ActorID]
			if box != nil {
				boxes := []TreasureBox{*box}
				UpdateTreasureDeliveries(boxes, response)
				*box = boxes[0]
				if drops := response.InventoryDrops[cmd.ActorID]; len(drops) > 0 {
					r.Actor(cmd.ActorID).SetHeldTool(drops[0].DefinitionID)
				}
			}
			if tail {
				if updated, ok := response.UpdatedCharacters[cmd.ActorID]; ok {
					requester = updated
				} else if requester, err = s.cfg.Characters.FindByID(ctx, cmd.ActorID); err != nil {
					return err
				}
				if err := s.tailLevel(ctx, r, requester); err != nil {
					return err
				}
			}
			if effects.Settled != nil {
				if err := effects.Settled(ctx); err != nil {
					return err
				}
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
			if left, err = s.banish(ctx, run); err != nil {
				return err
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
			r.logCommand(now, requester, op, effects, box, exited && wasLeader)
			if err := s.stageScene(ctx, r, scene); err != nil {
				return err
			}
		}
		r.PruneFallenNPCs(cmd.ActorID)
		if effects.UnsealDemonKing {
			unsealers, runName = r.unsealingParty(legacyRewardSources), r.Admission.Name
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
			// After its removal the ledger row owns a Dejon recipient's stock: a retained
			// claim or a rejoin changes the row, never this snapshot.
			if r.Recipients[id].Disposition == "dejon" && !slices.Contains(left, id) {
				continue
			}
			if err := s.cfg.Store.SaveRunRecipient(ctx, r.ID, id, r.Recipients[id]); err != nil {
				return err
			}
		}
		if err := s.cfg.Store.SaveRun(ctx, *run, cmd.Version); err != nil {
			return err
		}
		result = Receipt{Command: cmd, Version: r.Version, Round: r.Round, Box: box, Recipient: r.Recipients[cmd.ActorID], Disposition: r.Recipients[cmd.ActorID].Disposition, MonsterTames: tames, BlockedByStatus: blockedByStatus, Delivery: delivery, WallBump: effects.WallBump, ReplayCopy: replayCopy}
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
			if s.cfg.Inventories == nil {
				return ErrUnavailable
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
