package pvp_test

import (
	"context"
	"sync"

	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
)

// memoryRoomRepository extends pvptest.MemoryRoomRepository with package-internal try-lock
// support so SweepInactiveRooms contention tests run without exporting tryRoomLockContextKey.
type memoryRoomRepository struct {
	*pvptest.MemoryRoomRepository
	roomLocks map[string]*sync.Mutex
	lockMu    sync.Mutex
}

func newMemoryRoomRepository() *memoryRoomRepository {
	return &memoryRoomRepository{
		MemoryRoomRepository: pvptest.NewMemoryRoomRepository(),
		roomLocks:            make(map[string]*sync.Mutex),
	}
}

func (m *memoryRoomRepository) WithRoomLock(ctx context.Context, roomID string, fn func(ctx context.Context) error) error {
	if roomID == "" {
		return fn(ctx)
	}

	if pvp.IsRoomLocked(ctx, roomID) {
		return fn(ctx)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	m.lockMu.Lock()
	l, ok := m.roomLocks[roomID]
	if !ok {
		l = &sync.Mutex{}
		m.roomLocks[roomID] = l
	}
	m.lockMu.Unlock()

	if pvp.IsTryRoomLock(ctx) {
		if !l.TryLock() {
			return pvp.ErrAcquireRoomLockTimeout
		}
	} else {
		l.Lock()
	}
	defer l.Unlock()

	lockedCtx := pvp.WithRoomLockedContext(ctx, roomID)
	return fn(lockedCtx)
}
