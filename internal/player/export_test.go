package player

import "time"

// WithNow sets the time provider function for deterministic testing.
func WithNow(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

// WithSessionKeyPrefix overrides the default session key prefix in tests.
func WithSessionKeyPrefix(prefix string) ValkeySessionOption {
	return func(r *ValkeySessionRepository) {
		if prefix != "" {
			r.sessionPrefix = prefix
		}
	}
}

// WithPlayerSessionsKeyPrefix overrides the default player session index key prefix in tests.
func WithPlayerSessionsKeyPrefix(prefix string) ValkeySessionOption {
	return func(r *ValkeySessionRepository) {
		if prefix != "" {
			r.playerPrefix = prefix
		}
	}
}
