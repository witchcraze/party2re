// Package godtest supplies god dependencies for tests.
package godtest

import (
	"context"
	"errors"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/god"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// WithStubs sets the dependencies a test does not exercise. The character is in
// no guild, and every write fails until the test supplies its repository.
// Options passed after it replace them.
func WithStubs() god.Option {
	return func(s *god.Service) {
		god.WithTransactionProvider(txtest.Passthrough{})(s)
		god.WithDepotRepository(depots{})(s)
		god.WithCasinoRepository(stub{})(s)
		god.WithLotteryRepository(stub{})(s)
		god.WithGuildRepository(stub{})(s)
		god.WithHomeMemberRepository(stub{})(s)
		god.WithHomeRepository(stub{})(s)
		god.WithCostumeApplier(stub{})(s)
		god.WithJobChanger(stub{})(s)
		god.WithMemoryRecorder(func(context.Context, string, corecharacter.MemoryKind, string) error { return nil })(s)
	}
}

var errUnused = errors.New("unexpected write on godtest stubs")

type depots struct{}

func (depots) FindByCharacterIDForUpdate(context.Context, string) (depot.Depot, error) {
	return depot.Depot{}, errUnused
}
func (depots) Save(context.Context, depot.Depot) error { return errUnused }

type stub struct{}

func (stub) AdjustCoins(context.Context, string, int64) (casino.Account, error) {
	return casino.Account{}, errUnused
}
func (stub) AddRaffleTickets(context.Context, string, int) (int, error) { return 0, errUnused }
func (stub) GetByCharacter(context.Context, string) (guild.Guild, guild.Member, error) {
	return guild.Guild{}, guild.Member{}, guild.ErrCharacterNotInGuild
}
func (stub) AddPoints(context.Context, string, int64) error { return errUnused }
func (stub) MakeGorgeous(context.Context, string) error     { return guild.ErrCharacterNotInGuild }
func (stub) AddMember(context.Context, god.HomeMember) error {
	return errUnused
}
func (stub) UpdateHomeWallpaper(context.Context, string, string) error { return errUnused }
func (stub) ApplyCostume(context.Context, string, string) (func(context.Context) error, error) {
	return nil, errUnused
}
func (stub) ApplyGrantedJobChange(context.Context, *corecharacter.Character, string) error {
	return errUnused
}
