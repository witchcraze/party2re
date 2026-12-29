// Package partytest supplies party lobby dependencies a test does not exercise.
package partytest

import (
	"context"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// WithStubs sets every required option and hook but the transaction provider. Options
// passed after it replace them. The idle sweep and the Challenge and Dungeon
// stages panic when called, so a test that reaches them must set them.
func WithStubs(chars party.CharacterRepository) party.Option {
	return func(s *party.Service) {
		party.WithLifetimeActorBuilder(battletest.CharacterRows{Characters: chars})(s)
		party.WithOnceQuota(timer.NewOnceQuota(timertest.NewMemoryService()))(s)
		party.WithIdleSweep(struct{ party.LobbyTimeoutRepository }{}, struct{ party.SleepTimer }{})(s)
		party.WithActivityReader(runhosttest.Idle{})(s)
		party.WithChallengeStages(struct{ party.ChallengeStages }{})(s)
		party.WithDungeonStages(struct{ party.DungeonStages }{})(s)
		party.WithActionWait(runhosttest.Idle{})(s)
		party.WithKickLog(runhosttest.Idle{}.PublishKick)(s)
		party.WithLeaveLog(runhosttest.Idle{}.PublishLeave)(s)
		party.WithQuestNames(runhosttest.QuestNames())(s)
		s.SetMemberActivityCheck(func(context.Context, string) error { return nil })
		s.SetLobbyBoundaries(map[string]party.LobbyBoundary{"": waiting{}, party.KindChallenge: waiting{}, party.KindDungeon: waiting{}})
		s.SetLobbyDisposeHook(func(context.Context, string) error { return nil })
		s.SetLobbyReplayCopier(noReplay{})
		s.SetTavernExitSettler(noTavern{})
	}
}

// waiting is the start boundary of lobbies that never start.
type waiting struct{}

func (waiting) WithWaitingLobby(ctx context.Context, _ string, fn func(context.Context) error) error {
	return fn(ctx)
}

func (waiting) CheckWaitingLobby(context.Context, string) error { return nil }

// noReplay finds no staged Replay scenes.
type noReplay struct{}

func (noReplay) PrepareLobbyExitCopy(context.Context, string) (func(context.Context, string) (string, error), error) {
	return nil, nil
}

func (noReplay) Publish(context.Context, string) error { return nil }

// noTavern has no fullness to reset and no standing delivery.
type noTavern struct{}

func (noTavern) ResetFullness(context.Context, string) error { return nil }

func (noTavern) SettleDelivery(context.Context, string) (*party.DeliveryOutcome, error) {
	return nil, nil
}
