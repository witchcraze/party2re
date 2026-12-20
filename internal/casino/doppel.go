package casino

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"slices"
	"time"
)

type DoppelMark string

const (
	MarkStar             DoppelMark = "★"
	MarkCircle           DoppelMark = "●"
	MarkDiamond          DoppelMark = "◆"
	MarkNote             DoppelMark = "♪"
	MarkSquare           DoppelMark = "■"
	MarkTriangle         DoppelMark = "▲"
	MarkDagger           DoppelMark = "†"
	MarkInvertedTriangle DoppelMark = "▼"
)

var AuthenticDoppelMarks = [8]DoppelMark{
	MarkStar,
	MarkCircle,
	MarkDiamond,
	MarkNote,
	MarkSquare,
	MarkTriangle,
	MarkDagger,
	MarkInvertedTriangle,
}

var (
	ErrInvalidDoppelMarkIndex = errors.New("invalid doppel mark index for party size")
	ErrInvalidDoppelMark      = errors.New("invalid doppel mark: must be a mark symbol")
)

// ParseDoppelMark converts a mark (★..▼) to its index 0..7.
func ParseDoppelMark(s string) (int, error) {
	if i := slices.Index(AuthenticDoppelMarks[:], DoppelMark(s)); i >= 0 {
		return i, nil
	}
	return -1, ErrInvalidDoppelMark
}

// doppelMarks returns the selectable marks for a Doppel round started with startingPlayers.
// Legacy registers indices 0..min(startingPlayers, len-1) (party2/lib/casino_doppel.cgi:13-17,76).
func doppelMarks(startingPlayers int) []DoppelMark {
	if startingPlayers <= 0 {
		return nil
	}
	return AuthenticDoppelMarks[:min(startingPlayers+1, len(AuthenticDoppelMarks))]
}

// StartDoppel initializes a Doppelganger round (party2/lib/casino_doppel.cgi:58-80).
func (s *Service) StartDoppel(ctx context.Context, roomID string, leaderID string) (*RoomDetail, error) {
	return s.startCardGame(ctx, roomID, leaderID, false)
}

// PlayDoppelAction handles a participant's mark selection, coin deduction, and showdown evaluation (party2/lib/casino_doppel.cgi:41-146).
// Transaction: RunInTx for SQL, with a separate staged Valkey publication boundary.
// Locks: room coordination, atomic account mutations, then winner characters (rank 2).
func (s *Service) PlayDoppelAction(ctx context.Context, roomID string, characterID string, markIndex int) (*RoomDetail, error) {
	return s.runRoomAction(ctx, roomID, characterID, func(txCtx context.Context, room *Room, member *RoomMember, out *RoundOutcome) ([]RoomMember, time.Time, error) {
		// A mid-game entrant (待機中) gets no marks (casino_doppel.cgi:11-12,41-42).
		if member.Action == MemberWaiting {
			return nil, time.Time{}, ErrAlreadyActed
		}

		marks := doppelMarks(room.StartingPlayerCount)
		if markIndex < 0 || markIndex >= len(marks) {
			return nil, time.Time{}, ErrInvalidDoppelMarkIndex
		}

		members, err := s.roomRepo.ListMembersForUpdate(txCtx, roomID)
		if err != nil {
			return nil, time.Time{}, err
		}

		// Deduct bet if this is the first selection for this player in this round
		if member.Card < 0 {
			if _, err := s.repo.DebitCardBet(txCtx, characterID, room.Rate); err != nil {
				return nil, time.Time{}, err
			}
			room.Pot += room.Rate
			out.Paid = room.Rate
		}

		now := time.Now().UTC()
		member.Card = markIndex
		member.Action = MemberAction(AuthenticDoppelMarks[markIndex])
		member.UpdatedAt = now
		member.LastActionAt = now
		leader := RoomMember{Card: -1}
		for i := range members {
			if members[i].CharacterID == characterID {
				members[i] = *member
			}
			if members[i].CharacterID == room.LeaderCharacterID {
				leader = members[i]
			}
		}

		if err := s.evaluateDoppelRound(txCtx, room, &members, leader, now, s.incrementCasinoWins, out); err != nil {
			return nil, time.Time{}, err
		}
		return members, now, nil
	})
}

// evaluateDoppelRound mirrors next_round, is_all_select, and battle (party2/lib/casino_doppel.cgi:85-146).
func (s *Service) evaluateDoppelRound(txCtx context.Context, room *Room, members *[]RoomMember, leader RoomMember, now time.Time, creditWins creditWinsFunc, out *RoundOutcome) error {
	if room.Round <= 0 || room.Status != RoomStatusInProgress {
		return nil
	}

	var participants []*RoomMember
	for i := range *members {
		m := &(*members)[i]
		if !m.IsSpectator {
			participants = append(participants, m)
		}
	}
	if len(participants) == 0 {
		return nil
	}

	for _, m := range participants {
		if m.Card < 0 && m.Action != MemberWaiting { // is_all_select skips 待機中
			return nil
		}
	}

	if room.Pot <= 0 {
		return nil
	}

	var matchedChildren []string
	for _, m := range participants {
		if m.CharacterID == room.LeaderCharacterID || m.Action == MemberWaiting {
			continue
		}
		if m.Card == leader.Card {
			matchedChildren = append(matchedChildren, m.CharacterID)
		}
	}

	out.DoppelParent = leader.CharacterName
	if leader.Card >= 0 {
		out.ParentMark = AuthenticDoppelMarks[leader.Card]
	}
	var showdownWinners []string
	if len(matchedChildren) >= 1 {
		payout := room.Pot / int64(len(matchedChildren))
		if payout > 0 {
			for _, childID := range matchedChildren {
				if _, err := s.repo.DeductBetAndCreditPayout(txCtx, childID, 0, payout); err != nil {
					return err
				}
			}
		}
		showdownWinners = matchedChildren

		// Leadership changes to one of the winners chosen at random (party2/lib/casino_doppel.cgi:133)
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(matchedChildren))))
		if err == nil {
			room.LeaderCharacterID = matchedChildren[n.Int64()]
		} else {
			room.LeaderCharacterID = matchedChildren[0]
		}
		out.NewLeader = memberName(*members, room.LeaderCharacterID)
		for _, childID := range matchedChildren {
			out.Payouts = append(out.Payouts, Payout{Name: memberName(*members, childID), Coins: payout})
		}
	} else {
		if _, err := s.repo.DeductBetAndCreditPayout(txCtx, room.LeaderCharacterID, 0, room.Pot); err != nil {
			return err
		}
		out.Payouts = []Payout{{Name: leader.CharacterName, Coins: room.Pot}}
		// The legacy parent payout does not record a win.
		return s.finalizeShowdown(txCtx, room, members, []string{room.LeaderCharacterID}, now, nil, out)
	}

	return s.finalizeShowdown(txCtx, room, members, showdownWinners, now, creditWins, out)
}
