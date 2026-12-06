package timer

import (
	"context"
	"strings"
	"sync"
	"time"
)

type memTimerEntry struct {
	expiresAt time.Time
	value     string
}

func (e memTimerEntry) active(now time.Time) bool { //lint:ignore production-deadcode tracked in #3410
	return e.value != "" && (e.expiresAt.IsZero() || now.Before(e.expiresAt))
}

type memoryService struct {
	mu     sync.RWMutex
	memory map[string]memTimerEntry
}

// NewMemoryService creates a thread-safe in-memory timer.Service for explicitly injected tests.
func NewMemoryService() Service { //lint:ignore production-deadcode tracked in #3410
	return &memoryService{
		memory: make(map[string]memTimerEntry),
	}
}

func (m *memoryService) hasClaimLocked(claimKey, claimToken string, now time.Time) bool { //lint:ignore production-deadcode tracked in #3410
	exp, exists := m.memory[claimKey]
	return exists && (exp.expiresAt.IsZero() || !now.After(exp.expiresAt)) && exp.value == claimToken
}

func (m *memoryService) SetLock(ctx context.Context, category, targetID string, duration time.Duration) error { //lint:ignore production-deadcode tracked in #3410
	if err := ctx.Err(); err != nil {
		return err
	}
	k, err := timerKey(category, targetID)
	if err != nil {
		return err
	}
	if claim, ok := ctx.Value(claimContextKey{}).(claimSpec); ok {
		return m.setLockWithClaim(claim, k, targetID, duration, time.Time{})
	}

	m.mu.Lock()
	var exp time.Time
	if duration > 0 {
		exp = time.Now().Add(duration)
	}
	m.memory[k] = memTimerEntry{expiresAt: exp, value: "1"}
	m.mu.Unlock()
	return nil
}

func (m *memoryService) TryLock(ctx context.Context, category, targetID string, duration time.Duration) (bool, error) { //lint:ignore production-deadcode tracked in #3410
	return m.TryLockWithToken(ctx, category, targetID, "1", duration)
}

func (m *memoryService) TryLockWithToken(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error) { //lint:ignore production-deadcode tracked in #3410
	k, tok, err := lockTokenKey(category, targetID, token)
	if err != nil {
		return false, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if exp, exists := m.memory[k]; exists && (exp.expiresAt.IsZero() || time.Now().Before(exp.expiresAt)) {
		return false, nil
	}
	var exp time.Time
	if duration > 0 {
		exp = time.Now().Add(duration)
	}
	m.memory[k] = memTimerEntry{expiresAt: exp, value: tok}
	return true, nil
}

func (m *memoryService) RenewLock(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error) { //lint:ignore production-deadcode tracked in #3410
	k, tok, err := lockTokenKey(category, targetID, token)
	if err != nil {
		return false, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasClaimLocked(k, tok, time.Now()) {
		return false, nil
	}
	var expTime time.Time
	if duration > 0 {
		expTime = time.Now().Add(duration)
	}
	m.memory[k] = memTimerEntry{expiresAt: expTime, value: tok}
	return true, nil
}

func (m *memoryService) IsLocked(_ context.Context, category, targetID string) (bool, error) { //lint:ignore production-deadcode tracked in #3410
	k, err := timerKey(category, targetID)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(category) == CategorySleep {
		_, locked := m.sleepLockState(k, targetID)
		return locked, nil
	}

	m.mu.RLock()
	exp, exists := m.memory[k]
	m.mu.RUnlock()
	if !exists {
		return false, nil
	}
	if !exp.expiresAt.IsZero() && time.Now().After(exp.expiresAt) {
		return false, nil
	}
	return true, nil
}

func (m *memoryService) GetRemainingLock(_ context.Context, category, targetID string) (time.Duration, error) { //lint:ignore production-deadcode tracked in #3410
	k, err := timerKey(category, targetID)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(category) == CategorySleep {
		remaining, _ := m.sleepLockState(k, targetID)
		return remaining, nil
	}

	m.mu.RLock()
	exp, exists := m.memory[k]
	m.mu.RUnlock()
	if !exists || exp.expiresAt.IsZero() {
		return 0, nil
	}
	remaining := exp.expiresAt.Sub(time.Now())
	if remaining <= 0 {
		return 0, nil
	}
	return remaining, nil
}

func (m *memoryService) ReleaseLock(_ context.Context, category, targetID string) error { //lint:ignore production-deadcode tracked in #3410
	k, err := timerKey(category, targetID)
	if err != nil {
		return err
	}

	m.mu.Lock()
	delete(m.memory, k)
	m.mu.Unlock()
	return nil
}

func (m *memoryService) ReleaseLockWithToken(_ context.Context, category, targetID, token string) (bool, error) { //lint:ignore production-deadcode tracked in #3410
	k, tok, err := lockTokenKey(category, targetID, token)
	if err != nil {
		return false, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasClaimLocked(k, tok, time.Now()) {
		return false, nil
	}
	delete(m.memory, k)
	return true, nil
}

func (m *memoryService) setLockWithClaim(claim claimSpec, key, targetID string, duration time.Duration, until time.Time) error { //lint:ignore production-deadcode tracked in #3410
	claimKey, token, err := lockTokenKey(claim.category, targetID, claim.token)
	if err != nil {
		return err
	}
	value := deadlineValue(until)

	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if claimEntry := m.memory[claimKey]; !claimEntry.active(now) || claimEntry.value != token {
		return ErrClaimLost
	}
	if current := m.memory[key]; !until.IsZero() && current.active(now) && wakeDeadline(current.value).After(until) {
		return nil
	}
	var expiresAt time.Time
	if duration > 0 {
		expiresAt = now.Add(duration)
	}
	m.memory[key] = memTimerEntry{expiresAt: expiresAt, value: value}
	return nil
}

func (m *memoryService) ReleaseLockWithClaim(_ context.Context, category, targetID, claimCategory, claimToken string) (bool, error) { //lint:ignore production-deadcode tracked in #3410
	claimK, tok, err := lockTokenKey(claimCategory, targetID, claimToken)
	if err != nil {
		return false, err
	}
	targetK, err := timerKey(category, targetID)
	if err != nil {
		return false, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasClaimLocked(claimK, tok, time.Now()) {
		return false, nil
	}
	delete(m.memory, targetK)
	return true, nil
}

func (m *memoryService) ExecuteWithClaim(_ context.Context, category, targetID, token string, fn func() error) (bool, error) { //lint:ignore production-deadcode tracked in #3410
	k, tok, err := lockTokenKey(category, targetID, token)
	if err != nil {
		return false, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasClaimLocked(k, tok, time.Now()) {
		return false, nil
	}
	if fn != nil {
		if err := fn(); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (m *memoryService) SetWakeDeadline(ctx context.Context, targetID string, until time.Time) error { //lint:ignore production-deadcode tracked in #3410
	claim, key, active, err := wakeDeadlineTarget(ctx, targetID, until)
	if err != nil || !active {
		return err
	}
	return m.setLockWithClaim(claim, key, targetID, 365*24*time.Hour, until)
}

func (m *memoryService) ExtendLockUntil(ctx context.Context, category, targetID string, until time.Time) error { //lint:ignore production-deadcode tracked in #3410
	k, err := deadlineKey(ctx, category, targetID)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	current, exists := m.memory[k]
	if until.After(time.Now()) && (!exists || (!current.expiresAt.IsZero() && current.expiresAt.Before(until))) {
		m.memory[k] = memTimerEntry{expiresAt: until, value: "1"}
	}
	return nil
}

func (m *memoryService) SetLockUntil(ctx context.Context, category, targetID string, until time.Time) error { //lint:ignore production-deadcode tracked in #3410
	k, err := deadlineKey(ctx, category, targetID)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.memory[k] = memTimerEntry{expiresAt: until, value: "1"}
	return nil
}

func (m *memoryService) ImposeLockUntil(ctx context.Context, category, targetID string, until time.Time) error { //lint:ignore production-deadcode tracked in #3410
	k, err := deadlineKey(ctx, category, targetID)
	if err != nil {
		return err
	}
	now := time.Now()
	if !until.After(now) {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	current, exists := m.memory[k]
	if exists && current.expiresAt.IsZero() {
		return nil
	}
	if exists && current.expiresAt.After(now) && !current.expiresAt.Before(until) {
		if current.value != "1" {
			m.memory[k] = memTimerEntry{expiresAt: current.expiresAt, value: "1"}
		}
		return nil
	}
	m.memory[k] = memTimerEntry{expiresAt: until, value: "1"}
	return nil
}

func (m *memoryService) ConsumeDailyQuota(_ context.Context, action, targetID string, now time.Time) (bool, error) { //lint:ignore production-deadcode tracked in #3124
	k, err := dailyKey(action, targetID)
	if err != nil {
		return false, err
	}
	nextMidnight := NextMidnightJST(now)

	m.mu.Lock()
	defer m.mu.Unlock()
	exp, exists := m.memory[k]
	if exists && now.Before(exp.expiresAt) {
		return false, nil
	}
	m.memory[k] = memTimerEntry{expiresAt: nextMidnight, value: "1"}
	return true, nil
}

func (m *memoryService) HasUsedDailyQuota(_ context.Context, action, targetID string) (bool, error) { //lint:ignore production-deadcode tracked in #3124
	k, err := dailyKey(action, targetID)
	if err != nil {
		return false, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	exp, exists := m.memory[k]
	if !exists || time.Now().After(exp.expiresAt) {
		return false, nil
	}
	return true, nil
}

func (m *memoryService) ResetDailyQuota(_ context.Context, action, targetID string) error { //lint:ignore production-deadcode tracked in #3124
	k, err := dailyKey(action, targetID)
	if err != nil {
		return err
	}

	m.mu.Lock()
	delete(m.memory, k)
	m.mu.Unlock()
	return nil
}

func (m *memoryService) ResetDailyQuotaWithClaim(_ context.Context, action, targetID, claimCategory, claimToken string) (bool, error) { //lint:ignore production-deadcode tracked in #3124
	claimK, tok, err := lockTokenKey(claimCategory, targetID, claimToken)
	if err != nil {
		return false, err
	}
	quotaK, err := dailyKey(action, targetID)
	if err != nil {
		return false, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasClaimLocked(claimK, tok, time.Now()) {
		return false, nil
	}
	delete(m.memory, quotaK)
	return true, nil
}

func (m *memoryService) ResetDungeonOnceWithClaim(_ context.Context, targetID, claimCategory, claimToken string) (bool, error) { //lint:ignore production-deadcode tracked in #3410
	claimK, tok, err := lockTokenKey(claimCategory, targetID, claimToken)
	if err != nil {
		return false, err
	}
	lockK, err := timerKey(CategoryDungeonOnce, targetID)
	if err != nil {
		return false, err
	}
	quotaK, err := dailyKey("dungeon_once", targetID)
	if err != nil {
		return false, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasClaimLocked(claimK, tok, time.Now()) {
		return false, nil
	}
	delete(m.memory, lockK)
	delete(m.memory, quotaK)
	return true, nil
}

func (m *memoryService) sleepLockState(sleepKey, targetID string) (time.Duration, bool) { //lint:ignore production-deadcode tracked in #3410
	asleepKey := PrefixTimer + CategoryAsleep + ":" + strings.TrimSpace(targetID)

	m.mu.RLock()
	defer m.mu.RUnlock()
	now := time.Now()
	sleep, asleep := m.memory[sleepKey], m.memory[asleepKey]
	remaining := max(0, sleep.expiresAt.Sub(now))
	if asleep.active(now) {
		remaining = max(remaining, wakeDeadline(asleep.value).Sub(now))
	}
	return remaining, sleep.active(now) || remaining > 0
}
