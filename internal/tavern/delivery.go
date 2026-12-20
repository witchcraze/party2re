package tavern

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// DeliveryReservation represents a reserved meal to be eaten upon adventure completion.
type DeliveryReservation struct {
	CharacterID string    `json:"character_id"`
	ItemID      string    `json:"item_id"`
	ItemName    string    `json:"item_name"`
	Price       int       `json:"price"`
	HPHeal      int       `json:"hp_heal"`
	MPHeal      int       `json:"mp_heal"`
	Tickets     int       `json:"tickets"`
	CreatedAt   time.Time `json:"created_at"`
}

// ReserveDelivery sets a pending delivery order.
func (s *Service) ReserveDelivery(ctx context.Context, characterID string, itemID string) (DeliveryReservation, error) {
	charID := strings.TrimSpace(characterID)
	if charID == "" {
		return DeliveryReservation{}, ErrInvalidCharacterID
	}

	item, ok := s.catalog.GetItem(itemID)
	if !ok {
		return DeliveryReservation{}, ErrMenuItemNotFound
	}

	if _, err := s.charRepo.FindByID(ctx, charID); err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return DeliveryReservation{}, ErrCharacterNotFound
		}
		return DeliveryReservation{}, err
	}

	delivery := DeliveryReservation{
		CharacterID: charID,
		ItemID:      item.ID,
		ItemName:    item.Name,
		Price:       item.Price,
		HPHeal:      item.HPHeal,
		MPHeal:      item.MPHeal,
		Tickets:     item.Tickets,
		CreatedAt:   time.Now().UTC(),
	}

	if err := s.repo.SaveDelivery(ctx, delivery); err != nil {
		return DeliveryReservation{}, err
	}
	return delivery, nil
}

// GetDelivery returns the current delivery reservation for a character.
func (s *Service) GetDelivery(ctx context.Context, characterID string) (DeliveryReservation, error) {
	charID := strings.TrimSpace(characterID)
	if charID == "" {
		return DeliveryReservation{}, ErrInvalidCharacterID
	}

	delivery, err := s.repo.GetDelivery(ctx, charID)
	if err != nil {
		if errors.Is(err, ErrNoActiveDelivery) {
			return DeliveryReservation{}, ErrNoActiveDelivery
		}
		return DeliveryReservation{}, err
	}
	return delivery, nil
}

// CancelDelivery cancels the active delivery reservation.
func (s *Service) CancelDelivery(ctx context.Context, characterID string) error {
	charID := strings.TrimSpace(characterID)
	if charID == "" {
		return ErrInvalidCharacterID
	}

	_, err := s.repo.GetDelivery(ctx, charID)
	if err != nil {
		if errors.Is(err, ErrNoActiveDelivery) {
			return ErrNoActiveDelivery
		}
		return err
	}

	return s.repo.DeleteDelivery(ctx, charID)
}

// ClaimDelivery consumes the active delivery meal (e.g. after adventure).
func (s *Service) ClaimDelivery(ctx context.Context, characterID string) (OrderResult, error) {
	charID := strings.TrimSpace(characterID)
	if charID == "" {
		return OrderResult{}, ErrInvalidCharacterID
	}

	var result OrderResult

	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		delivery, err := s.repo.GetDelivery(txCtx, charID)
		if err != nil {
			if errors.Is(err, ErrNoActiveDelivery) {
				return ErrNoActiveDelivery
			}
			return err
		}
		if delivery.ItemID == "" {
			return ErrNoActiveDelivery
		}

		item, ok := s.catalog.GetItem(delivery.ItemID)
		if !ok {
			item = MenuItem{
				ID:       delivery.ItemID,
				Name:     delivery.ItemName,
				Price:    delivery.Price,
				HPHeal:   delivery.HPHeal,
				MPHeal:   delivery.MPHeal,
				Tickets:  delivery.Tickets,
				Category: "Delivery",
			}
		}

		char, err := s.charRepo.FindByIDForUpdate(txCtx, charID)
		if err != nil {
			if errors.Is(err, corecharacter.ErrNotFound) {
				return ErrCharacterNotFound
			}
			return err
		}

		status, err := s.repo.GetCharacterStatus(txCtx, charID)
		if err != nil {
			return err
		}

		if char.Money < delivery.Price {
			return UnaffordableDeliveryError{ItemName: delivery.ItemName}
		}

		// Calculate HP/MP healing
		hpHealed := 0
		if delivery.HPHeal > 0 {
			missingHP := char.Stats.MaxHP - char.Stats.HP
			if missingHP > 0 {
				if delivery.HPHeal > missingHP {
					hpHealed = missingHP
				} else {
					hpHealed = delivery.HPHeal
				}
				char.Stats.HP += hpHealed
			}
		}

		mpHealed := 0
		if delivery.MPHeal > 0 {
			missingMP := char.Stats.MaxMP - char.Stats.MP
			if missingMP > 0 {
				if delivery.MPHeal > missingMP {
					mpHealed = missingMP
				} else {
					mpHealed = delivery.MPHeal
				}
				char.Stats.MP += mpHealed
			}
		}

		if err := char.DeductMoney(delivery.Price); err != nil {
			return ErrInsufficientFunds
		}

		if err := s.charRepo.Update(txCtx, char); err != nil {
			return fmt.Errorf("failed to update character after delivery meal: %w", err)
		}

		// Update tavern status
		now := time.Now().UTC()
		status.LastEatenAt = &now
		status.TotalMealsEaten++
		status.TotalGoldSpent += int64(delivery.Price)
		status.UpdatedAt = now

		if err := s.repo.UpsertCharacterStatus(txCtx, status); err != nil {
			return fmt.Errorf("failed to update tavern character status: %w", err)
		}

		result = OrderResult{
			CharacterID:    char.ID,
			Item:           item,
			HPHealed:       hpHealed,
			MPHealed:       mpHealed,
			CurrentHP:      char.Stats.HP,
			CurrentMP:      char.Stats.MP,
			RemainingGold:  char.Money,
			TicketsAwarded: 0,
			TotalTickets:   0,
		}
		return nil
	})

	if err != nil {
		return OrderResult{}, err
	}
	return result, nil
}

// UnaffordableDeliveryError is ErrInsufficientFunds for a delivery, naming the
// meal for the battle-end notice (_battle.cgi:1372).
type UnaffordableDeliveryError struct{ ItemName string }

func (e UnaffordableDeliveryError) Error() string { return ErrInsufficientFunds.Error() }
func (e UnaffordableDeliveryError) Unwrap() error { return ErrInsufficientFunds }

// DeliveryOutcome records the result of settling a standing delivery on exit.
type DeliveryOutcome struct {
	ItemName string
	Paid     bool
}

// SettleDelivery claims any standing delivery, returning nil when none stands
// and Paid=false when the character cannot afford it.
func (s *Service) SettleDelivery(ctx context.Context, characterID string) (*DeliveryOutcome, error) {
	result, err := s.ClaimDelivery(ctx, characterID)
	if errors.Is(err, ErrNoActiveDelivery) {
		return nil, nil
	}
	if unpaid, ok := errors.AsType[UnaffordableDeliveryError](err); ok {
		return &DeliveryOutcome{ItemName: unpaid.ItemName, Paid: false}, nil
	}
	if err != nil {
		return nil, err
	}
	return &DeliveryOutcome{ItemName: result.Item.Name, Paid: true}, nil
}

// SettleExit resets fullness and settles any standing delivery on room or run exit.
func (s *Service) SettleExit(ctx context.Context, characterID string) (*DeliveryOutcome, error) {
	if err := s.ResetFullness(ctx, characterID); err != nil {
		return nil, err
	}
	return s.SettleDelivery(ctx, characterID)
}
