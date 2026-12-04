package gvg

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// LeaveRoom exits a GvG room (@にげる, _battle.cgi:1184-1247,1330-1375) across all phases,
// transferring leadership to the first remaining member and disbanding only when empty.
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
			detail, err = s.recoverPendingRoundTransition(txCtx, roomID, detail)
			if err != nil {
				return err
			}
			// The caller's exit uses the same claim transaction so it can return a newly settled delivery.
			if err := s.recoverCommittedDepartures(txCtx, &detail, charID); err != nil {
				return err
			}
			var found bool
			if departing, found = findMember(detail.Members, charID); !found {
				absent = ErrCharacterNotInRoom
				return nil
			}
			result.Delivery, err = s.applyExitSideEffects(txCtx, roomID, charID, detail.Room.Round, departing)
			return err
		})
		switch {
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
			member, found := findMember(current.Members, charID)
			if err != nil || !found {
				return s.cleanupPendingCharacterRoom(ctx, charID, roomID, nil)
			}
			if memberJoinKey(member) != memberJoinKey(departing) {
				// Another write published this exit and the character joined again.
				return nil
			}
			return s.publishDeparture(ctx, &current, member)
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
func (s *Service) recoverCommittedDepartures(ctx context.Context, detail *RoomDetail, leavingID string) error {
	if s.exitClaims == nil {
		return nil
	}
	roomID := detail.Room.ID
	for _, member := range detail.Members {
		if member.CharacterID == leavingID {
			continue
		}
		claim, err := s.exitClaims.FindRoomExitClaim(ctx, roomID, member.CharacterID, memberJoinKey(member))
		if err != nil {
			return err
		}
		if !claim.AlreadyClaimed {
			continue
		}
		if !claim.DeliveryDone && s.postExitHook != nil {
			// Older claims can have committed settlement before delivery was made atomic with it.
			if _, err := s.applyExitSideEffects(ctx, roomID, member.CharacterID, detail.Room.Round, member); err != nil {
				return err
			}
		}
		if err := s.publishDeparture(ctx, detail, member); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) publishDeparture(ctx context.Context, detail *RoomDetail, departing GvGMember) error {
	charID, roomID := departing.CharacterID, detail.Room.ID
	isLeader := departing.IsLeader || detail.Room.LeaderCharacterID == charID
	if removeMemberAndTransferLeader(detail, charID, isLeader) {
		if detail.Room.Status == StatusRecruiting && detail.Room.Round == 0 {
			// Legacy _battle.cgi:1238 & system.cgi:1357 deduct 2 GP with no floor.
			detail.Room.PrizePool -= LeavePrizeGP
		}
		detail.Room.UpdatedAt = time.Now().UTC()
		if err := s.repo.SaveRoom(ctx, detail.Room, detail.Members); err != nil {
			return err
		}
	} else if err := s.repo.DeleteRoom(ctx, roomID); err != nil {
		return err
	}
	return s.repo.DeleteCharacterRoom(ctx, charID, roomID)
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

func (s *Service) recoverPendingRoundTransition(ctx context.Context, roomID string, detail RoomDetail) (RoomDetail, error) {
	committed, found, err := s.standings.FindRoundTransition(ctx, roomID)
	if err != nil {
		return RoomDetail{}, err
	}
	if !found || !hasPendingRoundPublication(detail, committed) {
		return detail, nil
	}
	if err := s.repo.SaveRoom(ctx, committed.Detail.Room, committed.Detail.Members); err != nil {
		return RoomDetail{}, err
	}
	return committed.Detail, nil
}

func (s *Service) applyExitSideEffects(ctx context.Context, roomID, charID string, round int, departing GvGMember) (*DeliveryOutcome, error) {
	exitFatigue := round*3 + 1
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
			var consumed map[string][]corebattle.ConsumedItem
			if len(departing.ConsumedItems) > 0 {
				consumed = map[string][]corebattle.ConsumedItem{charID: departing.ConsumedItems}
			}
			req := battle.ApplyPostBattleRequest{
				CharacterIDs:          []string{charID},
				PreserveEarnedRewards: true,
				RecipientRewards:      map[string]corebattle.Reward{charID: {}},
				ExitFatigue:           exitFatigue,
				ExitBonusRounds:       round,
				BattleResult: corebattle.PartyBattleResult{
					RemainingHP:   map[string]int{charID: departing.HP},
					RemainingMP:   remMP,
					ConsumedItems: consumed,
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
