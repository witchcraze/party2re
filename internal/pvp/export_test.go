package pvp

import "time"

var (
	IsRoomLocked          = isRoomLocked
	IsTryRoomLock         = isTryRoomLock
	WithRoomLockedContext = withRoomLockedContext
)

// WithClock overrides the service clock for deterministic boundary testing.
func WithClock(now func() time.Time) Option {
	return func(s *Service) { s.clock = now }
}
