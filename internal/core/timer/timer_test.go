package timer_test

import (
	"context"
	"errors"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

func TestNextMidnightJST(t *testing.T) {
	// 2026-09-09 15:30:00 timer.JST -> next midnight should be 2026-09-10 00:00:00 timer.JST
	now := time.Date(2026, 9, 9, 15, 30, 0, 0, timer.JST)
	next := timer.NextMidnightJST(now)

	expected := time.Date(2026, 9, 10, 0, 0, 0, 0, timer.JST)
	if !next.Equal(expected) {
		t.Fatalf("expected %v, got %v", expected, next)
	}

	// 2026-09-09 23:59:59 timer.JST -> next midnight should be 2026-09-10 00:00:00 timer.JST
	late := time.Date(2026, 9, 9, 23, 59, 59, 0, timer.JST)
	nextLate := timer.NextMidnightJST(late)
	if !nextLate.Equal(expected) {
		t.Fatalf("expected %v, got %v", expected, nextLate)
	}

	// Exact midnight 2026-09-09 00:00:00 timer.JST -> strictly after -> 2026-09-10 00:00:00 timer.JST
	atMidnight := time.Date(2026, 9, 9, 0, 0, 0, 0, timer.JST)
	if got := timer.NextMidnightJST(atMidnight); !got.Equal(expected) {
		t.Fatalf("at midnight: expected %v, got %v", expected, got)
	}

	// Non-timer.JST input location (2026-09-09 14:59:59 UTC == 2026-09-09 23:59:59 timer.JST)
	utc := time.Date(2026, 9, 9, 14, 59, 59, 0, time.UTC)
	if got := timer.NextMidnightJST(utc); !got.Equal(expected) {
		t.Fatalf("utc input: expected %v, got %v", expected, got)
	}
}

func TestNewService_NilClientPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected nil Valkey client to be rejected")
		}
	}()
	timer.NewService(nil)
}

func TestMemoryTimer_LockLifecycle(t *testing.T) {
	ctx := context.Background()
	svc := timertest.NewMemoryService()

	charID := "char-123"

	// Initially not locked
	locked, err := svc.IsLocked(ctx, timer.CategorySleep, charID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if locked {
		t.Fatal("expected not locked initially")
	}
	initialRem, err := svc.GetRemainingLock(ctx, timer.CategorySleep, charID)
	if err != nil || initialRem != 0 {
		t.Fatalf("expected 0 remaining initially, got %v, err=%v", initialRem, err)
	}

	// Set lock for 100ms
	if err := svc.SetLock(ctx, timer.CategorySleep, charID, 100*time.Millisecond); err != nil {
		t.Fatalf("failed to set lock: %v", err)
	}

	// Should be locked
	locked, err = svc.IsLocked(ctx, timer.CategorySleep, charID)
	if err != nil || !locked {
		t.Fatalf("expected locked, got locked=%v, err=%v", locked, err)
	}

	rem, err := svc.GetRemainingLock(ctx, timer.CategorySleep, charID)
	if err != nil || rem <= 0 {
		t.Fatalf("expected positive remaining, got %v, err=%v", rem, err)
	}

	// Wait for expiry
	time.Sleep(120 * time.Millisecond)

	locked, err = svc.IsLocked(ctx, timer.CategorySleep, charID)
	if err != nil || locked {
		t.Fatalf("expected expired, got locked=%v, err=%v", locked, err)
	}

	rem, err = svc.GetRemainingLock(ctx, timer.CategorySleep, charID)
	if err != nil || rem != 0 {
		t.Fatalf("expected 0 remaining, got %v, err=%v", rem, err)
	}

	// Set lock and release early
	if err := svc.SetLock(ctx, timer.CategorySleep, charID, 10*time.Second); err != nil {
		t.Fatalf("failed to set lock: %v", err)
	}
	if err := svc.ReleaseLock(ctx, timer.CategorySleep, charID); err != nil {
		t.Fatalf("failed to release lock: %v", err)
	}
	locked, _ = svc.IsLocked(ctx, timer.CategorySleep, charID)
	if locked {
		t.Fatal("expected lock to be released")
	}
}

func TestTimer_ValidationErrors(t *testing.T) {
	ctx := context.Background()
	svc := timertest.NewMemoryService()

	// SetLock
	if err := svc.SetLock(ctx, "", "id", time.Second); !errors.Is(err, timer.ErrInvalidCategory) {
		t.Fatalf("expected timer.ErrInvalidCategory, got %v", err)
	}
	if err := svc.SetLock(ctx, "cat", "", time.Second); !errors.Is(err, timer.ErrEmptyID) {
		t.Fatalf("expected timer.ErrEmptyID, got %v", err)
	}

	// IsLocked
	if _, err := svc.IsLocked(ctx, "", "id"); !errors.Is(err, timer.ErrInvalidCategory) {
		t.Fatalf("expected timer.ErrInvalidCategory, got %v", err)
	}
	if _, err := svc.IsLocked(ctx, "cat", ""); !errors.Is(err, timer.ErrEmptyID) {
		t.Fatalf("expected timer.ErrEmptyID, got %v", err)
	}

	// GetRemainingLock
	if _, err := svc.GetRemainingLock(ctx, "", "id"); !errors.Is(err, timer.ErrInvalidCategory) {
		t.Fatalf("expected timer.ErrInvalidCategory, got %v", err)
	}
	if _, err := svc.GetRemainingLock(ctx, "cat", ""); !errors.Is(err, timer.ErrEmptyID) {
		t.Fatalf("expected timer.ErrEmptyID, got %v", err)
	}

	// ReleaseLock
	if err := svc.ReleaseLock(ctx, "", "id"); !errors.Is(err, timer.ErrInvalidCategory) {
		t.Fatalf("expected timer.ErrInvalidCategory, got %v", err)
	}
	if err := svc.ReleaseLock(ctx, "cat", ""); !errors.Is(err, timer.ErrEmptyID) {
		t.Fatalf("expected timer.ErrEmptyID, got %v", err)
	}
}

func TestMemoryTimer_GetRemainingLockExpired(t *testing.T) {
	ctx := context.Background()
	svc := timertest.NewMemoryService()
	charID := "char-mem-exp"

	if err := svc.SetLock(ctx, timer.CategorySleep, charID, -1*time.Second); err != nil {
		t.Fatalf("unexpected error setting expired lock: %v", err)
	}
	rem, err := svc.GetRemainingLock(ctx, timer.CategorySleep, charID)
	if err != nil || rem != 0 {
		t.Fatalf("expected 0 remaining for expired lock, got %v, err=%v", rem, err)
	}
}

func TestValkeyTimer_LockLifecycle(t *testing.T) {
	ctx := context.Background()
	charID := "char-valkey-123"
	expectedKey := timer.PrefixTimer + timer.CategorySleep + ":" + charID

	var lastCmd []string
	mock := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		lastCmd = cmd.Commands()
		name := cmd.Commands()[0]
		switch name {
		case "SET":
			return valkeytest.MakeOKResult()
		case "EXISTS":
			return valkeytest.MakeIntResult(1)
		case "PTTL":
			if cmd.Commands()[1] != expectedKey {
				t.Fatalf("unexpected PTTL command: %v", cmd.Commands())
			}
			return valkeytest.MakeIntResult(60000)
		case "GET":
			return valkeytest.MakeNilResult()
		case "DEL":
			return valkeytest.MakeOKResult()
		default:
			return valkeytest.MakeOKResult()
		}
	}))
	svc := timer.NewService(mock)

	// 1. SetLock with normal duration (>= 1s)
	if err := svc.SetLock(ctx, timer.CategorySleep, charID, 60*time.Second); err != nil {
		t.Fatalf("unexpected error on SetLock: %v", err)
	}
	if len(lastCmd) < 5 || lastCmd[0] != "SET" || lastCmd[1] != expectedKey || lastCmd[2] != "1" || lastCmd[3] != "EX" || lastCmd[4] != "60" {
		t.Fatalf("unexpected SET command: %v", lastCmd)
	}

	// 2. SetLock with sub-second duration (secs < 1 boundary -> secs = 1)
	if err := svc.SetLock(ctx, timer.CategorySleep, charID, 500*time.Millisecond); err != nil {
		t.Fatalf("unexpected error on SetLock boundary: %v", err)
	}
	if len(lastCmd) < 5 || lastCmd[4] != "1" {
		t.Fatalf("expected EX 1 for sub-second duration, got: %v", lastCmd)
	}

	// 3. IsLocked -> true
	locked, err := svc.IsLocked(ctx, timer.CategorySleep, charID)
	if err != nil || !locked {
		t.Fatalf("expected locked=true, got %v, err=%v", locked, err)
	}

	// 4. GetRemainingLock -> 60s
	rem, err := svc.GetRemainingLock(ctx, timer.CategorySleep, charID)
	if err != nil || rem != 60*time.Second {
		t.Fatalf("expected 60s remaining, got %v, err=%v", rem, err)
	}

	// 5. ReleaseLock
	if err := svc.ReleaseLock(ctx, timer.CategorySleep, charID); err != nil {
		t.Fatalf("unexpected error on ReleaseLock: %v", err)
	}
	if len(lastCmd) < 2 || lastCmd[0] != "DEL" || lastCmd[1] != expectedKey {
		t.Fatalf("unexpected DEL command: %v", lastCmd)
	}
}

func TestValkeyTimer_LockEdgeCases(t *testing.T) {
	ctx := context.Background()
	charID := "char-valkey-edge"

	// Test IsLocked false (EXISTS returns 0)
	mockNotLocked := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, _ valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeIntResult(0)
	}))
	svc := timer.NewService(mockNotLocked)
	locked, err := svc.IsLocked(ctx, timer.CategoryDungeonOnce, charID)
	if err != nil || locked {
		t.Fatalf("expected locked=false, got %v, err=%v", locked, err)
	}

	// Test GetRemainingLock ttl <= 0 (negative TTL: missing or expired)
	mockTTLLessThanZero := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, _ valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeIntResult(-2)
	}))
	svc = timer.NewService(mockTTLLessThanZero)
	rem, err := svc.GetRemainingLock(ctx, timer.CategoryDungeonOnce, charID)
	if err != nil || rem != 0 {
		t.Fatalf("expected rem=0 for expired/missing key, got %v, err=%v", rem, err)
	}

	// Test GetRemainingLock ttl == 0
	mockTTLZero := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		if cmd.Commands()[0] != "TTL" {
			t.Fatalf("unexpected timer command: %v", cmd.Commands())
		}
		return valkeytest.MakeIntResult(0)
	}))
	svc = timer.NewService(mockTTLZero)
	rem, err = svc.GetRemainingLock(ctx, timer.CategoryDungeonOnce, charID)
	if err != nil || rem != 0 {
		t.Fatalf("expected rem=0 for ttl=0, got %v, err=%v", rem, err)
	}
}

func TestValkeyTimer_LockErrors(t *testing.T) {
	ctx := context.Background()
	charID := "char-valkey-err"
	expectedErr := errors.New("valkey connection error")

	mockErr := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, _ valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeErrorResult(expectedErr)
	}))
	svc := timer.NewService(mockErr)

	if err := svc.SetLock(ctx, timer.CategorySleep, charID, time.Minute); !errors.Is(err, expectedErr) {
		t.Fatalf("expected SetLock to return expectedErr, got %v", err)
	}
	if _, err := svc.IsLocked(ctx, timer.CategorySleep, charID); !errors.Is(err, expectedErr) {
		t.Fatalf("expected IsLocked to return expectedErr, got %v", err)
	}
	if _, err := svc.GetRemainingLock(ctx, timer.CategorySleep, charID); !errors.Is(err, expectedErr) {
		t.Fatalf("expected GetRemainingLock to return expectedErr, got %v", err)
	}
	if err := svc.ReleaseLock(ctx, timer.CategorySleep, charID); !errors.Is(err, expectedErr) {
		t.Fatalf("expected ReleaseLock to return expectedErr, got %v", err)
	}
}

func TestTimer_ExecuteWithClaim(t *testing.T) {
	ctx := context.Background()

	t.Run("memory", func(t *testing.T) {
		svc := timertest.NewMemoryService()
		locked, err := svc.TryLockWithToken(ctx, timer.CategoryWaking, "c1", "token-abc", time.Hour)
		if err != nil || !locked {
			t.Fatalf("TryLockWithToken: %v", err)
		}

		// Valid token with action
		actionCalled := false
		valid, err := svc.ExecuteWithClaim(ctx, timer.CategoryWaking, "c1", "token-abc", func() error {
			actionCalled = true
			return nil
		})
		if err != nil || !valid || !actionCalled {
			t.Errorf("expected valid=true and actionCalled=true, got valid=%v actionCalled=%v (err=%v)", valid, actionCalled, err)
		}

		// Valid token with nil action (verification only)
		valid, err = svc.ExecuteWithClaim(ctx, timer.CategoryWaking, "c1", "token-abc", nil)
		if err != nil || !valid {
			t.Errorf("expected valid=true for nil action, got %v (err=%v)", valid, err)
		}

		// Wrong token
		actionCalled = false
		valid, err = svc.ExecuteWithClaim(ctx, timer.CategoryWaking, "c1", "wrong-token", func() error {
			actionCalled = true
			return nil
		})
		if err != nil || valid || actionCalled {
			t.Errorf("expected valid=false for wrong token, got %v (err=%v)", valid, err)
		}

		// Non-existent target
		actionCalled = false
		valid, err = svc.ExecuteWithClaim(ctx, timer.CategoryWaking, "c2", "token-abc", func() error {
			actionCalled = true
			return nil
		})
		if err != nil || valid || actionCalled {
			t.Errorf("expected valid=false for non-existent target, got %v (err=%v)", valid, err)
		}
	})

	t.Run("valkey_mock", func(t *testing.T) {
		mock := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
			cs := cmd.Commands()
			if len(cs) >= 2 && cs[0] == "GET" && cs[1] == "party2:timer:waking:c1" {
				return valkeytest.MakeStringResult("token-xyz")
			}
			return valkeytest.MakeNilResult()
		}))
		svc := timer.NewService(mock)

		actionCalled := false
		valid, err := svc.ExecuteWithClaim(ctx, timer.CategoryWaking, "c1", "token-xyz", func() error {
			actionCalled = true
			return nil
		})
		if err != nil || !valid || !actionCalled {
			t.Errorf("expected valid=true and actionCalled=true, got %v (err=%v)", valid, err)
		}

		actionCalled = false
		valid, err = svc.ExecuteWithClaim(ctx, timer.CategoryWaking, "c1", "wrong", func() error {
			actionCalled = true
			return nil
		})
		if err != nil || valid || actionCalled {
			t.Errorf("expected valid=false, got %v (err=%v)", valid, err)
		}
	})
}
