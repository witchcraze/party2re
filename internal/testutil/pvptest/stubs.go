package pvptest

import (
	"context"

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
		s.SetEntryCheck(func(context.Context, string) error { return nil })
		s.SetPostExitHook(func(context.Context, string) (*pvp.DeliveryOutcome, error) { return nil, nil })
	}
}
