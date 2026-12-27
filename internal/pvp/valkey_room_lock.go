package pvp

import (
	"context"

	"github.com/witchcraze/party2re/internal/core/timer"
)

// DefaultRoomLockKeyPrefix is the Valkey key prefix for room-level distributed locks.
const DefaultRoomLockKeyPrefix = "party2:pvp:lock:room:"

// WithRoomLock executes fn inside an exclusive distributed room lock in Valkey Master.
// It supports reentrant calls within the same context.
func (v *ValkeyRoomRepository) WithRoomLock(ctx context.Context, roomID string, fn func(ctx context.Context) error) error {
	if roomID == "" || isRoomLocked(ctx, roomID) {
		return fn(ctx)
	}
	return timer.HoldLock(ctx, timer.KeyLock(v.client, DefaultRoomLockKeyPrefix+roomID), isTryRoomLock(ctx), ErrAcquireRoomLockTimeout, func(ctx context.Context, _ string) error {
		return fn(withRoomLockedContext(ctx, roomID))
	})
}
