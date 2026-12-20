package casino

import (
	"context"
	"errors"
	"time"
)

type Action string

const (
	ActionCall     Action = "call"     // つづける: match current bet and continue
	ActionShowdown Action = "showdown" // しょうぶ: match current bet and force showdown
	ActionFold     Action = "fold"     // おりる: forfeit hand
)

func (a Action) Valid() bool {
	switch a {
	case ActionCall, ActionShowdown, ActionFold:
		return true
	default:
		return false
	}
}

var (
	ErrInvalidAction   = errors.New("invalid casino action: must be call, showdown, or fold")
	ErrAlreadyActed    = errors.New("character has already acted in the current round")
	ErrGameNotInRound  = errors.New("game is not currently in progress")
	ErrSpectatorCannot = errors.New("spectators cannot play actions")
)

// StartIndianPoker deals 1 card to each participant and starts Round 1 (party2/lib/casino_indian.cgi:39-61).
func (s *Service) StartIndianPoker(ctx context.Context, roomID string, leaderID string) (*RoomDetail, error) {
	return s.startCardGame(ctx, roomID, leaderID, true)
}

// PlayIndianPokerAction processes a player's round action (call, showdown, fold)
// and handles pot accumulation, round progression, and showdown settlement (party2/lib/casino_indian.cgi:64-176).
// Transaction: RunInTx for SQL, with a separate staged Valkey publication boundary.
// Locks: room coordination, atomic account mutations, then winner characters (rank 2).
func (s *Service) PlayIndianPokerAction(ctx context.Context, roomID string, characterID string, action Action) (*RoomDetail, error) {
	if characterID == "" {
		return nil, ErrInvalidCharacterID
	}
	if !action.Valid() {
		return nil, ErrInvalidAction
	}

	return s.runRoomAction(ctx, roomID, characterID, func(txCtx context.Context, room *Room, member *RoomMember, out *RoundOutcome) ([]RoomMember, time.Time, error) {
		// 待機中 (joined mid-game) is a declared action too (casino_indian.cgi:66-70).
		if member.Action != MemberUndecided {
			return nil, time.Time{}, ErrAlreadyActed
		}

		acc, err := s.repo.GetAccount(txCtx, characterID)
		if err != nil {
			return nil, time.Time{}, err
		}

		effectiveAction := action
		if action == ActionCall && acc.Coins < room.CurrentBet {
			// Forced showdown if insufficient coins to call
			effectiveAction = ActionShowdown
		}

		acc, err = s.repo.DebitCardBet(txCtx, characterID, room.CurrentBet)
		if err != nil {
			return nil, time.Time{}, err
		}
		room.Pot += room.CurrentBet
		out.Paid = room.CurrentBet

		member.Action = MemberAction(effectiveAction)
		member.UpdatedAt = time.Now().UTC()
		member.LastActionAt = member.UpdatedAt

		// Stage all member changes until the complete action can be published.
		members, err := s.roomRepo.ListMembersForUpdate(txCtx, roomID)
		if err != nil {
			return nil, time.Time{}, err
		}
		for i := range members {
			if members[i].CharacterID == characterID {
				members[i] = *member
				break
			}
		}

		now := time.Now().UTC()
		if err := s.evaluateIndianPokerRound(txCtx, room, &members, acc.Coins, now, s.incrementCasinoWins, out); err != nil {
			return nil, time.Time{}, err
		}
		return members, now, nil
	})
}

// evaluateIndianPokerRound mirrors next_round and battle (party2/lib/casino_indian.cgi:109-176).
func (s *Service) evaluateIndianPokerRound(txCtx context.Context, room *Room, members *[]RoomMember, actorCoins int64, now time.Time, creditWins creditWinsFunc, out *RoundOutcome) error {
	if room.Round <= 0 || room.Status != RoomStatusInProgress {
		return nil
	}

	var participants []*RoomMember
	foldedCount := 0
	showdownCount := 0
	actedCount := 0

	for i := range *members {
		m := &(*members)[i]
		if m.IsSpectator {
			continue
		}
		participants = append(participants, m)
		if m.Action == MemberAction(ActionFold) {
			foldedCount++
			actedCount++
		} else if m.Action == MemberAction(ActionShowdown) {
			showdownCount++
			actedCount++
		} else if m.Action == MemberAction(ActionCall) || m.Action == MemberWaiting {
			actedCount++ // legacy counts every non-empty action, including 待機中
		}
	}

	totalParticipants := len(participants)
	if totalParticipants == 0 {
		return nil
	}
	activeNonFolded := totalParticipants - foldedCount

	shouldShowdown := false
	if activeNonFolded <= 1 {
		// All players except 1 folded
		shouldShowdown = true
	} else if actedCount == totalParticipants {
		// All players have acted in this round; only the acting/leaving player's
		// balance counts ($m{coin}, casino_indian.cgi:128).
		if actorCoins <= 0 || room.CurrentBet >= room.MaxBet || float64(showdownCount) >= float64(activeNonFolded)*0.5 {
			shouldShowdown = true
		} else {
			room.Round++
			room.CurrentBet += room.Rate
			out.RaisedBet = room.CurrentBet
			for _, m := range participants {
				if m.Action != MemberAction(ActionFold) && m.Action != MemberWaiting {
					m.Action = MemberUndecided
					m.UpdatedAt = now
				}
			}
		}
	}

	if !shouldShowdown || room.Pot <= 0 {
		return nil
	}

	maxCard := -1
	winnerID := ""
	for _, m := range participants {
		if m.Action == MemberAction(ActionFold) || m.Action == MemberWaiting {
			continue
		}
		if m.Card > maxCard {
			maxCard = m.Card
			winnerID = m.CharacterID
		}
	}

	var winnerIDs []string
	if winnerID != "" {
		if _, err := s.repo.DeductBetAndCreditPayout(txCtx, winnerID, 0, room.Pot); err != nil {
			return err
		}
		winnerIDs = []string{winnerID}
		out.Payouts = []Payout{{Name: memberName(*members, winnerID), Coins: room.Pot}}
	}
	return s.finalizeShowdown(txCtx, room, members, winnerIDs, now, creditWins, out)
}
