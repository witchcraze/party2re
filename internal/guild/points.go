package guild

import (
	"context"
	"math"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
)

// CalculateDecayedPoints calculates the new points after applying the decay factor.
// Formula: floor(points * factor). Returns 0 if points or factor is <= 0.
// Authentic legacy parity: login.cgi:448 ($gpoint = int($gpoint * 0.8)).
func CalculateDecayedPoints(points int64, factor float64) int64 { //lint:ignore production-deadcode tracked in #3415
	if points <= 0 || factor <= 0 {
		return 0
	}
	decayed := math.Floor(float64(points) * factor)
	if decayed < 0 {
		return 0
	}
	return int64(decayed)
}

// DecayGuildPoints applies point decay across all guilds with positive points.
// Uses DefaultPointDecayFactor (0.8) if factor <= 0.
func (s *Service) DecayGuildPoints(ctx context.Context, factor float64) error {
	if factor <= 0 {
		factor = DefaultPointDecayFactor
	}
	if factor > 1.0 {
		return ErrInvalidDecayFactor
	}
	return s.repo.DecayGuildPoints(ctx, factor, "")
}

// DecayDailyGuildPoints applies the decay of the current JST date unless it is already committed.
// Running it on every worker tick retries a failed date until that date ends; earlier dates are not made up.
func (s *Service) DecayDailyGuildPoints(ctx context.Context) error {
	date := s.nowFunc().In(timer.JST).Format(time.DateOnly)
	return s.repo.DecayGuildPoints(ctx, DefaultPointDecayFactor, date)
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
