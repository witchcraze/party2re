package ratelimittest

import (
	"context"
	"sync"
	"time"

	"github.com/witchcraze/party2re/internal/ratelimit"
)

type memoryEntry struct {
	count     int64
	expiresAt time.Time
}

const (
	memorySweepThreshold = 1024
	memorySweepInterval  = time.Minute
)

// MemoryLimiter provides an in-memory thread-safe rate limiter for tests.
type MemoryLimiter struct {
	mu            sync.Mutex
	entries       map[string]memoryEntry
	nowFunc       func() time.Time
	lastSweep     time.Time
	nextSweepSize int
}

// NewMemoryLimiter creates a new in-memory rate limiter for tests.
func NewMemoryLimiter() *MemoryLimiter {
	return &MemoryLimiter{
		entries: make(map[string]memoryEntry),
		nowFunc: time.Now,
	}
}

// Allow checks if an action under key is permitted within the limit and window.
func (m *MemoryLimiter) Allow(_ context.Context, key string, limit int64, window time.Duration) (ratelimit.Result, error) {
	if limit <= 0 {
		return ratelimit.Result{}, ratelimit.ErrInvalidLimit
	}
	if window <= 0 {
		return ratelimit.Result{}, ratelimit.ErrInvalidWindow
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.nowFunc()
	if len(m.entries) >= memorySweepThreshold && (m.lastSweep.IsZero() || !now.Before(m.lastSweep.Add(memorySweepInterval)) || (m.nextSweepSize > 0 && len(m.entries) >= m.nextSweepSize)) {
		m.evictExpiredLocked(now)
	}
	entry, exists := m.entries[key]

	if !exists || now.After(entry.expiresAt) {
		m.entries[key] = memoryEntry{
			count:     1,
			expiresAt: now.Add(window),
		}
		return ratelimit.Result{
			Allowed:    true,
			Limit:      limit,
			Remaining:  limit - 1,
			ResetAfter: window,
		}, nil
	}

	if entry.count >= limit {
		resetAfter := entry.expiresAt.Sub(now)
		if resetAfter < 0 {
			resetAfter = 0
		}
		return ratelimit.Result{
			Allowed:    false,
			Limit:      limit,
			Remaining:  0,
			ResetAfter: resetAfter,
		}, nil
	}

	entry.count++
	m.entries[key] = entry

	resetAfter := entry.expiresAt.Sub(now)
	if resetAfter < 0 {
		resetAfter = 0
	}

	return ratelimit.Result{
		Allowed:    true,
		Limit:      limit,
		Remaining:  limit - entry.count,
		ResetAfter: resetAfter,
	}, nil
}

func (m *MemoryLimiter) evictExpiredLocked(now time.Time) {
	for k, entry := range m.entries {
		if now.After(entry.expiresAt) {
			delete(m.entries, k)
		}
	}
	m.lastSweep = now
	m.nextSweepSize = max(memorySweepThreshold, len(m.entries)*2)
}
