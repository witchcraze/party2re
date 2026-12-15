package guild_test

import (
	"context"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/guild"
)

func TestService_DecayGuildPoints(t *testing.T) {
	ctx := context.Background()

	t.Run("successful decay with specified factor", func(t *testing.T) {
		var receivedFactor float64
		repo := &mockGuildRepo{
			decayGuildPointsFn: func(ctx context.Context, factor float64, scheduledDate string) error {
				if scheduledDate != "" {
					t.Errorf("manual decay passed a scheduled date: %q", scheduledDate)
				}
				receivedFactor = factor
				return nil
			},
		}

		svc, err := guild.NewService(repo)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		if err := svc.DecayGuildPoints(ctx, 0.75); err != nil {
			t.Fatalf("DecayGuildPoints failed: %v", err)
		}

		if receivedFactor != 0.75 {
			t.Errorf("expected factor 0.75, got %f", receivedFactor)
		}
	})

	t.Run("default factor applied when factor <= 0", func(t *testing.T) {
		var receivedFactor float64
		repo := &mockGuildRepo{
			decayGuildPointsFn: func(ctx context.Context, factor float64, _ string) error {
				receivedFactor = factor
				return nil
			},
		}

		svc, err := guild.NewService(repo)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		if err := svc.DecayGuildPoints(ctx, 0.0); err != nil {
			t.Fatalf("DecayGuildPoints failed: %v", err)
		}

		if receivedFactor != guild.DefaultPointDecayFactor {
			t.Errorf("expected default factor %f, got %f", guild.DefaultPointDecayFactor, receivedFactor)
		}
	})

	t.Run("factor > 1.0 returns ErrInvalidDecayFactor", func(t *testing.T) {
		repo := &mockGuildRepo{}
		svc, err := guild.NewService(repo)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		err = svc.DecayGuildPoints(ctx, 1.05)
		if !errors.Is(err, guild.ErrInvalidDecayFactor) {
			t.Errorf("expected ErrInvalidDecayFactor, got %v", err)
		}
	})

	t.Run("repository error is propagated", func(t *testing.T) {
		expectedErr := errors.New("db error")
		repo := &mockGuildRepo{
			decayGuildPointsFn: func(ctx context.Context, factor float64, _ string) error {
				return expectedErr
			},
		}

		svc, err := guild.NewService(repo)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		err = svc.DecayGuildPoints(ctx, 0.8)
		if !errors.Is(err, expectedErr) {
			t.Errorf("expected %v, got %v", expectedErr, err)
		}
	})
}
