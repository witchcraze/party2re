package runhost

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/id"
)

// ErrNameTaken rejects a creation under the name of a live quest of any kind.
var ErrNameTaken = errors.New("quest name already in use")

const (
	// shortcut: a creation slower than this can race another of its name; renew the lock if one ever is.
	questNameLockTTL   = 10 * time.Second
	questNameLockWait  = 5 * time.Second
	questNameLockRetry = 10 * time.Millisecond
)

// NameLocks is the token lock that serializes creations under one name.
type NameLocks interface {
	TryLockWithToken(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error)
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
	token := id.New()
	for deadline := time.Now().Add(questNameLockWait); ; {
		locked, err := q.locks.TryLockWithToken(ctx, timer.CategoryQuestName, name, token, questNameLockTTL)
		if err != nil {
			return err
		}
		if locked {
			break
		}
		if time.Now().After(deadline) {
			return ErrNameTaken
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(questNameLockRetry):
		}
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if _, err := q.locks.ReleaseLockWithToken(releaseCtx, timer.CategoryQuestName, name, token); err != nil {
			slog.WarnContext(ctx, "quest name lock release failed; it expires on its own", slog.String("error", err.Error()))
		}
	}()
	return create(ctx)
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
