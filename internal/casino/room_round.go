package casino

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"time"
)

func (s *Service) startCardGame(ctx context.Context, roomID string, leaderID string, dealDeck bool) (*RoomDetail, error) {
	if leaderID == "" {
		return nil, ErrInvalidCharacterID
	}
	if s.roomRepo == nil {
		return nil, errors.New("room repository is required")
	}

	var detail *RoomDetail
	err := s.withRoomMutationLock(ctx, roomID, leaderID, func(lockedCtx context.Context) error {
		txErr := s.txProvider.RunInTx(lockedCtx, func(txCtx context.Context) error {
			room, err := s.roomRepo.GetRoomForUpdate(txCtx, roomID)
			if err != nil {
				return err
			}
			if room.LeaderCharacterID != leaderID {
				return ErrNotLeader
			}
			if room.Round > 0 {
				return ErrGameInProgress
			}

			members, err := s.roomRepo.ListMembersForUpdate(txCtx, roomID)
			if err != nil {
				return err
			}

			participantCount := 0
			for _, m := range members {
				if !m.IsSpectator {
					participantCount++
				}
			}
			if participantCount < MinPartyCount {
				return ErrNotEnoughPlayers
			}

			var cardDeck []int
			if dealDeck {
				cardDeck = make([]int, 13)
				for i := 0; i < 13; i++ {
					cardDeck[i] = i
				}
			}

			now := time.Now().UTC()
			for i := range members {
				if members[i].IsSpectator {
					continue
				}
				if dealDeck {
					n, err := rand.Int(rand.Reader, big.NewInt(int64(len(cardDeck))))
					if err != nil {
						return err
					}
					idx := int(n.Int64())
					members[i].Card = cardDeck[idx]
					cardDeck = append(cardDeck[:idx], cardDeck[idx+1:]...)
				} else {
					members[i].Card = -1
				}
				members[i].Action = MemberUndecided
				members[i].UpdatedAt = now
				if members[i].CharacterID == leaderID {
					members[i].LastActionAt = now
				}
			}

			room.Round = 1
			room.Status = RoomStatusInProgress
			room.CurrentBet = room.Rate
			if dealDeck {
				room.MaxBet = room.Rate * 5
				room.StartingPlayerCount = 0
			} else {
				room.MaxBet = room.Rate
				// Legacy fixes Doppel mark bounds at kaishi using the starting participant count (party2/lib/casino_doppel.cgi:76).
				room.StartingPlayerCount = participantCount
			}
			room.Pot = 0
			room.WinnerCharacterIDs = nil
			room.UpdatedAt = now

			return s.roomRepo.UpdateRoomDetail(txCtx, RoomDetail{Room: *room, Members: members})
		})
		if txErr != nil {
			return txErr
		}
		var err error
		detail, err = s.getRoomDetail(lockedCtx, roomID, leaderID)
		return err
	})
	if err != nil {
		return nil, err
	}

	return detail, nil
}

func (s *Service) runRoomAction(
	ctx context.Context,
	roomID string,
	characterID string,
	apply func(txCtx context.Context, room *Room, member *RoomMember, out *RoundOutcome) ([]RoomMember, time.Time, error),
) (*RoomDetail, error) {
	if characterID == "" {
		return nil, ErrInvalidCharacterID
	}
	if s.roomRepo == nil {
		return nil, errors.New("room repository is required")
	}

	var detail *RoomDetail
	var outcome RoundOutcome
	var readErr error
	var secondarySyncErr error

	err := s.withRoomMutationLock(ctx, roomID, characterID, func(lockedCtx context.Context) error {
		txErr := s.txProvider.RunInTx(lockedCtx, func(txCtx context.Context) error {
			room, err := s.roomRepo.GetRoomForUpdate(txCtx, roomID)
			if err != nil {
				return err
			}
			if room.Round <= 0 || room.Status != RoomStatusInProgress {
				return ErrGameNotInRound
			}

			member, err := s.roomRepo.GetMemberForUpdate(txCtx, roomID, characterID)
			if err != nil {
				return err
			}
			if member.IsSpectator {
				return ErrSpectatorCannot
			}

			members, updatedAt, err := apply(txCtx, room, member, &outcome)
			if err != nil {
				return err
			}
			// A bet may overdraw the actor only until the request saves them, after
			// any settlement it caused (party2/lib/system.cgi:70).
			acc, err := s.repo.GetAccount(txCtx, characterID)
			if err != nil {
				return err
			}
			if acc.Coins < 0 {
				if _, err := s.repo.AdjustCoins(txCtx, characterID, -acc.Coins); err != nil {
					return err
				}
			}

			room.UpdatedAt = updatedAt
			if err := s.roomRepo.UpdateRoomDetail(txCtx, RoomDetail{Room: *room, Members: members}); err != nil {
				if errors.Is(err, ErrSecondarySync) {
					secondarySyncErr = err
				} else {
					return err
				}
			}
			return nil
		})
		if txErr != nil {
			return txErr
		}
		if secondarySyncErr != nil {
			return secondarySyncErr
		}
		detail, readErr = s.getRoomDetail(lockedCtx, roomID, characterID)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if readErr != nil {
		return nil, readErr
	}

	detail.Outcome = outcome
	return detail, nil
}

type creditWinsFunc func(ctx context.Context, winnerIDs []string) error

func (s *Service) incrementCasinoWins(txCtx context.Context, winnerIDs []string) error {
	if len(winnerIDs) == 0 {
		return nil
	}
	if s.charRepo == nil {
		return errors.New("character repository is required")
	}
	ids := slices.Clone(winnerIDs)
	slices.Sort(ids)
	for _, winnerID := range slices.Compact(ids) {
		wChar, err := s.charRepo.FindByIDForUpdate(txCtx, winnerID)
		if err != nil {
			return err
		}
		wChar.CasinoWins++
		if err := s.charRepo.Update(txCtx, wChar); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) finalizeShowdown(txCtx context.Context, room *Room, members *[]RoomMember, winnerIDs []string, now time.Time, creditWins creditWinsFunc, out *RoundOutcome) error {
	if creditWins != nil && len(winnerIDs) > 0 {
		if err := creditWins(txCtx, winnerIDs); err != nil {
			return err
		}
	}

	out.Settled = true
	room.Round = 0
	room.Status = RoomStatusWaiting
	room.CurrentBet = room.Rate
	room.Pot = 0
	room.StartingPlayerCount = 0
	room.WinnerCharacterIDs = winnerIDs

	primaryWinner := ""
	if len(winnerIDs) > 0 {
		primaryWinner = winnerIDs[0]
	}

	var eliminated []string
	for i := range *members {
		m := &(*members)[i]
		if m.IsSpectator {
			continue
		}
		pAcc, err := s.repo.GetAccount(txCtx, m.CharacterID)
		if err != nil {
			return fmt.Errorf("getting casino account for member %s: %w", m.CharacterID, err)
		}
		if pAcc.Coins <= 0 {
			eliminated = append(eliminated, m.CharacterID)
			out.Eliminated = append(out.Eliminated, m.CharacterName)
			if room.LeaderCharacterID == m.CharacterID && primaryWinner != "" {
				room.LeaderCharacterID = primaryWinner
				out.NewLeader = memberName(*members, primaryWinner)
			}
		} else {
			if room.GameType != GameTypeHighLow {
				m.Action = MemberWaiting
			}
			m.UpdatedAt = now
		}
	}

	*members = slices.DeleteFunc(*members, func(m RoomMember) bool {
		return slices.Contains(eliminated, m.CharacterID)
	})
	return nil
}
