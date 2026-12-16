package gvg

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// SetRecoveredLeaveHook registers a callback invoked once when recovery publishes
// a waiting-room leave that left members in the room.
func (s *Service) SetRecoveredLeaveHook(hook func(context.Context, RecoveredLeave)) {
	s.onRecoveredLeave = hook
}

func (s *Service) notifyRecoveredLeave(ctx context.Context, left *RecoveredLeave) {
	if s.onRecoveredLeave == nil || left == nil {
		return
	}
	s.onRecoveredLeave(ctx, *left)
}

// LeaveRoom is the round-0 lobby's @にげる (_battle.cgi:1184-1247,1330-1375): it
// transfers leadership to the first remaining member and disbands only when empty.
// SQL exit side-effects commit under the run host's handoff boundary, so a committed
// first かいし never also settles a lobby exit; Valkey room publication and mapping
// cleanup follow the commit under the same boundary, so a handoff committed
// meanwhile is not republished. The result carries the standing Tavern delivery settled
// by this call; recovery replays carry none.
func (s *Service) LeaveRoom(ctx context.Context, charID string, roomID string) (LeaveResult, error) {
	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return LeaveResult{}, ErrRoomNotFound
	}
	var result LeaveResult
	err := s.withRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		var detail RoomDetail
		var departing GvGMember
		// absent is returned after the commit, which keeps recovered departures' effects.
		var absent error
		var completingKick bool
		err := s.withWaitingLobby(lockedCtx, roomID, func(txCtx context.Context) error {
			var err error
			detail, err = s.repo.GetRoom(txCtx, roomID)
			if errors.Is(err, ErrRoomNotFound) {
				absent = err
				return nil
			}
			if err != nil {
				return err
			}
			// The caller's exit uses the same claim transaction so it can return a newly settled delivery.
			completedKickTarget, err := s.recoverCommittedDepartures(txCtx, &detail, charID)
			if err != nil {
				return err
			}
			completingKick = completedKickTarget != "" && completedKickTarget == charID
			var found bool
			if departing, found = findMember(detail.Members, charID); !found {
				absent = ErrCharacterNotInRoom
				return nil
			}
			result.Delivery, err = s.applyExitSideEffects(txCtx, roomID, charID, departing)
			return err
		})
		switch {
		case err == nil && completingKick && errors.Is(absent, ErrCharacterNotInRoom):
			return nil
		case err == nil && absent != nil:
			return s.cleanupPendingCharacterRoom(lockedCtx, charID, roomID, absent)
		case errors.Is(err, errHandedOff):
			// The member left with the match; only its stale mapping remains here.
			if err := s.cleanupPendingCharacterRoom(lockedCtx, charID, roomID, nil); err != nil {
				return err
			}
			return ErrRoomNotFound
		case err != nil:
			return err
		}
		// Publication takes the boundary again and rereads the lobby: after a
		// lapsed room lease, a handoff committed since this exit's commit is
		// never republished, and other writes since then are kept.
		err = s.withWaitingLobby(lockedCtx, roomID, func(ctx context.Context) error {
			current, err := s.repo.GetRoom(ctx, roomID)
			if err != nil && !errors.Is(err, ErrRoomNotFound) {
				return err
			}
			if err != nil {
				return s.cleanupPendingCharacterRoom(ctx, charID, roomID, nil)
			}
			if _, _, err := s.finishKick(ctx, &current, true); err != nil {
				return err
			}
			// The reread roster still lists members the first pass dropped in memory.
			if err := s.dropMovedMembers(ctx, &current); err != nil {
				return err
			}
			member, found := findMember(current.Members, charID)
			if !found {
				return s.cleanupPendingCharacterRoom(ctx, charID, roomID, nil)
			}
			if memberJoinKey(member) != memberJoinKey(departing) {
				// Another write published this exit and the character joined again.
				return nil
			}
			left, err := s.publishDeparture(ctx, &current, member)
			if err != nil {
				if left != nil {
					// SaveRoom already removed the member; emit the rows once because
					// the retry will only clean up the stale character-room mapping.
					s.notifyRecoveredLeave(ctx, left)
				}
				return err
			}
			if left != nil {
				result.RoomName = left.RoomName
				result.NewLeader = left.NewLeader
			}
			return nil
		})
		if errors.Is(err, errHandedOff) {
			return s.cleanupPendingCharacterRoom(lockedCtx, charID, roomID, nil)
		}
		return err
	})
	if err != nil {
		return LeaveResult{}, err
	}
	return result, nil
}

// recoverCommittedDepartures runs under the room lock before the next mutation uses the roster.
// A room the idle sweep is removing is gone for every other writer.
func (s *Service) recoverCommittedDepartures(ctx context.Context, detail *RoomDetail, leavingID string) (string, error) {
	if !detail.Room.sleepUntil.IsZero() {
		return "", ErrRoomNotFound
	}
	receipt, completed, err := s.finishKick(ctx, detail, true)
	if err != nil {
		return "", err
	}
	var completedKickTarget string
	if completed {
		completedKickTarget = receipt.TargetID
	}
	if len(detail.Room.pendingKicks) > 0 {
		remaining, err := s.unloggedKicks(ctx, detail.Room.ID, detail.Room.pendingKicks)
		if err != nil {
			return "", err
		}
		detail.Room.pendingKicks = remaining
	}
	if s.exitClaims == nil {
		return completedKickTarget, s.dropMovedMembers(ctx, detail)
	}
	roomID := detail.Room.ID
	for _, member := range detail.Members {
		if member.CharacterID == leavingID {
			continue
		}
		claim, err := s.exitClaims.FindRoomExitClaim(ctx, roomID, member.CharacterID, memberJoinKey(member))
		if err != nil {
			return "", err
		}
		if !claim.AlreadyClaimed {
			continue
		}
		if !claim.DeliveryDone && s.postExitHook != nil {
			// Older claims can have committed settlement before delivery was made atomic with it.
			if _, err := s.applyExitSideEffects(ctx, roomID, member.CharacterID, member); err != nil {
				return "", err
			}
		}
		left, err := s.publishDeparture(ctx, detail, member)
		if left != nil {
			s.notifyRecoveredLeave(ctx, left)
		}
		if err != nil {
			return "", err
		}
	}
	return completedKickTarget, s.dropMovedMembers(ctx, detail)
}

// dropMovedMembers removes members whose mapping names another room, where they
// joined after losing this room's mapping. The pool keeps their join GP as after
// a kick. The caller's next save publishes the roster.
func (s *Service) dropMovedMembers(ctx context.Context, detail *RoomDetail) error {
	for _, m := range detail.Members {
		mapped, err := s.repo.GetCharacterRoom(ctx, m.CharacterID)
		if errors.Is(err, ErrRoomNotFound) || err == nil && mapped == detail.Room.ID {
			continue
		}
		if err != nil {
			return err
		}
		if !removeMemberAndTransferLeader(detail, m.CharacterID, detail.Room.LeaderCharacterID == m.CharacterID) {
			return s.repo.DeleteRoom(ctx, detail.Room.ID)
		}
	}
	return nil
}

func (s *Service) publishDeparture(ctx context.Context, detail *RoomDetail, departing GvGMember) (*RecoveredLeave, error) {
	charID, roomID := departing.CharacterID, detail.Room.ID
	isLeader := departing.IsLeader || detail.Room.LeaderCharacterID == charID
	var left *RecoveredLeave
	if removeMemberAndTransferLeader(detail, charID, isLeader) {
		now := s.now()
		// Legacy _battle.cgi:1238 & system.cgi:1357 deduct 2 GP with no floor.
		detail.Room.PrizePool -= LeavePrizeGP
		detail.Room.UpdatedAt = now
		if err := s.repo.SaveRoom(ctx, detail.Room, detail.Members); err != nil {
			return nil, err
		}
		newLeader := ""
		if isLeader {
			newLeader = detail.Room.LeaderName
		}
		left = &RecoveredLeave{
			RoomID:     roomID,
			RoomName:   detail.Room.Name,
			ActorID:    departing.CharacterID,
			ActorName:  departing.CharacterName,
			ActorColor: departing.characterColor,
			NewLeader:  newLeader,
			OccurredAt: now,
		}
	} else if err := s.repo.DeleteRoom(ctx, roomID); err != nil {
		return nil, err
	}
	return left, s.repo.DeleteCharacterRoom(ctx, charID, roomID)
}

func (s *Service) cleanupPendingCharacterRoom(ctx context.Context, charID, roomID string, notPendingErr error) error {
	mappedRoomID, err := s.repo.GetCharacterRoom(ctx, charID)
	if err != nil {
		if errors.Is(err, ErrRoomNotFound) {
			return notPendingErr
		}
		return err
	}
	if mappedRoomID != roomID {
		return notPendingErr
	}
	return s.repo.DeleteCharacterRoom(ctx, charID, roomID)
}

// applyExitSideEffects is にげる's round-0 exit: fatigue 1 (round×3+1 at round 0,
// _battle.cgi:1184–1375; item-105/106 bonuses are 0 at round 0).
func (s *Service) applyExitSideEffects(ctx context.Context, roomID, charID string, departing GvGMember) (*DeliveryOutcome, error) {
	const exitFatigue = 1
	if s.settler == nil {
		char, err := s.characters.FindByID(ctx, charID)
		if err != nil {
			return nil, err
		}
		remMP := -1
		if departing.MP != nil {
			remMP = *departing.MP
		}
		char.ApplyCombatSurvival(departing.HP, remMP, departing.HP <= 0)
		char.AddTired(exitFatigue)
		if err := s.characters.Update(ctx, char); err != nil {
			return nil, err
		}
		if s.postExitHook == nil {
			return nil, nil
		}
		return s.postExitHook(ctx, charID)
	}

	joinID := memberJoinKey(departing)
	var delivery *DeliveryOutcome
	if err := s.runInTx(ctx, func(txCtx context.Context) error {
		var claim ExitClaimState
		if s.exitClaims != nil {
			var err error
			claim, err = s.exitClaims.ClaimRoomExitForUpdate(txCtx, roomID, charID, joinID)
			if err != nil {
				return err
			}
		}
		if !claim.AlreadyClaimed {
			var remMP map[string]int
			if departing.MP != nil {
				remMP = map[string]int{charID: *departing.MP}
			}
			req := battle.ApplyPostBattleRequest{
				CharacterIDs:          []string{charID},
				PreserveEarnedRewards: true,
				RecipientRewards:      map[string]corebattle.Reward{charID: {}},
				ExitFatigue:           exitFatigue,
				BattleResult: corebattle.PartyBattleResult{
					RemainingHP: map[string]int{charID: departing.HP},
					RemainingMP: remMP,
				},
			}
			if _, err := s.settler.ApplyPostBattleResult(txCtx, req); err != nil {
				return err
			}
		}
		if s.postExitHook != nil && !claim.DeliveryDone {
			// Acquire the Rank 2 character lock before ResetFullness writes Rank 8 tavern_character_status
			// when post-battle settlement was already claimed in an earlier transaction.
			if claim.AlreadyClaimed {
				if _, err := s.characters.FindByIDForUpdate(txCtx, charID); err != nil {
					return err
				}
			}
			var err error
			if delivery, err = s.postExitHook(txCtx, charID); err != nil {
				return err
			}
			if s.exitClaims != nil {
				if err := s.exitClaims.MarkExitDeliveryDone(txCtx, roomID, charID, joinID); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return delivery, nil
}

func memberJoinKey(m GvGMember) string {
	if m.JoinID != "" {
		return m.JoinID
	}
	if !m.JoinedAt.IsZero() {
		return m.JoinedAt.UTC().Format(time.RFC3339Nano)
	}
	return "legacy"
}

func (s *Service) runInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if s.txProvider != nil {
		return s.txProvider.RunInTx(ctx, fn)
	}
	return fn(ctx)
}

func findMember(members []GvGMember, charID string) (GvGMember, bool) {
	for _, m := range members {
		if m.CharacterID == charID {
			return m, true
		}
	}
	return GvGMember{}, false
}

func removeMemberAndTransferLeader(detail *RoomDetail, charID string, isLeader bool) bool {
	updated := make([]GvGMember, 0, len(detail.Members))
	for _, m := range detail.Members {
		if m.CharacterID != charID {
			updated = append(updated, m)
		}
	}
	if len(updated) == 0 {
		detail.Members = nil
		return false
	}
	if isLeader {
		for i := range updated {
			updated[i].IsLeader = i == 0
		}
		detail.Room.LeaderCharacterID = updated[0].CharacterID
		detail.Room.LeaderName = updated[0].CharacterName
	}
	detail.Members = updated
	return true
}
