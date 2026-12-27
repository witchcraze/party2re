package timertest

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
)

// A lock whose lease a test shortens to ShortLease is renewed before it ends, about 3.3 seconds
// after it was taken, and is gone at PastShortLease if nothing renews it.
const (
	ShortLease     = "4000" // milliseconds, for PEXPIRE
	PastShortLease = 4500 * time.Millisecond
)

// CheckLockKeptWhileHeld fails if a second holder enters while the first still works past its lease.
func CheckLockKeptWhileHeld(t *testing.T, client valkey.Client, key string, hold func(ctx context.Context, fn func(context.Context) error) error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var holding atomic.Bool
	held, first := make(chan struct{}), make(chan error, 1)
	go func() {
		first <- hold(ctx, func(ctx context.Context) error {
			holding.Store(true)
			defer holding.Store(false)
			if err := client.Do(ctx, client.B().Arbitrary("PEXPIRE", key, ShortLease).Build()).Error(); err != nil {
				return err
			}
			close(held)
			time.Sleep(PastShortLease)
			return ctx.Err()
		})
	}()
	select {
	case <-held:
	case err := <-first:
		t.Fatalf("first holder: %v", err)
	}
	for entered := false; !entered; time.Sleep(10 * time.Millisecond) {
		// A lock that does not wait refuses until the first holder is done.
		err := hold(ctx, func(context.Context) error {
			entered = true
			if holding.Load() {
				t.Error("a second holder entered while the first was still working")
			}
			return nil
		})
		if ctx.Err() != nil {
			t.Fatalf("second holder: %v", err)
		}
	}
	if err := <-first; err != nil {
		t.Fatalf("first holder: %v", err)
	}
}
