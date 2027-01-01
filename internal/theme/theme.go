// Package theme lets players choose the image pack that draws their own screen.
package theme

import (
	"context"
	"errors"
	"slices"
)

// These two are no packs: an ID of a pack never starts with "@".
const (
	// Default is the administrator's order.
	Default = "@default"
	// Hours follows the top page through the day.
	Hours = "@hours"
)

// ErrUnknown refuses a theme that is not among the choices.
var ErrUnknown = errors.New("unknown theme")

// Choice is a theme on offer. Name is the pack's own, empty for Default and Hours.
type Choice struct{ ID, Name string }

// Store keeps the choice with the character's account.
type Store interface {
	Theme(ctx context.Context, characterID string) (string, error)
	SetTheme(ctx context.Context, characterID, theme string) error
}

// Service offers the themes and keeps what each player chose.
type Service struct {
	choices []Choice
	store   Store
}

// NewService offers packs in the administrator's order, and Hours when the top page
// has packs by the hour. Fewer than two packs leave nothing to choose.
func NewService(packs []Choice, hours bool, store Store) *Service {
	if len(packs) < 2 {
		return &Service{store: store}
	}
	choices := []Choice{{ID: Default}}
	if hours {
		choices = append(choices, Choice{ID: Hours})
	}
	return &Service{choices: append(choices, packs...), store: store}
}

// Choices lists the themes on offer, empty when there is nothing to choose.
func (s *Service) Choices() []Choice { return s.choices }

func (s *Service) find(id string) (Choice, bool) {
	i := slices.IndexFunc(s.choices, func(c Choice) bool { return c.ID == id })
	if i < 0 {
		return Choice{}, false
	}
	return s.choices[i], true
}

// Current is the player's theme. One whose pack is not in use now counts as
// Default but stays stored, so that it returns with the pack.
func (s *Service) Current(ctx context.Context, characterID string) (string, error) {
	if len(s.choices) == 0 {
		return Default, nil
	}
	id, err := s.store.Theme(ctx, characterID)
	if err != nil {
		return "", err
	}
	if _, offered := s.find(id); !offered {
		return Default, nil
	}
	return id, nil
}

// Choose stores a theme on offer for the character's account.
func (s *Service) Choose(ctx context.Context, characterID, id string) (Choice, error) {
	choice, offered := s.find(id)
	if !offered {
		return Choice{}, ErrUnknown
	}
	return choice, s.store.SetTheme(ctx, characterID, id)
}
