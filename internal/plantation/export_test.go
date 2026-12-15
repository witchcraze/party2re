package plantation

import "time"

// WithNow configures custom clock for testing.
func WithNow(now func() time.Time) Option {
	return func(s *Service) {
		s.now = now
	}
}

// WithRNG configures custom random generator for testing.
func WithRNG(rng RNG) Option {
	return func(s *Service) {
		s.rng = rng
	}
}
