package tavern

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/economy"
)

// OrderMeal executes an immediate meal purchase and consumption.
// Transaction: ExecuteTransaction
// Lock Order: characters(2) -> [guilds(7)] -> tavern_character_status(8)
func (s *Service) OrderMeal(ctx context.Context, characterID string, itemID string) (OrderResult, error) {
	charID := strings.TrimSpace(characterID)
	if charID == "" {
		return OrderResult{}, ErrInvalidCharacterID
	}

	item, ok := s.catalog.GetItem(itemID)
	if !ok {
		return OrderResult{}, ErrMenuItemNotFound
	}

	var result OrderResult

	_, err := s.txRunner.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID: charID,
	}, func(tc *economy.TxContext) error {
		status, err := s.repo.GetCharacterStatus(tc, charID)
		if err != nil {
			return err
		}

		if status.IsFull {
			return ErrAlreadyFull
		}

		if tc.Character.Money < item.Price {
			return ErrInsufficientFunds
		}

		// Calculate HP/MP healing
		hpHealed := 0
		if item.HPHeal > 0 {
			missingHP := tc.Character.Stats.MaxHP - tc.Character.Stats.HP
			if missingHP > 0 {
				if item.HPHeal > missingHP {
					hpHealed = missingHP
				} else {
					hpHealed = item.HPHeal
				}
				tc.Character.Stats.HP += hpHealed
			}
		}

		mpHealed := 0
		if item.MPHeal > 0 {
			missingMP := tc.Character.Stats.MaxMP - tc.Character.Stats.MP
			if missingMP > 0 {
				if item.MPHeal > missingMP {
					mpHealed = missingMP
				} else {
					mpHealed = item.MPHeal
				}
				tc.Character.Stats.MP += mpHealed
			}
		}

		if err := tc.Character.DeductMoney(item.Price); err != nil {
			return ErrInsufficientFunds
		}

		ticketsAwarded, totalTickets := 0, 0
		if s.lotteryRepo != nil && item.Tickets > 0 {
			totalTickets, err = s.lotteryRepo.AddRaffleTickets(tc, charID, item.Tickets)
			if err != nil {
				return fmt.Errorf("failed to award raffle tickets: %w", err)
			}
			ticketsAwarded = item.Tickets
		}

		// +2 GP for the affiliated guild (bar.cgi:118).
		if s.guildPoints != nil {
			if err := s.guildPoints.AddGuildPoints(tc, charID, 2); err != nil {
				return fmt.Errorf("failed to award guild points: %w", err)
			}
		}

		// Update tavern status
		now := time.Now().UTC()
		status.IsFull = true
		status.LastEatenAt = &now
		status.TotalMealsEaten++
		status.TotalGoldSpent += int64(item.Price)
		status.UpdatedAt = now

		if err := s.repo.UpsertCharacterStatus(tc, status); err != nil {
			return fmt.Errorf("failed to update tavern character status: %w", err)
		}

		result = OrderResult{
			CharacterID:    tc.Character.ID,
			Item:           item,
			HPHealed:       hpHealed,
			MPHealed:       mpHealed,
			CurrentHP:      tc.Character.Stats.HP,
			CurrentMP:      tc.Character.Stats.MP,
			RemainingGold:  tc.Character.Money,
			TicketsAwarded: ticketsAwarded,
			TotalTickets:   totalTickets,
		}
		return nil
	})

	if err != nil {
		return OrderResult{}, mapEconomyError(err)
	}
	return result, nil
}
