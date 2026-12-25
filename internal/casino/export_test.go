package casino

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/core/random"
)

var PurgeIdleRoomsAtForTest = (*Service).purgeIdleRooms

// WithTransactionRunner injects a test TransactionRunner into Service.
func WithTransactionRunner(runner TransactionRunner) Option {
	return func(s *Service) {
		s.runner = runner
	}
}

// WithRandomSource injects deterministic draws.
func WithRandomSource(rng random.Source) Option {
	return func(s *Service) { s.rng = rng }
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
