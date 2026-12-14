package ratelimit_test

import (
	"context"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/ratelimit"
	"github.com/witchcraze/party2re/internal/testutil"
)

func TestValkeyLimiter_Integration(t *testing.T) {
	client := testutil.OpenValkey(t)

	lim := ratelimit.NewValkeyLimiter(client, ratelimit.WithKeyPrefix("test:ratelimit:"))
	ctx := context.Background()
	testKey := "test-ip-1"
	cleanupKey := "test:ratelimit:" + testKey
	defer func() {
		if err := client.Do(ctx, client.B().Del().Key(cleanupKey).Build()).Error(); err != nil {
			t.Errorf("cleanup DEL %s: %v", cleanupKey, err)
		}
	}()

	// 1. Initial hit
	res, err := lim.Allow(ctx, testKey, 3, 2*time.Second)
	if err != nil {
		t.Fatalf("Allow failed: %v", err)
	}
	if !res.Allowed || res.Remaining != 2 {
		t.Errorf("expected allowed remaining 2, got %+v", res)
	}

	// 2. Hit 2 and 3
	_, _ = lim.Allow(ctx, testKey, 3, 2*time.Second)
	res, _ = lim.Allow(ctx, testKey, 3, 2*time.Second)
	if !res.Allowed || res.Remaining != 0 {
		t.Errorf("expected allowed remaining 0, got %+v", res)
	}

	// 3. Hit 4 (Blocked)
	res, err = lim.Allow(ctx, testKey, 3, 2*time.Second)
	if err != nil {
		t.Fatalf("Allow error: %v", err)
	}
	if res.Allowed || res.Remaining != 0 || res.ResetAfter <= 0 {
		t.Errorf("expected blocked with positive resetAfter, got %+v", res)
	}
}
