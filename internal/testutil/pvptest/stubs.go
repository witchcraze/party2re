package pvptest

import (
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
)

// WithStubs sets the exit and battle row dependencies a test does not exercise.
// Options passed after it replace them.
func WithStubs() pvp.Option {
	return func(s *pvp.Service) {
		pvp.WithParticipantBuilder(battletest.RowBuilder{})(s)
		pvp.WithPostBattleSettler(&battletest.Settler{})(s)
	}
}
