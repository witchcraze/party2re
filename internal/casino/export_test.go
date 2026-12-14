package casino

import (
	"context"
	"time"
)

var PurgeIdleRoomsAtForTest = (*Service).purgeIdleRooms

// WithTransactionRunner injects a test TransactionRunner into Service.
func WithTransactionRunner(runner TransactionRunner) Option {
	return func(s *Service) {
		s.runner = runner
	}
}

// WithReelRoller injects a deterministic slot reel roller for tests.
func WithReelRoller(roller func(bet int64) (SpinResult, error)) Option {
	return func(s *Service) {
		s.reelRoller = roller
	}
}

// WithWish5Roller injects a deterministic wish-5 roller for tests.
func WithWish5Roller(roller func() bool) Option {
	return func(s *Service) {
		s.wish5Roller = roller
	}
}

// RoomSnapshotForTest exposes the trusted command snapshot to existing game fixtures.
// Production callers can only observe rooms through the authenticated GetRoomView.
func RoomSnapshotForTest(s *Service, ctx context.Context, roomID, characterID string) (*RoomDetail, error) {
	return s.getRoomDetail(ctx, roomID, characterID)
}

// SetRoomLockObserverForTest sets a temporary hook to observe room lock wait and hold timings.
func SetRoomLockObserverForTest(observer func(waitDur, holdDur time.Duration, acquired bool, err error)) func() {
	var next *func(waitDur, holdDur time.Duration, acquired bool, err error)
	if observer != nil {
		next = &observer
	}
	prev := roomLockObserver.Swap(next)
	return func() {
		roomLockObserver.Store(prev)
	}
}
