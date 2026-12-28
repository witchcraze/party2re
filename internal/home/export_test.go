package home

import (
	"cmp"
	"context"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func WithNowFunc(fn func() time.Time) ServiceOption {
	return func(s *Service) {
		s.nowFunc = fn
	}
}

func WithRNG(rng random.Generator) ServiceOption {
	return func(s *Service) {
		s.rng = rng
	}
}

func WithJobStateRestorer(r JobStateRestorer) ServiceOption {
	return func(s *Service) {
		s.jobRestorer = r
	}
}

func WithFullnessResetter(f FullnessResetter) ServiceOption {
	return func(s *Service) {
		s.fullness = f
	}
}

func WithBlessingCleaner(b BlessingCleaner) ServiceOption {
	return func(s *Service) {
		s.chapel = b
	}
}

func WithAlchemyCompleter(a AlchemyCompleter) ServiceOption {
	return func(s *Service) {
		s.alchemy = a
	}
}

func WithCostumeResetter(c CostumeResetter) ServiceOption {
	return func(s *Service) {
		s.costume = c
	}
}

// WithWakeClaimTTL configures the safety TTL and renewal interval for Wake exclusive claims.
func WithWakeClaimTTL(ttl, renewInterval time.Duration) ServiceOption {
	return func(s *Service) {
		s.wakeClaimTTL = ttl
		s.wakeClaimRenewInterval = renewInterval
	}
}

// WithTransactionRunner sets the transaction runner for atomic operations.
func WithTransactionRunner(runner TransactionRunner) ServiceOption {
	return func(s *Service) {
		s.runner = runner
	}
}

// WithRecipeLearner configures a RecipeLearner for the Service.
func WithRecipeLearner(l RecipeLearner) ServiceOption {
	return func(s *Service) {
		s.recipeLearner = l
	}
}

// stubs answers the dependencies a test does not exercise with their empty result.
type stubs struct{}

func (stubs) FindByName(context.Context, string) (corecharacter.Character, error) {
	return corecharacter.Character{}, corecharacter.ErrNotFound
}
func (stubs) AddGuildPoints(context.Context, string, int) error             { return nil }
func (stubs) GetOnlineCount(context.Context) (int, error)                   { return 0, nil }
func (stubs) ResetFullness(context.Context, string) error                   { return nil }
func (stubs) ClearBlessing(context.Context, string) error                   { return nil }
func (stubs) CompleteOngoingSynthesis(context.Context, string) error        { return nil }
func (stubs) RestoreActiveJob(context.Context, string, string) error        { return nil }
func (stubs) ListHomePets(context.Context, string) ([]HomePet, error)       { return nil, nil }
func (stubs) SetPersonality(context.Context, string, string) error          { return nil }
func (stubs) SetLoginMessage(context.Context, string, string, string) error { return nil }
func (stubs) ResetCostumeWithClaim(context.Context, string, string, string) (bool, error) {
	return true, nil
}
func (stubs) ApplyCostume(context.Context, string, string) (func(context.Context) error, error) {
	return func(context.Context) error { return nil }, nil
}
func (stubs) LearnRecipe(context.Context, string, []string) (LearnedRecipe, error) {
	return LearnedRecipe{}, nil
}
func (stubs) SaveFutureMemorySnapshot(context.Context, corecharacter.Character) (corecharacter.FutureMemory, error) {
	return corecharacter.FutureMemory{}, nil
}

type stubPlayers struct{}

func (stubPlayers) FindByID(_ context.Context, id string) (coreplayer.Player, error) {
	return coreplayer.Player{ID: id}, nil
}

type stubCatalog struct{}

func (stubCatalog) FindByID(string) (item.Definition, error) {
	return item.Definition{}, item.ErrDefinitionNotFound
}

type stubInventory struct{}

func (stubInventory) FindByCharacterID(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.Inventory{CharacterID: id}, nil
}

type stubDepot struct{ DepotManager }

func (stubDepot) FindByCharacterID(_ context.Context, id string) (depot.Depot, error) {
	return depot.Depot{CharacterID: id}, nil
}

// updaterRunner commits character changes to the updater the test configured.
type updaterRunner struct{ CharacterUpdater }

func (r updaterRunner) ExecuteTransaction(ctx context.Context, req economy.TransactionRequest, fn economy.TransactionCallback) (*economy.TransactionResult, error) {
	c, err := r.FindByIDForUpdate(ctx, req.CharacterID)
	if err != nil {
		return nil, err
	}
	tc := &economy.TxContext{Context: ctx, Character: c}
	if err := fn(tc); err != nil {
		return nil, err
	}
	if err := r.Update(ctx, tc.Character); err != nil {
		return nil, err
	}
	return &economy.TransactionResult{Character: tc.Character}, nil
}

// mapUpdater writes the characters of a test's runner or reader.
type mapUpdater map[string]corecharacter.Character

func (m mapUpdater) FindByIDForUpdate(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := m[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m mapUpdater) Update(_ context.Context, c corecharacter.Character) error {
	m[c.ID] = c
	return nil
}

func withStubs(s *Service) {
	s.txProvider, s.timer, s.onlineCounter = txtest.Passthrough{}, timertest.NewMemoryService(), stubs{}
	s.players, s.names, s.guildPoints = stubPlayers{}, stubs{}, stubs{}
	s.invMgr, s.depotMgr, s.catalog = stubInventory{}, stubDepot{}, stubCatalog{}
	s.petReader, s.fullness, s.chapel, s.alchemy = stubs{}, stubs{}, stubs{}, stubs{}
	s.costume, s.costumeApplier, s.jobRestorer = stubs{}, stubs{}, stubs{}
	s.recipeLearner, s.futureMemory, s.personality = stubs{}, stubs{}, stubs{}
	s.sleepAdmission = func(context.Context, string) error { return nil }
}

// newHomeTestService stubs what a test leaves out. Runner and updater write the
// same characters: a test that configures one gets the other over it.
func newHomeTestService(repo Repository, reader CharacterReader, opts ...ServiceOption) (*Service, error) {
	var given Service
	for _, opt := range opts {
		opt(&given)
	}
	updater := given.charUpdater
	if updater == nil {
		switch src := cmp.Or[any](given.runner, reader).(type) {
		case *mockTransactionRunner:
			updater = mapUpdater(src.chars)
		case *mockCharRepo:
			updater = src
		case *mockCharReader:
			updater = mapUpdater(src.chars)
		default:
			updater = mapUpdater{}
		}
	}
	return NewService(repo, reader, append([]ServiceOption{withStubs, WithCharacterUpdater(updater), WithTransactionRunner(updaterRunner{updater})}, opts...)...)
}
