package runhost

import (
	"context"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
)

// ErrNameTaken rejects a creation under the name of a live quest of any kind.
var ErrNameTaken = errors.New("quest name already in use")

// NameLocks is the token lock that serializes creations under one name.
type NameLocks interface {
	TryLockWithToken(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error)
	RenewLock(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error)
	ReleaseLockWithToken(ctx context.Context, category, targetID, token string) (bool, error)
}

// NameReader reports whether a live quest in one store has name.
type NameReader func(ctx context.Context, name string) (bool, error)

// QuestNames keeps quest names unique across every kind (quest.cgi:572–574). A
// name is in use while its room exists, so nothing records or releases a claim.
type QuestNames struct {
	locks   NameLocks
	readers []NameReader
}

// NewQuestNames reads the stores in order: a waiting-room store must precede the
// run store its rooms are handed to, or a handoff between the reads hides the room.
func NewQuestNames(locks NameLocks, readers ...NameReader) *QuestNames {
	return &QuestNames{locks: locks, readers: readers}
}

// Hold runs create as the only creation under name; create calls CheckFree and
// must have committed or published its room when it returns.
func (q *QuestNames) Hold(ctx context.Context, name string, create func(context.Context) error) error {
	lock := timer.TokenLock{
		Take: func(ctx context.Context, token string, ttl time.Duration) (bool, error) {
			return q.locks.TryLockWithToken(ctx, timer.CategoryQuestName, name, token, ttl)
		},
		Renew: func(ctx context.Context, token string, ttl time.Duration) (bool, error) {
			return q.locks.RenewLock(ctx, timer.CategoryQuestName, name, token, ttl)
		},
		Release: func(ctx context.Context, token string) (bool, error) {
			return q.locks.ReleaseLockWithToken(ctx, timer.CategoryQuestName, name, token)
		},
	}
	return timer.HoldLock(ctx, lock, timer.HeldLockWait, ErrNameTaken, func(ctx context.Context, _ string) error { return create(ctx) })
}

// CheckFree returns ErrNameTaken while a live quest has name.
func (q *QuestNames) CheckFree(ctx context.Context, name string) error {
	for _, inUse := range q.readers {
		taken, err := inUse(ctx, name)
		if err != nil {
			return err
		}
		if taken {
			return ErrNameTaken
		}
	}
	return nil
}
