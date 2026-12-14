package timertest

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
)

// Entry represents a stored entry in MemoryService for test inspection and seeding.
type Entry struct {
	ExpiresAt time.Time
	Value     string
}

func (e Entry) active(now time.Time) bool {
	return e.Value != "" && (e.ExpiresAt.IsZero() || now.Before(e.ExpiresAt))
}

// MemoryService is a thread-safe in-memory timer.Service for tests.
type MemoryService struct {
	mu     sync.RWMutex
	memory map[string]Entry
}

// NewMemoryService creates a thread-safe in-memory timer.Service for explicitly injected tests.
func NewMemoryService() *MemoryService {
	return &MemoryService{
		memory: make(map[string]Entry),
	}
}

// Entry returns a copy of the stored entry for key, if present.
func (m *MemoryService) Entry(key string) (Entry, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	e, ok := m.memory[key]
	return e, ok
}

// SetEntry writes an entry directly for test setup.
func (m *MemoryService) SetEntry(key, value string, expiresAt time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.memory[key] = Entry{ExpiresAt: expiresAt, Value: value}
}

// EntryCount returns the number of entries currently stored.
func (m *MemoryService) EntryCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.memory)
}

func timerKey(category, targetID string) (string, error) {
	category = strings.TrimSpace(category)
	targetID = strings.TrimSpace(targetID)
	if category == "" {
		return "", timer.ErrInvalidCategory
	}
	if targetID == "" {
		return "", timer.ErrEmptyID
	}
	return timer.PrefixTimer + category + ":" + targetID, nil
}

func lockTokenKey(category, targetID, token string) (string, string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", "", timer.ErrEmptyToken
	}
	k, err := timerKey(category, targetID)
	if err != nil {
		return "", "", err
	}
	return k, token, nil
}

func deadlineKey(ctx context.Context, category, targetID string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if _, _, ok := timer.ClaimFromContext(ctx); ok {
		return "", timer.ErrInvalidAction
	}
	return timerKey(category, targetID)
}

func (m *MemoryService) hasClaimLocked(claimKey, claimToken string, now time.Time) bool {
	exp, exists := m.memory[claimKey]
	return exists && (exp.ExpiresAt.IsZero() || !now.After(exp.ExpiresAt)) && exp.Value == claimToken
}

func (m *MemoryService) SetLock(ctx context.Context, category, targetID string, duration time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	k, err := timerKey(category, targetID)
	if err != nil {
		return err
	}
	if claimCategory, claimToken, ok := timer.ClaimFromContext(ctx); ok {
		return m.setLockWithClaim(claimCategory, claimToken, k, targetID, duration)
	}

	m.mu.Lock()
	var exp time.Time
	if duration > 0 {
		exp = time.Now().Add(duration)
	}
	m.memory[k] = Entry{ExpiresAt: exp, Value: "1"}
	m.mu.Unlock()
	return nil
}

func (m *MemoryService) TryLock(ctx context.Context, category, targetID string, duration time.Duration) (bool, error) {
	return m.TryLockWithToken(ctx, category, targetID, "1", duration)
}

func (m *MemoryService) TryLockWithToken(_ context.Context, category, targetID, token string, duration time.Duration) (bool, error) {
	k, tok, err := lockTokenKey(category, targetID, token)
	if err != nil {
		return false, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if exp, exists := m.memory[k]; exists && (exp.ExpiresAt.IsZero() || time.Now().Before(exp.ExpiresAt)) {
		return false, nil
	}
	var exp time.Time
	if duration > 0 {
		exp = time.Now().Add(duration)
	}
	m.memory[k] = Entry{ExpiresAt: exp, Value: tok}
	return true, nil
}

func (m *MemoryService) RenewLock(_ context.Context, category, targetID, token string, duration time.Duration) (bool, error) {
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
	m.memory[k] = Entry{ExpiresAt: expTime, Value: tok}
	return true, nil
}

func (m *MemoryService) IsLocked(_ context.Context, category, targetID string) (bool, error) {
	k, err := timerKey(category, targetID)
	if err != nil {
		return false, err
	}
	m.mu.RLock()
	exp, exists := m.memory[k]
	m.mu.RUnlock()
	if !exists {
		return false, nil
	}
	if !exp.ExpiresAt.IsZero() && time.Now().After(exp.ExpiresAt) {
		return false, nil
	}
	return true, nil
}

func (m *MemoryService) GetRemainingLock(_ context.Context, category, targetID string) (time.Duration, error) {
	k, err := timerKey(category, targetID)
	if err != nil {
		return 0, err
	}
	m.mu.RLock()
	exp, exists := m.memory[k]
	m.mu.RUnlock()
	if !exists || exp.ExpiresAt.IsZero() {
		return 0, nil
	}
	remaining := exp.ExpiresAt.Sub(time.Now())
	if remaining <= 0 {
		return 0, nil
	}
	return remaining, nil
}

func (m *MemoryService) ReleaseLock(_ context.Context, category, targetID string) error {
	k, err := timerKey(category, targetID)
	if err != nil {
		return err
	}

	m.mu.Lock()
	delete(m.memory, k)
	m.mu.Unlock()
	return nil
}

func (m *MemoryService) ReleaseLockWithToken(_ context.Context, category, targetID, token string) (bool, error) {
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

func (m *MemoryService) setLockWithClaim(claimCategory, claimToken, key, targetID string, duration time.Duration) error {
	claimKey, token, err := lockTokenKey(claimCategory, targetID, claimToken)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if claimEntry := m.memory[claimKey]; !claimEntry.active(now) || claimEntry.Value != token {
		return timer.ErrClaimLost
	}
	var expiresAt time.Time
	if duration > 0 {
		expiresAt = now.Add(duration)
	}
	m.memory[key] = Entry{ExpiresAt: expiresAt, Value: "1"}
	return nil
}

func (m *MemoryService) ReleaseLockWithClaim(_ context.Context, category, targetID, claimCategory, claimToken string) (bool, error) {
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

func (m *MemoryService) ExecuteWithClaim(_ context.Context, category, targetID, token string, fn func() error) (bool, error) {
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

func (m *MemoryService) ExtendLockUntil(ctx context.Context, category, targetID string, until time.Time) error {
	k, err := deadlineKey(ctx, category, targetID)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	current, exists := m.memory[k]
	if until.After(time.Now()) && (!exists || (!current.ExpiresAt.IsZero() && current.ExpiresAt.Before(until))) {
		m.memory[k] = Entry{ExpiresAt: until, Value: "1"}
	}
	return nil
}

func (m *MemoryService) SetLockUntil(ctx context.Context, category, targetID string, until time.Time) error {
	k, err := deadlineKey(ctx, category, targetID)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.memory[k] = Entry{ExpiresAt: until, Value: "1"}
	return nil
}

func (m *MemoryService) ImposeLockUntil(ctx context.Context, category, targetID string, until time.Time) error {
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
	if exists && current.ExpiresAt.IsZero() {
		return nil
	}
	if exists && current.ExpiresAt.After(now) && !current.ExpiresAt.Before(until) {
		if current.Value != "1" {
			m.memory[k] = Entry{ExpiresAt: current.ExpiresAt, Value: "1"}
		}
		return nil
	}
	m.memory[k] = Entry{ExpiresAt: until, Value: "1"}
	return nil
}
