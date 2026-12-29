package party

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// WithStubs is partytest.WithStubs for this directory's tests: the tests in
// package party cannot import partytest, which imports it.
func WithStubs() Option {
	return func(s *Service) {
		s.lifetimeActorBuilder = battletest.CharacterRows{Characters: s.charRepo}
		s.onceQuota = timer.NewOnceQuota(timertest.NewMemoryService())
		s.idleStore = struct{ LobbyTimeoutRepository }{}
		s.sleep = struct{ SleepTimer }{}
		s.activity = runhosttest.Idle{}
		s.challengeStages = struct{ ChallengeStages }{}
		s.dungeonStages = struct{ DungeonStages }{}
		s.actionWait = runhosttest.Idle{}
		s.publishKick = runhosttest.Idle{}.PublishKick
		s.publishLeave = runhosttest.Idle{}.PublishLeave
		s.names = runhosttest.QuestNames()
		s.SetMemberActivityCheck(func(context.Context, string) error { return nil })
		s.SetLobbyBoundaries(map[string]LobbyBoundary{"": LobbyBoundaryStub{}, KindChallenge: LobbyBoundaryStub{}, KindDungeon: LobbyBoundaryStub{}})
		s.SetLobbyDisposeHook(func(context.Context, string) error { return nil })
		s.SetLobbyReplayCopier(noReplay{})
		s.SetTavernExitSettler(noTavern{})
	}
}

type noReplay struct{}

func (noReplay) PrepareLobbyExitCopy(context.Context, string) (func(context.Context, string) (string, error), error) {
	return nil, nil
}

func (noReplay) Publish(context.Context, string) error { return nil }

type noTavern struct{}

func (noTavern) ResetFullness(context.Context, string) error { return nil }

func (noTavern) SettleDelivery(context.Context, string) (*DeliveryOutcome, error) { return nil, nil }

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
