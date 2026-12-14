package gvg

import "time"

// WithClock overrides the clock used for idle timeout checks and sleep deadlines in tests.
func WithClock(now func() time.Time) Option {
	return func(s *Service) { s.clock = now }
}
