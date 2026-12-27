package timer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/id"
)

const (
	// HeldLockTTL is how long a crashed holder's lock remains; a living holder renews it.
	HeldLockTTL = 10 * time.Second
	// HeldLockWait bounds the wait for a held lock when the caller's context has no deadline.
	HeldLockWait  = 5 * time.Second
	heldLockRetry = 10 * time.Millisecond
)

// ErrLockLost reports that HoldLock could not keep its lock until the work was done.
var ErrLockLost = errors.New("lock lost while held")

// TokenLock is one lock that only the holder of its token renews and releases.
type TokenLock struct {
	Take, Renew func(ctx context.Context, token string, ttl time.Duration) (bool, error)
	Release     func(ctx context.Context, token string) (bool, error)
}

// KeyLock is the TokenLock stored at key.
func KeyLock(client valkey.Client, key string) TokenLock {
	return TokenLock{
		Take: func(ctx context.Context, token string, ttl time.Duration) (bool, error) {
			return takeKey(ctx, client, key, token, ttl)
		},
		Renew: func(ctx context.Context, token string, ttl time.Duration) (bool, error) {
			return renewKey(ctx, client, key, token, ttl)
		},
		Release: func(ctx context.Context, token string) (bool, error) {
			return releaseKey(ctx, client, key, token)
		},
	}
}

// HoldLock runs fn while holding lock and passes it the token. It waits for a held lock until the
// caller's deadline, or not at all if try is set, and then returns busy. While fn runs it renews the
// lock; if it cannot, it cancels fn's context, so fn's later writes fail instead of overwriting the
// next holder's.
func HoldLock(ctx context.Context, lock TokenLock, try bool, busy error, fn func(ctx context.Context, token string) error) error {
	return holdLock(ctx, lock, HeldLockTTL, try, busy, fn)
}

func holdLock(ctx context.Context, lock TokenLock, ttl time.Duration, try bool, busy error, fn func(ctx context.Context, token string) error) (err error) {
	token := id.New()
	expires, err := takeLock(ctx, lock, token, ttl, try, busy)
	if err != nil {
		return err
	}
	heldCtx, lose := context.WithCancelCause(ctx)
	keepCtx, stop := context.WithCancel(context.WithoutCancel(ctx))
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		keepLock(keepCtx, lock, token, ttl, expires, lose)
	}()
	defer func() {
		stop()
		<-stopped
		if err != nil && errors.Is(context.Cause(heldCtx), ErrLockLost) {
			err = fmt.Errorf("%w: %w", ErrLockLost, err)
		}
		lose(nil)
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_, _ = lock.Release(releaseCtx, token) //lint:ignore error-swallow an unreleased lock expires by itself
	}()
	return fn(heldCtx, token)
}

// takeLock returns when the taken lock expires unless renewed.
func takeLock(ctx context.Context, lock TokenLock, token string, ttl time.Duration, try bool, busy error) (time.Time, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(HeldLockWait)
	}
	for {
		if err := ctx.Err(); err != nil {
			return time.Time{}, err
		}
		started := time.Now()
		taken, err := lock.Take(ctx, token, ttl)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return time.Time{}, ctxErr
			}
			return time.Time{}, err
		}
		if taken {
			return started.Add(ttl), nil
		}
		if try || !time.Now().Before(deadline) {
			return time.Time{}, busy
		}
		select {
		case <-ctx.Done():
			return time.Time{}, ctx.Err()
		case <-time.After(heldLockRetry):
		}
	}
}

// keepLock renews the lock until ctx ends, and calls lose no later than its expiry if it cannot.
func keepLock(ctx context.Context, lock TokenLock, token string, ttl time.Duration, expires time.Time, lose context.CancelCauseFunc) {
	ticker := time.NewTicker(ttl / 3)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		started := time.Now()
		renewCtx, cancel := context.WithDeadline(ctx, expires)
		renewed, err := lock.Renew(renewCtx, token, ttl)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil || !renewed {
			lose(ErrLockLost)
			return
		}
		expires = started.Add(ttl)
	}
}
