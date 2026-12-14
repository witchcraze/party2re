package timer_test

import (
	"context"
	"errors"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"testing"
	"time"
)

type errOnceQuotaStore struct {
	timer.OnceQuotaStore
	isLockedErr error
	tryLockErr  error
	releaseErr  error
}

func (s *errOnceQuotaStore) IsLocked(ctx context.Context, category, targetID string) (bool, error) {
	if s.isLockedErr != nil {
		return false, s.isLockedErr
	}
	return s.OnceQuotaStore.IsLocked(ctx, category, targetID)
}

func (s *errOnceQuotaStore) TryLockWithToken(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error) {
	if s.tryLockErr != nil {
		return false, s.tryLockErr
	}
	return s.OnceQuotaStore.TryLockWithToken(ctx, category, targetID, token, duration)
}

func (s *errOnceQuotaStore) ReleaseLockWithToken(ctx context.Context, category, targetID, token string) (bool, error) {
	if s.releaseErr != nil {
		return false, s.releaseErr
	}
	return s.OnceQuotaStore.ReleaseLockWithToken(ctx, category, targetID, token)
}

func TestNewOnceQuota_PanicsOnNil(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic when timer.OnceQuotaStore is nil")
		}
	}()
	timer.NewOnceQuota(nil)
}

func TestOnceQuota_AcquireReleaseAndReuse(t *testing.T) {
	ctx := context.Background()
	svc := timertest.NewMemoryService()
	quota := timer.NewOnceQuota(svc)

	used, err := quota.Used(ctx, "c1")
	if err != nil || used {
		t.Fatalf("initial Used = %v, %v; want false", used, err)
	}

	release1, err := quota.Acquire(ctx, "c1", "run-1")
	if err != nil {
		t.Fatalf("Acquire run-1: %v", err)
	}
	if used, err := quota.Used(ctx, "c1"); err != nil || !used {
		t.Fatalf("after Acquire Used = %v, %v; want true", used, err)
	}

	// Competing acquire with another token is rejected with timer.ErrOnceQuotaUsed.
	if _, err := quota.Acquire(ctx, "c1", "run-2"); !errors.Is(err, timer.ErrOnceQuotaUsed) {
		t.Fatalf("competing Acquire err = %v, want timer.ErrOnceQuotaUsed", err)
	}
	// Reacquire with a different token also rejects without releasing run-1.
	if _, err := quota.Reacquire(ctx, "c1", "run-2"); !errors.Is(err, timer.ErrOnceQuotaUsed) {
		t.Fatalf("competing Reacquire err = %v, want timer.ErrOnceQuotaUsed", err)
	}

	// Reacquire with the same token clears the orphaned claim and re-claims.
	release1Retry, err := quota.Reacquire(ctx, "c1", "run-1")
	if err != nil {
		t.Fatalf("Reacquire same token: %v", err)
	}
	if err := release1Retry(ctx); err != nil {
		t.Fatalf("release1Retry: %v", err)
	}
	if used, err := quota.Used(ctx, "c1"); err != nil || used {
		t.Fatalf("after release1Retry Used = %v, %v; want false", used, err)
	}

	// Stale release callback cannot delete a successor token after reset.
	staleRelease, err := quota.Acquire(ctx, "c1", "stale-run")
	if err != nil {
		t.Fatalf("Acquire stale-run: %v", err)
	}
	if err := svc.ReleaseLock(ctx, timer.CategoryDungeonOnce, "c1"); err != nil {
		t.Fatalf("simulate wake reset: %v", err)
	}
	successorRelease, err := quota.Acquire(ctx, "c1", "successor-run")
	if err != nil {
		t.Fatalf("Acquire successor-run: %v", err)
	}
	if err := staleRelease(ctx); err != nil {
		t.Fatalf("staleRelease: %v", err)
	}
	if used, err := quota.Used(ctx, "c1"); err != nil || !used {
		t.Fatalf("successor token released by stale callback: used=%v err=%v", used, err)
	}
	if err := successorRelease(ctx); err != nil {
		t.Fatalf("successorRelease: %v", err)
	}
	_ = release1 // unused after retry re-acquired the same token
}

func TestOnceQuota_PropagatesStorageErrors(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("valkey unavailable")

	if _, err := timer.NewOnceQuota(&errOnceQuotaStore{OnceQuotaStore: timertest.NewMemoryService(), isLockedErr: boom}).Used(ctx, "c1"); !errors.Is(err, boom) {
		t.Fatalf("Used err = %v, want %v", err, boom)
	}
	if _, err := timer.NewOnceQuota(&errOnceQuotaStore{OnceQuotaStore: timertest.NewMemoryService(), tryLockErr: boom}).Acquire(ctx, "c1", "tok"); !errors.Is(err, boom) {
		t.Fatalf("Acquire err = %v, want %v", err, boom)
	}
	if _, err := timer.NewOnceQuota(&errOnceQuotaStore{OnceQuotaStore: timertest.NewMemoryService(), releaseErr: boom}).Reacquire(ctx, "c1", "tok"); !errors.Is(err, boom) {
		t.Fatalf("Reacquire err = %v, want %v", err, boom)
	}

	store := &errOnceQuotaStore{OnceQuotaStore: timertest.NewMemoryService()}
	release, err := timer.NewOnceQuota(store).Acquire(ctx, "c1", "tok")
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	store.releaseErr = boom
	if err := release(ctx); !errors.Is(err, boom) {
		t.Fatalf("release err = %v, want %v", err, boom)
	}
}
