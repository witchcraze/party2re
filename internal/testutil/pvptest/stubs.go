package pvptest

import (
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// WithStubs sets the exit, battle row and timing dependencies a test does not exercise.
// Options passed after it replace them.
func WithStubs() pvp.Option {
	return func(s *pvp.Service) {
		pvp.WithParticipantBuilder(battletest.RowBuilder{})(s)
		pvp.WithPostBattleSettler(&battletest.Settler{})(s)
		pvp.WithTimerService(timertest.NewMemoryService())(s)
		pvp.WithActivityReader(runhosttest.Idle{})(s)
		pvp.WithActionWait(runhosttest.Idle{})(s)
		pvp.WithKickLog(runhosttest.Idle{}.PublishKick)(s)
		pvp.WithLeaveLog(runhosttest.Idle{}.PublishLeave)(s)
		pvp.WithQuestNames(runhosttest.QuestNames())(s)
	}
}
