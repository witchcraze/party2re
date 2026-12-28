// Package hometest supplies Home dependencies for tests outside the home package.
package hometest

import (
	"context"
	"errors"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// WithStubs sets the dependencies and hooks a test does not exercise. Character
// writes fail until the test supplies them. Options passed after it replace them.
func WithStubs() home.ServiceOption {
	return func(s *home.Service) {
		home.WithTransactionProvider(txtest.Passthrough{})(s)
		WithCharacters(characters{})(s)
		home.WithTimer(timertest.NewMemoryService())(s)
		home.WithOnlineCounter(hooks{})(s)
		home.WithPlayerReader(players{})(s)
		home.WithCharacterNames(characters{})(s)
		home.WithGuildPoints(hooks{})(s)
		home.WithInventoryManager(inventories{})(s)
		home.WithDepotManager(depots{})(s)
		home.WithItemCatalog(catalog{})(s)
		StubHooks(s)
	}
}

// StubHooks registers the hooks production sets after construction.
func StubHooks(s *home.Service) {
	s.SetHomePetReader(hooks{})
	s.SetFullnessResetter(hooks{})
	s.SetBlessingCleaner(hooks{})
	s.SetAlchemyCompleter(hooks{})
	s.SetCostumeResetter(hooks{})
	s.SetCostumeApplier(hooks{})
	s.SetJobStateRestorer(hooks{})
	s.SetRecipeLearner(hooks{})
	s.SetFutureMemorySaver(hooks{})
	s.SetPersonalityRecorder(hooks{})
	s.SetSleepAdmissionCheck(func(context.Context, string) error { return nil })
}

// WithCharacters lets both of Home's character writers save to chars without a database.
func WithCharacters(chars home.CharacterUpdater) home.ServiceOption {
	eco, err := economy.NewService(chars, inventories{}, economy.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		panic(err)
	}
	return func(s *home.Service) {
		home.WithCharacterUpdater(chars)(s)
		home.WithEconomy(eco)(s)
	}
}

var errUnused = errors.New("unexpected character access on hometest stubs")

type characters struct{}

func (characters) FindByID(context.Context, string) (corecharacter.Character, error) {
	return corecharacter.Character{}, errUnused
}
func (characters) FindByName(context.Context, string) (corecharacter.Character, error) {
	return corecharacter.Character{}, errUnused
}
func (characters) FindByIDForUpdate(context.Context, string) (corecharacter.Character, error) {
	return corecharacter.Character{}, errUnused
}
func (characters) Update(context.Context, corecharacter.Character) error { return errUnused }

type players struct{}

func (players) FindByID(_ context.Context, id string) (coreplayer.Player, error) {
	return coreplayer.Player{ID: id}, nil
}

type inventories struct{}

func (inventories) FindByCharacterID(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.Inventory{CharacterID: id}, nil
}
func (inventories) FindByCharacterIDForUpdate(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.Inventory{CharacterID: id}, nil
}
func (inventories) Save(context.Context, coreinventory.Inventory) error { return errUnused }

type depots struct{ home.DepotManager }

func (depots) FindByCharacterID(_ context.Context, id string) (depot.Depot, error) {
	return depot.Depot{CharacterID: id}, nil
}

type catalog struct{}

func (catalog) FindByID(string) (item.Definition, error) {
	return item.Definition{}, item.ErrDefinitionNotFound
}

// hooks answers each cross-domain call with its empty result.
type hooks struct{}

func (hooks) AddGuildPoints(context.Context, string, int) error             { return nil }
func (hooks) GetOnlineCount(context.Context) (int, error)                   { return 0, nil }
func (hooks) ListHomePets(context.Context, string) ([]home.HomePet, error)  { return nil, nil }
func (hooks) ResetFullness(context.Context, string) error                   { return nil }
func (hooks) ClearBlessing(context.Context, string) error                   { return nil }
func (hooks) CompleteOngoingSynthesis(context.Context, string) error        { return nil }
func (hooks) RestoreActiveJob(context.Context, string, string) error        { return nil }
func (hooks) SetLoginMessage(context.Context, string, string, string) error { return nil }
func (hooks) SetPersonality(context.Context, string, string) error          { return nil }
func (hooks) ResetCostumeWithClaim(context.Context, string, string, string) (bool, error) {
	return true, nil
}
func (hooks) ApplyCostume(context.Context, string, string) (func(context.Context) error, error) {
	return func(context.Context) error { return nil }, nil
}
func (hooks) LearnRecipe(context.Context, string, []string) (home.LearnedRecipe, error) {
	return home.LearnedRecipe{}, nil
}
func (hooks) SaveFutureMemorySnapshot(context.Context, corecharacter.Character) (corecharacter.FutureMemory, error) {
	return corecharacter.FutureMemory{}, nil
}
