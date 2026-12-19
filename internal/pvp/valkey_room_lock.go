package pvp

import (
	"context"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/id"
)

const (
	// DefaultRoomLockKeyPrefix is the Valkey key prefix for room-level distributed locks.
	DefaultRoomLockKeyPrefix = "party2:pvp:lock:room:"
	// DefaultRoomLockTTL is the distributed lock expiration safety TTL.
	DefaultRoomLockTTL = 10 * time.Second
	// DefaultRoomLockRetryWait is the backoff sleep between failed lock attempts.
	DefaultRoomLockRetryWait = 10 * time.Millisecond
	// DefaultRoomLockTimeout is the fallback wait to acquire a room lock when the caller context has no deadline.
	DefaultRoomLockTimeout = 5 * time.Second
)

// WithRoomLock executes fn inside an exclusive distributed room lock in Valkey Master.
// It supports reentrant calls within the same context.
func (v *ValkeyRoomRepository) WithRoomLock(ctx context.Context, roomID string, fn func(ctx context.Context) error) error {
	if roomID == "" {
		return fn(ctx)
	}

	if isRoomLocked(ctx, roomID) {
		return fn(ctx)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	token := id.New()
	lockKey := DefaultRoomLockKeyPrefix + roomID
	lockTTL := int64(DefaultRoomLockTTL.Seconds())
	if lockTTL < 1 {
		lockTTL = 1
	}

	tryAcquire := func() (bool, error) {
		cmd := v.client.B().Set().Key(lockKey).Value(token).Nx().ExSeconds(lockTTL).Build()
		res := v.client.Do(ctx, cmd)
		if res.Error() == nil {
			return true, nil
		}
		if !valkey.IsValkeyNil(res.Error()) {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			return false, res.Error()
		}
		return false, nil
	}

	acquired := false
	if isTryRoomLock(ctx) {
		var err error
		acquired, err = tryAcquire()
		if err != nil {
			return err
		}
	} else {
		deadline, ok := ctx.Deadline()
		if !ok {
			deadline = time.Now().Add(DefaultRoomLockTimeout)
		}

		for time.Now().Before(deadline) {
			var err error
			acquired, err = tryAcquire()
			if err != nil {
				return err
			}
			if acquired {
				break
			}

			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(DefaultRoomLockRetryWait):
			}
		}
	}

	if !acquired {
		return ErrAcquireRoomLockTimeout
	}

	defer func() {
		relCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = v.client.Do(relCtx, v.client.B().Delifeq().Key(lockKey).Value(token).Build())
	}()

	lockedCtx := withRoomLockedContext(ctx, roomID)
	return fn(lockedCtx)
}
