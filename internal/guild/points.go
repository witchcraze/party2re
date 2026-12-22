package guild

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
)

// DecayGuildPoints applies point decay across all guilds with positive points
// and returns the applied factor. Uses DefaultPointDecayFactor (0.8) if factor <= 0.
func (s *Service) DecayGuildPoints(ctx context.Context, factor float64) (float64, error) {
	if factor <= 0 {
		factor = DefaultPointDecayFactor
	}
	if factor > 1.0 {
		return 0, ErrInvalidDecayFactor
	}
	if err := s.repo.DecayGuildPoints(ctx, factor, ""); err != nil {
		return 0, err
	}
	return factor, nil
}

// DecayDailyGuildPoints applies the decay of the current JST date unless it is already committed.
// Running it on every worker tick retries a failed date until that date ends; earlier dates are not made up.
func (s *Service) DecayDailyGuildPoints(ctx context.Context) error {
	s.decayMu.Lock()
	defer s.decayMu.Unlock()

	date := s.nowFunc().In(timer.JST).Format(time.DateOnly)
	if date == s.lastDecayDate {
		return nil
	}
	if err := s.repo.DecayGuildPoints(ctx, DefaultPointDecayFactor, date); err != nil {
		return err
	}
	s.lastDecayDate = date
	return nil
}

// Listing returns the latest public guild list snapshot.
func (s *Service) Listing(ctx context.Context) (Listing, error) {
	return s.repo.GetListing(ctx)
}

// AddPoints increments guild points directly by guild ID.
func (s *Service) AddPoints(ctx context.Context, guildID string, points int64) error {
	if guildID == "" || points <= 0 {
		return nil
	}
	return s.repo.AddPoints(ctx, guildID, points)
}

// AddGuildPoints awards guild points if the character is in a guild.
func (s *Service) AddGuildPoints(ctx context.Context, characterID string, points int) error {
	if characterID == "" || points <= 0 {
		return nil
	}
	return s.repo.AddGuildPoints(ctx, characterID, points)
}
