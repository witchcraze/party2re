package player

import (
	"context"
	"errors"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

// WithStubs answers the dependencies a test does not exercise: players own no
// character and no API token. Creating either fails until the test supplies it.
func WithStubs(s *Service) {
	s.apiTokens, s.characters, s.guildCleaner = stubTokens{}, stubCharacters{}, stubCharacters{}
	s.leavePlace = func(context.Context, string) error { return nil }
	s.clearState = func(context.Context, string) error { return nil }
}

var errStubs = errors.New("unexpected write on player stubs")

type stubCharacters struct{}

func (stubCharacters) CreateWithOptions(context.Context, string, string, corecharacter.CreationOptions) (corecharacter.Character, error) {
	return corecharacter.Character{}, errStubs
}
func (stubCharacters) GetForPlayer(context.Context, string) (corecharacter.Character, error) {
	return corecharacter.Character{}, corecharacter.ErrNotFound
}
func (stubCharacters) DeleteByPlayerID(context.Context, string, func(context.Context, string) error) (string, error) {
	return "", nil
}
func (stubCharacters) RemoveFromGuilds(context.Context, ...string) error { return nil }

type stubTokens struct{}

func (stubTokens) Save(context.Context, coreplayer.APIToken) error { return errStubs }
func (stubTokens) FindByTokenHash(context.Context, string) (coreplayer.APIToken, error) {
	return coreplayer.APIToken{}, coreplayer.ErrAPITokenNotFound
}
func (stubTokens) FindByPlayerID(context.Context, string) (coreplayer.APIToken, error) {
	return coreplayer.APIToken{}, coreplayer.ErrAPITokenNotFound
}
func (stubTokens) TouchLastUsed(context.Context, string, time.Time) error { return errStubs }
func (stubTokens) DeleteByPlayerID(context.Context, string) error         { return nil }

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
