package timer

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// fakeLock is a lock in the bubble's time, whose renewals a test can break.
type fakeLock struct {
	mu       sync.Mutex
	token    string
	expires  time.Time
	renewErr error
}

func (f *fakeLock) lock() TokenLock {
	held := func() bool { return f.token != "" && time.Now().Before(f.expires) }
	return TokenLock{
		Take: func(_ context.Context, token string, ttl time.Duration) (bool, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if held() {
				return false, nil
			}
			f.token, f.expires = token, time.Now().Add(ttl)
			return true, nil
		},
		Renew: func(_ context.Context, token string, ttl time.Duration) (bool, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.renewErr != nil {
				return false, f.renewErr
			}
			if !held() || f.token != token {
				return false, nil
			}
			f.expires = time.Now().Add(ttl)
			return true, nil
		},
		Release: func(_ context.Context, token string) (bool, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.token != token {
				return false, nil
			}
			f.token = ""
			return true, nil
		},
	}
}

func (f *fakeLock) state() (token string, live bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.token, time.Now().Before(f.expires)
}

var errBusy = errors.New("busy")

func TestHoldLock_RenewsUntilDoneThenReleases(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeLock{}
		err := HoldLock(t.Context(), f.lock(), HeldLockWait, errBusy, func(ctx context.Context, token string) error {
			for range 10 {
				time.Sleep(HeldLockTTL / 2)
				if holder, live := f.state(); ctx.Err() != nil || holder != token || !live {
					t.Fatalf("lock not kept: %v", ctx.Err())
				}
			}
			return nil
		})
		if err != nil || f.token != "" {
			t.Fatalf("err = %v, still held by %q", err, f.token)
		}
	})
}

func TestHoldLock_LostLockCancelsTheWork(t *testing.T) {
	for name, lose := range map[string]func(*fakeLock){
		"taken over":     func(f *fakeLock) { f.token = "another" },
		"renewal failed": func(f *fakeLock) { f.renewErr = errors.New("valkey down") },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := &fakeLock{}
				started := time.Now()
				err := HoldLock(t.Context(), f.lock(), HeldLockWait, errBusy, func(ctx context.Context, _ string) error {
					f.mu.Lock()
					lose(f)
					f.mu.Unlock()
					<-ctx.Done()
					return ctx.Err()
				})
				if !errors.Is(err, ErrLockLost) || !errors.Is(err, context.Canceled) {
					t.Fatalf("err = %v", err)
				}
				if took := time.Since(started); took >= HeldLockTTL {
					t.Fatalf("work ran %v, past the lease", took)
				}
				if name == "taken over" && f.token != "another" {
					t.Fatal("released the next holder's lock")
				}
			})
		})
	}
}

func TestHoldLock_Waiting(t *testing.T) {
	untilDeadline := WaitUntilDeadline
	fixed := func(d time.Duration) func(context.Context) time.Duration {
		return func(context.Context) time.Duration { return d }
	}
	for name, tc := range map[string]struct {
		wait     func(context.Context) time.Duration
		deadline time.Duration // of the caller's context; 0 for none
		freeIn   time.Duration
		want     error
		took     time.Duration
	}{
		"zero wait tries once":                  {wait: fixed(0), freeIn: time.Second, want: errBusy},
		"zero wait takes a free lock":           {wait: fixed(0)},
		"busy after the wait":                   {wait: fixed(5 * time.Second), deadline: 15 * time.Second, freeIn: time.Minute, want: errBusy, took: 5 * time.Second},
		"the caller's deadline ends it earlier": {wait: fixed(5 * time.Second), deadline: 2 * time.Second, freeIn: time.Minute, want: context.DeadlineExceeded, took: 2 * time.Second},
		"until the deadline outlasts a crash":   {wait: untilDeadline, deadline: 15 * time.Second, freeIn: HeldLockTTL, took: HeldLockTTL},
		"until the deadline without one":        {wait: untilDeadline, freeIn: time.Minute, want: errBusy, took: HeldLockWait},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				if tc.deadline > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.deadline)
					defer cancel()
				}
				f := &fakeLock{token: "crashed", expires: time.Now().Add(tc.freeIn)}
				started := time.Now()
				err := HoldLock(ctx, f.lock(), tc.wait(ctx), errBusy, func(context.Context, string) error { return nil })
				if !errors.Is(err, tc.want) {
					t.Fatalf("err = %v, want %v", err, tc.want)
				}
				if took := time.Since(started); took < tc.took || took > tc.took+2*heldLockRetry {
					t.Fatalf("took %v, want %v", took, tc.took)
				}
			})
		})
	}
}
