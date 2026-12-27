// Package partytest supplies party lobby dependencies a test does not exercise.
package partytest

import (
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// WithStubs sets every required option but the transaction provider. Options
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
	}
}
