package casino

import (
	"context"
	"errors"
	"strings"
	"time"
)

type HighLowAction string

const (
	HighLowActionCall HighLowAction = "call" // つづける: match current bet and continue
	HighLowActionHigh HighLowAction = "high" // ハイ: bet that own card is highest
	HighLowActionLow  HighLowAction = "low"  // ロウ: bet that own card is lowest (requires > 2 participants)
	HighLowActionFold HighLowAction = "fold" // おりる: forfeit hand
)

func (a HighLowAction) Valid(participantCount int) bool {
	switch a {
	case HighLowActionCall, HighLowActionHigh, HighLowActionFold:
		return true
	case HighLowActionLow:
		return participantCount > 2
	default:
		return false
	}
}

func ParseHighLowAction(act string) (HighLowAction, error) {
	s := strings.ToLower(strings.TrimSpace(act))
	switch s {
	case "call", "tsuzukeru", "つづける":
		return HighLowActionCall, nil
	case "high", "ハイ":
		return HighLowActionHigh, nil
	case "low", "ロウ":
		return HighLowActionLow, nil
	case "fold", "oriru", "おりる":
		return HighLowActionFold, nil
	default:
		return "", ErrInvalidHighLowAction
	}
}

var (
	ErrInvalidHighLowAction = errors.New("invalid high & low action: must be call, high, low (3+ players), or fold")
	ErrLowNotAllowedTwo     = errors.New("low action is only available with more than 2 participants")
	// ErrHighLowCallUnavailable: つづける is unregistered at the max bet or without enough coins.
	ErrHighLowCallUnavailable = errors.New("call is only available below the max bet with enough coins")
)

// highLowCanCall mirrors the つづける registration: now_bet < max_bet && coin >= now_bet
// (party2/lib/casino_highlow.cgi:13-16).
func highLowCanCall(currentBet, maxBet, coins int64) bool {
	return currentBet < maxBet && coins >= currentBet
}

// StartHighLow deals 1 card to each participant and starts Round 1 (party2/lib/casino_highlow.cgi:53-77).
func (s *Service) StartHighLow(ctx context.Context, roomID string, leaderID string) (*RoomDetail, error) {
	return s.startCardGame(ctx, roomID, leaderID, true)
}

// PlayHighLowAction processes a player's round action (call, high, low, fold)
// and handles pot accumulation, round progression, and showdown settlement (party2/lib/casino_highlow.cgi:80-224).
// Transaction: RunInTx for SQL, with a separate staged Valkey publication boundary.
// Locks: room coordination, atomic account mutations, then winner characters (rank 2).
func (s *Service) PlayHighLowAction(ctx context.Context, roomID string, characterID string, action HighLowAction) (*RoomDetail, error) {
	return s.runRoomAction(ctx, roomID, characterID, func(txCtx context.Context, room *Room, member *RoomMember) ([]RoomMember, time.Time, error) {
		// 待機中 (joined mid-game) is a declared action too (casino_highlow.cgi:83-86).
		if member.Action != "" {
			return nil, time.Time{}, ErrAlreadyActed
		}

		acc, err := s.repo.GetAccount(txCtx, characterID)
		if err != nil {
			return nil, time.Time{}, err
		}
		if action == HighLowActionCall && !highLowCanCall(room.CurrentBet, room.MaxBet, acc.Coins) {
			return nil, time.Time{}, ErrHighLowCallUnavailable
		}

		// Re-fetch all members to validate participant count and rules
		members, err := s.roomRepo.ListMembersForUpdate(txCtx, roomID)
		if err != nil {
			return nil, time.Time{}, err
		}

		var participantCount int
		for i := range members {
			m := &members[i]
			if m.CharacterID == characterID {
				*m = *member
			}
			if !m.IsSpectator {
				participantCount++
			}
		}

		if !action.Valid(participantCount) {
			if action == HighLowActionLow && participantCount <= 2 {
				return nil, time.Time{}, ErrLowNotAllowedTwo
			}
			return nil, time.Time{}, ErrInvalidHighLowAction
		}

		acc, err = s.repo.DebitCardBet(txCtx, characterID, room.CurrentBet)
		if err != nil {
			return nil, time.Time{}, err
		}
		room.Pot += room.CurrentBet

		now := time.Now().UTC()
		member.Action = string(action)
		member.UpdatedAt = now
		member.LastActionAt = now
		for i := range members {
			if members[i].CharacterID == characterID {
				members[i] = *member
				break
			}
		}

		if err := s.evaluateHighLowRound(txCtx, room, &members, acc.Coins, now, s.incrementCasinoWins); err != nil {
			return nil, time.Time{}, err
		}
		return members, now, nil
	})
}

// evaluateHighLowRound mirrors next_round and battle (party2/lib/casino_highlow.cgi:130-224).
func (s *Service) evaluateHighLowRound(txCtx context.Context, room *Room, members *[]RoomMember, actorCoins int64, now time.Time, creditWins creditWinsFunc) error {
	if room.Round <= 0 || room.Status != RoomStatusInProgress {
		return nil
	}

	var participants []*RoomMember
	foldedCount := 0
	highCount := 0
	lowCount := 0
	actedCount := 0

	for i := range *members {
		m := &(*members)[i]
		if m.IsSpectator {
			continue
		}
		participants = append(participants, m)
		switch m.Action {
		case string(HighLowActionFold):
			foldedCount++
			actedCount++
		case string(HighLowActionHigh):
			highCount++
			actedCount++
		case string(HighLowActionLow):
			lowCount++
			actedCount++
		case string(HighLowActionCall), "待機中": // legacy counts every non-empty action, including 待機中
			actedCount++
		}
	}

	totalParticipants := len(participants)
	if totalParticipants == 0 {
		return nil
	}
	activeNonFolded := totalParticipants - foldedCount

	shouldShowdown := false
	if actedCount == totalParticipants {
		// All players have acted in this round; only the acting/leaving player's
		// balance counts ($m{coin}, party2/lib/casino_highlow.cgi:146).
		if actorCoins <= 0 || room.CurrentBet >= room.MaxBet || float64(highCount+lowCount) >= float64(activeNonFolded)*0.5 {
			shouldShowdown = true
		} else {
			room.Round++
			room.CurrentBet += room.Rate
			for _, m := range participants {
				if m.Action != string(HighLowActionFold) && m.Action != "待機中" {
					m.Action = ""
					m.UpdatedAt = now
				}
			}
		}
	}

	if !shouldShowdown || room.Pot <= 0 {
		return nil
	}

	higher := ""
	lower := ""
	maxCard := -1
	minCard := 99

	for _, m := range participants {
		if m.Action == string(HighLowActionHigh) {
			if m.Card > maxCard {
				higher = m.CharacterID
				maxCard = m.Card
			}
		} else if m.Action == string(HighLowActionLow) {
			if m.Card < minCard {
				lower = m.CharacterID
				minCard = m.Card
			}
		}
	}

	var showdownWinners []string
	if totalParticipants > 2 && higher != "" && lower != "" {
		halfPot := room.Pot / 2
		if halfPot > 0 {
			if _, err := s.repo.DeductBetAndCreditPayout(txCtx, higher, 0, halfPot); err != nil {
				return err
			}
			if _, err := s.repo.DeductBetAndCreditPayout(txCtx, lower, 0, halfPot); err != nil {
				return err
			}
		}
		showdownWinners = []string{higher, lower}
	} else if higher != "" {
		if _, err := s.repo.DeductBetAndCreditPayout(txCtx, higher, 0, room.Pot); err != nil {
			return err
		}
		showdownWinners = []string{higher}
	} else if lower != "" {
		if _, err := s.repo.DeductBetAndCreditPayout(txCtx, lower, 0, room.Pot); err != nil {
			return err
		}
		showdownWinners = []string{lower}
	}

	return s.finalizeShowdown(txCtx, room, members, showdownWinners, now, creditWins)
}
