package pvp

import (
	"context"
	"errors"
	"slices"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// LeaveRoom departs a round-0 PvP lobby (@にげる).
// The result carries the standing Tavern delivery settled by this call; replays carry none.
func (s *Service) LeaveRoom(ctx context.Context, characterID string, roomID string) (LeaveResult, error) {
	var result LeaveResult
	err := s.withRoomLockFor(ctx, roomID, TransitionLeave, characterID, "", func(lockedCtx context.Context) error {
		last := lastTransitionFromContext(lockedCtx)
		if recoveredPendingFromContext(lockedCtx) && last.Kind == TransitionLeave && last.ActorID == characterID {
			result = leaveResultFromTransition(last)
			return nil
		}
		if (last.Kind == TransitionDisband || last.Kind == TransitionForfeit) && last.ActorID == characterID {
			return nil
		}
		if (last.Kind == TransitionAbandon || last.Kind == TransitionTimeout) && slices.Contains(last.RemovedIDs, characterID) {
			return nil
		}
		detail, err := s.repo.GetRoom(lockedCtx, roomID)
		if errors.Is(err, ErrRoomNotFound) {
			if last.Version == 0 || last.Detail.Room.Status == StatusDisbanded {
				return ErrRoomNotFound
			}
			if !hasRoomMember(last.Detail.Members, characterID) {
				return ErrCharacterNotInRoom
			}
			claim, claimErr := s.transitions.FindCharacterClaim(lockedCtx, characterID)
			if claimErr != nil {
				return claimErr
			}
			if claim != last.Detail.Room.ID {
				return ErrCharacterNotInRoom
			}
			if s.isInactive(last.LastActivityAt, s.now()) {
				_, cleanErr := s.cleanupInactiveRoom(lockedCtx, last, s.now())
				return cleanErr
			}
			return s.abandonLostRoom(lockedCtx, characterID, last)
		}
		if err != nil {
			return err
		}

		char, err := s.characters.FindByID(lockedCtx, characterID)
		if err != nil {
			return err
		}

		departing, found := findMember(detail.Members, characterID)
		if !found {
			if last.Kind == TransitionLeave && last.ActorID == characterID {
				return nil
			}
			return ErrCharacterNotInRoom
		}

		now := s.now()
		if last.Version > 0 && last.Detail.Room.Status != StatusDisbanded && s.isInactive(last.LastActivityAt, now) {
			_, cleanErr := s.cleanupInactiveRoom(lockedCtx, last, now)
			return cleanErr
		}
		hasRemaining := removeMemberAndTransferLeader(&detail, characterID, departing.IsLeader)

		if detail.Room.Status != StatusRecruiting {
			return s.repo.DeleteCharacterRoom(lockedCtx, char.ID, roomID)
		}
		// A lobby departure refunds the bet (_battle.cgi:1229–1233).
		refundAmount := detail.Room.Bet
		kind := TransitionDisband
		var leave *RecoveredLeave
		if hasRemaining {
			kind = TransitionLeave
			detail.Room.PrizePool = max(0, detail.Room.PrizePool-refundAmount)
			newLeader := ""
			if departing.IsLeader {
				newLeader = detail.Room.LeaderName
			}
			leave = &RecoveredLeave{
				RoomID:     roomID,
				RoomName:   detail.Room.Name,
				ActorID:    char.ID,
				ActorName:  char.Name,
				ActorColor: char.Color,
				NewLeader:  newLeader,
				OccurredAt: now,
			}
		} else {
			detail.Room.Status = StatusDisbanded
			detail.Room.PrizePool = 0
		}
		detail.Room.UpdatedAt = now
		detail.Room.LastActivityAt = now
		return s.commitTransition(lockedCtx, Transition{
			Kind:           kind,
			ActorID:        characterID,
			Detail:         detail,
			RemovedIDs:     []string{char.ID},
			LastActivityAt: now,
			Leave:          leave,
		}, func(txCtx context.Context) error {
			if err := s.refundMembers(txCtx, []string{char.ID}, refundAmount); err != nil {
				return err
			}
			delivery, err := s.applyExitSideEffects(txCtx, char.ID, departing)
			result = LeaveResult{RefundedBet: refundAmount, Delivery: delivery}
			if hasRemaining {
				result.RoomName = detail.Room.Name
				if departing.IsLeader {
					result.NewLeader = detail.Room.LeaderName
				}
			}
			return err
		})
	})
	if err != nil {
		return LeaveResult{}, err
	}
	return result, nil
}

// KickMember removes a participant before match start (@きっく, _skill.cgi:796-837),
// applying the 60s ActionWait without bet refund or @にげる exit side-effects.
func (s *Service) KickMember(ctx context.Context, roomID, leaderID, targetID string) (KickResult, error) {
	if roomID == "" {
		return KickResult{}, ErrRoomNotFound
	}
	if leaderID == "" || targetID == "" {
		return KickResult{}, ErrCharacterNotInRoom
	}
	if leaderID == targetID {
		return KickResult{}, ErrCannotKickSelf
	}
	var result KickResult
	err := s.withRoomLockFor(ctx, roomID, TransitionKick, leaderID, targetID, func(lockedCtx context.Context) error {
		last := lastTransitionFromContext(lockedCtx)
		if recoveredPendingFromContext(lockedCtx) && last.Kind == TransitionKick && last.ActorID == leaderID && slices.Contains(last.RemovedIDs, targetID) {
			if last.Kick != nil {
				result = KickResult{
					RoomName:   last.Kick.RoomName,
					LeaderName: last.Kick.LeaderName,
					TargetName: last.Kick.TargetName,
				}
				return nil
			}
			// Fallback for persisted transitions written before Kick metadata existed.
			target, err := s.characters.FindByID(lockedCtx, targetID)
			if err != nil {
				return err
			}
			result = kickResultFromDetail(last.Detail, leaderID)
			result.TargetName = target.Name
			return nil
		}
		detail, err := s.checkInactiveLocked(lockedCtx, roomID)
		if err != nil {
			return err
		}
		if detail.Room.LeaderCharacterID != leaderID {
			return ErrNotRoomLeader
		}
		if detail.Room.Status != StatusRecruiting || detail.Room.Round > 0 {
			return ErrMatchAlreadyStarted
		}
		target, found := findMember(detail.Members, targetID)
		if !found {
			return ErrCharacterNotInRoom
		}
		leader, err := s.characters.FindByID(lockedCtx, leaderID)
		if err != nil {
			return err
		}

		res := kickResultFromDetail(detail, leaderID)
		res.TargetName = target.CharacterName
		removeMemberAndTransferLeader(&detail, targetID, false)
		now := s.now()
		detail.Room.UpdatedAt = now
		detail.Room.LastActivityAt = now
		if err := s.commitActivityTransition(lockedCtx, last, Transition{
			Kind:           TransitionKick,
			ActorID:        leaderID,
			Detail:         detail,
			RemovedIDs:     []string{targetID},
			LastActivityAt: now,
			PenaltyUntil:   now.Add(KickActionWait),
			Kick: &RecoveredKick{
				RoomID:      roomID,
				RoomName:    res.RoomName,
				LeaderID:    leaderID,
				LeaderName:  res.LeaderName,
				LeaderColor: leader.Color,
				TargetID:    targetID,
				TargetName:  res.TargetName,
				OccurredAt:  now,
			},
		}); err != nil {
			return err
		}
		result = res
		return nil
	})
	if err != nil {
		return KickResult{}, err
	}
	return result, nil
}

func kickResultFromDetail(detail RoomDetail, leaderID string) KickResult {
	leaderName := detail.Room.LeaderName
	if leaderName == "" {
		if m, ok := findMember(detail.Members, leaderID); ok {
			leaderName = m.CharacterName
		}
	}
	return KickResult{RoomName: detail.Room.Name, LeaderName: leaderName}
}

// applyExitSideEffects is にげる's round-0 exit: fatigue 1 (round×3+1 at round 0,
// _battle.cgi:1184–1375; item-105/106 bonuses are 0 at round 0).
func (s *Service) applyExitSideEffects(ctx context.Context, charID string, departing RoomMember) (*DeliveryOutcome, error) {
	const exitFatigue = 1
	if s.settler == nil {
		char, err := s.characters.FindByIDForUpdate(ctx, charID)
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
	} else {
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
		if _, err := s.settler.ApplyPostBattleResult(ctx, req); err != nil {
			return nil, err
		}
	}
	if s.postExitHook == nil {
		return nil, nil
	}
	return s.postExitHook(ctx, charID)
}

func findMember(members []RoomMember, characterID string) (RoomMember, bool) {
	for _, m := range members {
		if m.CharacterID == characterID {
			return m, true
		}
	}
	return RoomMember{}, false
}

func removeMemberAndTransferLeader(detail *RoomDetail, characterID string, isLeader bool) bool {
	updated := make([]RoomMember, 0, len(detail.Members))
	for _, m := range detail.Members {
		if m.CharacterID != characterID {
			updated = append(updated, m)
		}
	}
	if len(updated) == 0 {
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

func leaveResultFromTransition(t Transition) LeaveResult {
	if t.Leave != nil {
		return LeaveResult{RoomName: t.Leave.RoomName, NewLeader: t.Leave.NewLeader}
	}
	return LeaveResult{RoomName: t.Detail.Room.Name}
}

func (s *Service) notifyRecoveredLeave(ctx context.Context, t Transition) {
	if s.onRecoveredLeave == nil || t.Leave == nil {
		return
	}
	s.onRecoveredLeave(ctx, *t.Leave)
}

func (s *Service) notifyRecoveredKick(ctx context.Context, t Transition) {
	if s.onRecoveredKick == nil || t.Kick == nil {
		return
	}
	s.onRecoveredKick(ctx, *t.Kick)
}

func hasRoomMember(members []RoomMember, characterID string) bool {
	for _, m := range members {
		if m.CharacterID == characterID {
			return true
		}
	}
	return false
}
