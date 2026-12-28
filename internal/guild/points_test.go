package guild_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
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

		svc, err := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		applied, err := svc.DecayGuildPoints(ctx, 0.75)
		if err != nil {
			t.Fatalf("DecayGuildPoints failed: %v", err)
		}

		if applied != 0.75 || receivedFactor != 0.75 {
			t.Errorf("expected factor 0.75, got applied=%f received=%f", applied, receivedFactor)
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

		svc, err := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		applied, err := svc.DecayGuildPoints(ctx, 0.0)
		if err != nil {
			t.Fatalf("DecayGuildPoints failed: %v", err)
		}

		if applied != guild.DefaultPointDecayFactor || receivedFactor != guild.DefaultPointDecayFactor {
			t.Errorf("expected default factor %f, got applied=%f received=%f", guild.DefaultPointDecayFactor, applied, receivedFactor)
		}
	})

	t.Run("factor > 1.0 returns ErrInvalidDecayFactor", func(t *testing.T) {
		repo := &mockGuildRepo{}
		svc, err := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		applied, err := svc.DecayGuildPoints(ctx, 1.05)
		if !errors.Is(err, guild.ErrInvalidDecayFactor) {
			t.Errorf("expected ErrInvalidDecayFactor, got %v", err)
		}
		if applied != 0 {
			t.Errorf("expected applied factor 0 on error, got %f", applied)
		}
	})

	t.Run("repository error is propagated", func(t *testing.T) {
		expectedErr := errors.New("db error")
		repo := &mockGuildRepo{
			decayGuildPointsFn: func(ctx context.Context, factor float64, _ string) error {
				return expectedErr
			},
		}

		svc, err := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		applied, err := svc.DecayGuildPoints(ctx, 0.8)
		if !errors.Is(err, expectedErr) {
			t.Errorf("expected %v, got %v", expectedErr, err)
		}
		if applied != 0 {
			t.Errorf("expected applied factor 0 on error, got %f", applied)
		}
	})
}

func TestService_DecayDailyGuildPoints(t *testing.T) {
	ctx := context.Background()

	t.Run("same-day cache hit skips repository", func(t *testing.T) {
		now := time.Date(2026, 12, 2, 0, 0, 0, 0, timer.JST)
		var calls int
		var dates []string
		repo := &mockGuildRepo{
			decayGuildPointsFn: func(_ context.Context, factor float64, scheduledDate string) error {
				calls++
				if factor != guild.DefaultPointDecayFactor {
					t.Errorf("factor = %f, want %f", factor, guild.DefaultPointDecayFactor)
				}
				dates = append(dates, scheduledDate)
				return nil
			},
		}
		svc, err := guild.NewService(repo, socialtest.Guild(), guild.WithClock(func() time.Time { return now.UTC() }), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		if err := svc.DecayDailyGuildPoints(ctx); err != nil {
			t.Fatalf("first DecayDailyGuildPoints failed: %v", err)
		}
		now = time.Date(2026, 12, 2, 23, 59, 59, 0, timer.JST)
		if err := svc.DecayDailyGuildPoints(ctx); err != nil {
			t.Fatalf("second DecayDailyGuildPoints failed: %v", err)
		}
		if calls != 1 {
			t.Fatalf("repo calls = %d, want 1 (dates=%v)", calls, dates)
		}
		if len(dates) != 1 || dates[0] != "2026-12-02" {
			t.Fatalf("dates = %v, want [2026-12-02]", dates)
		}
	})

	t.Run("error does not populate cache and retries on next tick", func(t *testing.T) {
		now := time.Date(2026, 12, 2, 12, 0, 0, 0, timer.JST)
		expectedErr := errors.New("transient db error")
		var calls int
		repo := &mockGuildRepo{
			decayGuildPointsFn: func(_ context.Context, _ float64, scheduledDate string) error {
				calls++
				if scheduledDate != "2026-12-02" {
					t.Errorf("scheduledDate = %q, want 2026-12-02", scheduledDate)
				}
				if calls == 1 {
					return expectedErr
				}
				return nil
			},
		}
		svc, err := guild.NewService(repo, socialtest.Guild(), guild.WithClock(func() time.Time { return now.UTC() }), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		if err := svc.DecayDailyGuildPoints(ctx); !errors.Is(err, expectedErr) {
			t.Fatalf("first call err = %v, want %v", err, expectedErr)
		}
		if err := svc.DecayDailyGuildPoints(ctx); err != nil {
			t.Fatalf("retry call failed: %v", err)
		}
		if err := svc.DecayDailyGuildPoints(ctx); err != nil {
			t.Fatalf("cached call failed: %v", err)
		}
		if calls != 2 {
			t.Fatalf("repo calls = %d, want 2", calls)
		}
	})

	t.Run("JST midnight rollover invokes repository for new date", func(t *testing.T) {
		now := time.Date(2026, 12, 2, 23, 59, 59, 0, timer.JST)
		var dates []string
		failNextDayOnce := true
		nextDayErr := errors.New("midnight db error")
		repo := &mockGuildRepo{
			decayGuildPointsFn: func(_ context.Context, _ float64, scheduledDate string) error {
				dates = append(dates, scheduledDate)
				if scheduledDate == "2026-12-03" && failNextDayOnce {
					failNextDayOnce = false
					return nextDayErr
				}
				return nil
			},
		}
		svc, err := guild.NewService(repo, socialtest.Guild(), guild.WithClock(func() time.Time { return now.UTC() }), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		if err := svc.DecayDailyGuildPoints(ctx); err != nil {
			t.Fatalf("day 1 failed: %v", err)
		}
		now = now.Add(time.Second) // 2026-12-03 00:00:00 JST
		if err := svc.DecayDailyGuildPoints(ctx); !errors.Is(err, nextDayErr) {
			t.Fatalf("day 2 first attempt err = %v, want %v", err, nextDayErr)
		}
		if err := svc.DecayDailyGuildPoints(ctx); err != nil {
			t.Fatalf("day 2 retry failed: %v", err)
		}
		if err := svc.DecayDailyGuildPoints(ctx); err != nil {
			t.Fatalf("day 2 cached call failed: %v", err)
		}
		want := []string{"2026-12-02", "2026-12-03", "2026-12-03"}
		if len(dates) != len(want) {
			t.Fatalf("dates = %v, want %v", dates, want)
		}
		for i := range want {
			if dates[i] != want[i] {
				t.Fatalf("dates = %v, want %v", dates, want)
			}
		}
	})

	t.Run("concurrent same-day calls invoke repository once", func(t *testing.T) {
		now := time.Date(2026, 12, 2, 8, 0, 0, 0, timer.JST)
		var calls atomic.Int32
		repo := &mockGuildRepo{
			decayGuildPointsFn: func(_ context.Context, _ float64, _ string) error {
				calls.Add(1)
				return nil
			},
		}
		svc, err := guild.NewService(repo, socialtest.Guild(), guild.WithClock(func() time.Time { return now.UTC() }), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		const workers = 16
		var ready, wg sync.WaitGroup
		start := make(chan struct{})
		ready.Add(workers)
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				ready.Done()
				<-start
				if err := svc.DecayDailyGuildPoints(ctx); err != nil {
					t.Errorf("DecayDailyGuildPoints failed: %v", err)
				}
			}()
		}
		ready.Wait()
		close(start)
		wg.Wait()

		if got := calls.Load(); got != 1 {
			t.Fatalf("repo calls = %d, want 1", got)
		}
	})
}
