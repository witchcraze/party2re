package casinotest

import (
	"context"
	"errors"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// WithStubs sets the dependencies a test does not exercise. Rooms and departures
// live in memory, and coin exchanges, prizes and character writes fail until the
// test supplies their repository. Options passed after it replace them.
func WithStubs() casino.Option {
	rooms, departures, sleep := NewMemoryRoomRepository(), NewMemoryDepartureRepository(), timertest.NewMemoryService()
	return func(s *casino.Service) {
		casino.WithTransactionProvider(txtest.Passthrough{})(s)
		casino.WithEconomy(txtest.UnusedRunner{})(s)
		casino.WithRoomRepository(rooms)(s)
		casino.WithDepartureRepository(departures)(s)
		casino.WithDepotRepository(depots{})(s)
		casino.WithCharacterRepository(Nameless{})(s)
		casino.WithBlessingProvider(stub{})(s)
		casino.WithFullnessResetter(stub{})(s)
		casino.WithActionWait(runhosttest.Idle{})(s)
		casino.WithActivityReader(runhosttest.Idle{})(s)
		casino.WithKickLog(runhosttest.Idle{}.PublishKick)(s)
		casino.WithIdleRoomSleep(sleep)(s)
		s.SetMutationCheck(func(context.Context, string) error { return nil })
	}
}

var errUnused = errors.New("unexpected write on casinotest stubs")

// Nameless finds every character, without a name.
type Nameless struct{}

func (Nameless) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id}, nil
}
func (Nameless) FindByIDForUpdate(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id}, nil
}
func (Nameless) Update(context.Context, corecharacter.Character) error { return errUnused }

type depots struct{}

func (depots) FindByCharacterID(context.Context, string) (depot.Depot, error) {
	return depot.Depot{}, errUnused
}
func (depots) FindByCharacterIDForUpdate(context.Context, string) (depot.Depot, error) {
	return depot.Depot{}, errUnused
}
func (depots) Save(context.Context, depot.Depot) error { return errUnused }

type stub struct{}

func (stub) HasCasinoBlessing(context.Context, string) (bool, error) { return false, nil }
func (stub) ResetFullness(context.Context, string) error             { return nil }
