package timer

import (
	"context"
	"errors"
	"time"
)

// ErrOnceQuotaUsed rejects a once-only stage or dungeon while the leader's quota is consumed.
var ErrOnceQuotaUsed = errors.New("character has already challenged the once-daily dungeon today")

// OnceQuotaStore is the timer lock subset required to manage CategoryDungeonOnce.
type OnceQuotaStore interface {
	IsLocked(ctx context.Context, category, targetID string) (bool, error)
	TryLockWithToken(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error)
	ReleaseLockWithToken(ctx context.Context, category, targetID, token string) (bool, error)
}

// OnceQuota owns acquisition, token-bound compensating release, and consumed
// checks for the shared CategoryDungeonOnce quota.
type OnceQuota struct {
	locks OnceQuotaStore
}

// NewOnceQuota constructs a OnceQuota backed by locks. It panics if locks is nil.
func NewOnceQuota(locks OnceQuotaStore) *OnceQuota {
	if locks == nil {
		panic("timer: once quota store is required")
	}
	return &OnceQuota{locks: locks}
}

// Used reports whether characterID's once quota is currently consumed.
func (q *OnceQuota) Used(ctx context.Context, characterID string) (bool, error) {
	return q.locks.IsLocked(ctx, CategoryDungeonOnce, characterID)
}

// Acquire claims characterID's once quota under token and returns a
// compensating release callback that deletes only that token.
func (q *OnceQuota) Acquire(ctx context.Context, characterID, token string) (func(context.Context) error, error) {
	ok, err := q.locks.TryLockWithToken(ctx, CategoryDungeonOnce, characterID, token, 0)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrOnceQuotaUsed
	}
	return func(ctx context.Context) error {
		_, err := q.locks.ReleaseLockWithToken(ctx, CategoryDungeonOnce, characterID, token)
		return err
	}, nil
}

// Reacquire releases any prior uncommitted claim bearing token before
// acquiring characterID's once quota under token.
func (q *OnceQuota) Reacquire(ctx context.Context, characterID, token string) (func(context.Context) error, error) {
	if _, err := q.locks.ReleaseLockWithToken(ctx, CategoryDungeonOnce, characterID, token); err != nil {
		return nil, err
	}
	return q.Acquire(ctx, characterID, token)
}
