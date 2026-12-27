package ranking

import "time"

// WithNowFunc configures a custom clock for testing.
func WithNowFunc(fn func() time.Time) ServiceOption {
	return func(s *Service) {
		s.nowFunc = fn
	}
}
