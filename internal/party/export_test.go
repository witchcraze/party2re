package party

import (
	"context"
	"time"
)

// WithClock overrides the clock used for lobby timeout and action wait deadlines in tests.
func WithClock(clock func() time.Time) Option {
	return func(s *Service) {
		s.clock = clock
	}
}

// WithRNG sets a custom random number generator function for tests.
func WithRNG(rng func(n int) int) Option {
	return func(s *Service) {
		s.rng = rng
	}
}

// WithLobbyKeyPrefix overrides the default lobby key prefix in tests.
func WithLobbyKeyPrefix(prefix string) ValkeyRepositoryOption {
	return func(r *repositoryConfig) {
		if prefix != "" {
			r.lobbyPrefix = prefix
		}
	}
}

// WithCharacterKeyPrefix overrides the default character-party index key prefix in tests.
func WithCharacterKeyPrefix(prefix string) ValkeyRepositoryOption {
	return func(r *repositoryConfig) {
		if prefix != "" {
			r.charPrefix = prefix
		}
	}
}

// WithLobbiesIndexKey overrides the default lobbies index key in tests.
func WithLobbiesIndexKey(key string) ValkeyRepositoryOption {
	return func(r *repositoryConfig) {
		if key != "" {
			r.lobbiesIndexKey = key
		}
	}
}

// WithLobbyTTL overrides the default lobby TTL in tests.
func WithLobbyTTL(d time.Duration) ValkeyRepositoryOption {
	return func(r *repositoryConfig) {
		if d > 0 {
			r.lobbyTTL = d
		}
	}
}

// MutateLobbyForTest invokes the embedded lobby Lua script and Go error mapping directly for tests.
func (r *ValkeyRepository) MutateLobbyForTest(ctx context.Context, op, id, value string, now time.Time) error {
	return mapLuaError(r.mutateLobby(ctx, op, id, value, now).Error())
}
