package runhost

import (
	"context"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/random"
)

type roomOperation struct {
	Effects
	box             *TreasureBox
	exited          bool
	blockedByStatus string
	// kicked is the member the leader's ＠きっく removes after settlement.
	kicked string
}

func (s *Service[R, P]) roomAction(ctx context.Context, run *R, cmd Command, requester *corecharacter.Character, request *battle.ApplyPostBattleRequest, result *roomOperation) error {
	r := P(run).Host()
	switch cmd.Action {
	case "chest":
		if err := s.offered(run, cmd); err != nil {
			return err
		}
		box, consumed, err := r.ClaimChest(ctx, s.cfg.Inventories, cmd.ActorID, cmd.TargetID)
		if err != nil {
			return err
		}
		if box.ItemID != "" || len(consumed) > 0 {
			chestReq := battle.ApplyPostBattleRequest{
				CharacterIDs:         request.CharacterIDs,
				BattleResult:         corebattle.PartyBattleResult{Outcome: corebattle.OutcomeWin, ConsumedItems: consumed},
				RecipientRewards:     map[string]corebattle.Reward{},
				RecipientCharacterID: cmd.ActorID,
				DeferGrowth:          true,
			}
			if box.ItemID != "" {
				chestReq.RecipientDrops = map[string][]string{cmd.ActorID: {box.ItemID}}
			}
			chestResp, err := s.cfg.Settler.ApplyPostBattleResult(ctx, chestReq)
			if err != nil {
				return err
			}
			boxes := []TreasureBox{*box}
			UpdateTreasureDeliveries(boxes, chestResp)
			*box = boxes[0]
			if drops := chestResp.InventoryDrops[cmd.ActorID]; len(drops) > 0 {
				r.Actor(cmd.ActorID).SetHeldTool(drops[0].DefinitionID)
			}
		}
		opened := *box
		result.box, result.NPCComment = &opened, true
	case "exit":
		if err := s.prepareExit(run, cmd.ActorID, requester.Stats.MaxHP, requester.Stats.MaxMP, request); err != nil {
			return err
		}
		result.exited = true
		result.ResponseDisabled = true
		result.NPCComment = r.LeaderID == cmd.ActorID
	case "kick":
		return r.kick(cmd, result)
	default:
		room, err := s.cfg.Room.Act(ctx, run, cmd)
		if err != nil {
			return err
		}
		// A reset during the room change can now defeat its own participants.
		// Keep those earned facts as well as the room owner's return value.
		for id, earned := range result.Earnings {
			if room.Earnings == nil {
				room.Earnings = make(map[string]Earnings)
			}
			if room.Earnings[id], err = AddEarnings(room.Earnings[id], earned); err != nil {
				return err
			}
		}
		for id, kos := range result.KOs {
			if room.KOs == nil {
				room.KOs = make(map[string][]DefeatedMonster)
			}
			room.KOs[id] = append(room.KOs[id], kos...)
		}
		room.Defeats = append(room.Defeats, result.Defeats...)
		result.Effects = room
		return nil
	}
	return nil
}

func (s *Service[R, P]) executeRoomOperation(ctx context.Context, run *R, cmd Command, requester *corecharacter.Character, request *battle.ApplyPostBattleRequest, now time.Time) (roomOperation, error) {
	r := P(run).Host()
	result := roomOperation{}
	actor := r.Actor(cmd.ActorID)
	if actor == nil {
		return result, ErrNotParticipant
	}
	if cmd.Action == "kick" && !r.kickable(cmd.ActorID) {
		return result, ErrInvalidAction
	}
	if actor.HP <= 0 {
		// Fallen かいし and にげる dispatch before the player operation.
		names, consumed := roomNames(&r.Battle), consumedCounts(r.Battle)
		err := s.roomAction(ctx, run, cmd, requester, request, &result)
		result.Consumed = addConsumed(result.Consumed, r.Battle, consumed)
		result.narrate(r, &r.Battle, names, s.cfg.Jobs)
		result.RoomActivity, result.ReleaseStock = true, true
		return result, err
	}

	su, err := s.setupTurn(ctx, run, cmd.ActorID, requester, nil, &result.Effects)
	if err != nil {
		return result, err
	}
	ctx = context.WithValue(ctx, roomResetKey{}, &su.reset)
	conditional, hadEnemies := s.cfg.Room.Conditional(run), r.LivingEnemies()
	status, frame := actor.Status, su.ports.damage.TargetContext
	consumed, names := consumedCounts(su.state), roomNames(&su.state)
	var newEnemies []string
	op := su.playerOperation(s.responds(run))
	op.First = corebattle.PlayerAction{
		Validate: func(*corebattle.LifetimeState) error { return nil },
		Execute: func(work *corebattle.LifetimeState, _ random.Generator) (corebattle.PlayerActionFacts, error) {
			actors := work.Actors
			next, err := r.adoptRoom(work, frame, func() error {
				return s.roomAction(ctx, run, cmd, requester, request, &result)
			})
			if err != nil {
				return corebattle.PlayerActionFacts{}, err
			}
			if result.exited && !s.exitSurvives(run) {
				return corebattle.PlayerActionFacts{Inert: true}, nil
			}
			if result.box != nil {
				// An opened chest is still in this turn's enemy array (_npc_action.cgi:56).
				index := slices.IndexFunc(actors, func(a corebattle.LifetimeActor) bool { return a.ID == result.box.ID })
				if index < 0 {
					return corebattle.PlayerActionFacts{}, ErrConflict
				}
				box := actors[index]
				box.HP = 0
				work.Actors = slices.Insert(work.Actors, index, box)
				at := slices.Index(frame.EnemyIDs, box.ID)
				next.EnemyIDs = slices.Insert(next.EnemyIDs, min(at, len(next.EnemyIDs)), box.ID)
			}
			if result.NPCComment {
				// Room transitions publish new opponents for the next turn.
				next.EnemyIDs = slices.DeleteFunc(next.EnemyIDs, func(id string) bool {
					if slices.Contains(frame.EnemyIDs, id) {
						return false
					}
					next.MemberOnlyIDs = append(next.MemberOnlyIDs, id)
					if !r.HasBox(id) {
						newEnemies = append(newEnemies, id)
					}
					return true
				})
				next.PhantomTargetID, next.PhantomEnemyIDs = "", nil
				r.phantomFrame(&next)
			}
			return corebattle.PlayerActionFacts{Target: next, ResponseDisabled: result.ResponseDisabled}, nil
		},
	}
	op.NPCComment = func() bool { return result.NPCComment }
	op.LevelUp = func(work *corebattle.LifetimeState, rng random.Generator) (bool, error) {
		var released int
		if !conditional || result.exited {
			_, due, err := s.retainedDue(ctx, cmd.ActorID, r.Recipients[cmd.ActorID].Pending)
			if err != nil {
				return false, err
			}
			released = due.EXP
		}
		// Room callbacks may have written the character before growth.
		current, err := s.cfg.Characters.FindByID(ctx, cmd.ActorID)
		if err != nil {
			return false, err
		}
		earned := result.Earnings[cmd.ActorID].EXP
		if conditional {
			earned = 0
		}
		grown, err := s.growTail(work, &current, su, conditional && !result.exited, released, earned, rng)
		if err != nil || !grown {
			return grown, err
		}
		*requester = current
		return true, s.cfg.Characters.Update(ctx, current)
	}
	turn, err := su.state.ApplyPlayerOperation(&op, s.cfg.RNG)
	if err != nil {
		return result, err
	}
	result.RoomActivity, result.ActorActivity, result.ReleaseStock = true, true, true
	if result.exited && !turn.Accepted {
		return result, nil
	}
	if !turn.Accepted {
		return result, ErrUnavailable
	}
	if !turn.NormalAction {
		if cmd.Action != "exit" && cmd.Action != "kick" {
			if err := s.offered(run, cmd); err != nil {
				return result, err
			}
		}
		result.blockedByStatus = string(status)
	}
	result.Consumed = addConsumed(result.Consumed, su.state, consumed)
	result.narrate(r, &su.state, names, s.cfg.Jobs)
	if err := r.ReconcileCombat(su.state, turn.Target); err != nil {
		return result, err
	}
	if turn.ResponseReached {
		if npc := r.NextNPC(now); npc != "" {
			if s.cfg.JobAssetRunner == nil {
				err = s.answerNPC(run, npc, cmd, requester, su, nil, turn, now, &result.Effects)
			} else {
				err = s.withCombatAssets(ctx, r, cmd, func(assets *corebattle.JobAssets, current *corecharacter.Character) error {
					return s.answerNPC(run, npc, cmd, current, su, assets, turn, now, &result.Effects)
				})
			}
			if err != nil {
				return result, err
			}
		}
	}
	r.Enemies = append(r.Enemies, newEnemies...)
	if su.room.Settle != nil {
		unseal, err := su.room.Settle(hadEnemies && result.box == nil && !r.LivingEnemies())
		result.UnsealDemonKing = result.UnsealDemonKing || unseal
		return result, err
	}
	return result, nil
}
