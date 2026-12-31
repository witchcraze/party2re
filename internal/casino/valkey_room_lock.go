package casino

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
)

const (
	// DefaultRoomLockKeyPrefix is the Valkey key prefix for room-level distributed locks.
	DefaultRoomLockKeyPrefix = "party2:casino:lock:room:"
	// DefaultCharacterLockKeyPrefix serializes admission across independently locked rooms: take the
	// destination room first, and no other room while holding it.
	DefaultCharacterLockKeyPrefix = "party2:casino:lock:character:"
)

var errLockBusy = errors.New("failed to acquire casino lock: timeout")

// roomLockObserver is an optional test hook to measure wait and hold timings.
var roomLockObserver atomic.Pointer[func(waitDur, holdDur time.Duration, acquired bool, err error)]

// WithRoomLock executes fn inside an exclusive distributed room lock in Valkey Master.
// It supports reentrant calls within the same context.
func (v *ValkeyRoomRepository) WithRoomLock(ctx context.Context, roomID string, fn func(ctx context.Context) error) error {
	if roomID == "" {
		return fn(ctx)
	}

	if isRoomLocked(ctx, roomID) {
		return fn(ctx)
	}
	startWait := time.Now()
	var startHold time.Time
	err := v.withLockKey(ctx, DefaultRoomLockKeyPrefix+roomID, func(ctx context.Context) error {
		startHold = time.Now()
		return fn(withRoomLockedContext(ctx, roomID))
	})
	if observerPtr := roomLockObserver.Load(); observerPtr != nil {
		observer := *observerPtr
		if startHold.IsZero() {
			observer(time.Since(startWait), 0, false, err)
		} else {
			observer(startHold.Sub(startWait), time.Since(startHold), true, err)
		}
	}
	return err
}

// Room locks always precede the character admission lock; admission never locks another room.
func (v *ValkeyRoomRepository) withAdmissionLock(ctx context.Context, roomID, characterID string, fn func(context.Context) error) error {
	return v.WithRoomLock(ctx, roomID, func(ctx context.Context) error {
		return v.withLockKey(ctx, DefaultCharacterLockKeyPrefix+characterID, fn)
	})
}

func (v *ValkeyRoomRepository) withLockKey(ctx context.Context, lockKey string, fn func(context.Context) error) error {
	return timer.HoldLock(ctx, timer.KeyLock(v.client, lockKey), timer.WaitUntilDeadline(ctx), errLockBusy, func(ctx context.Context, _ string) error { return fn(ctx) })
}
