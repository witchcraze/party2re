// Package socialtest supplies the dependencies of the character, job, guild, monster,
// helper quest and collection services for tests.
//
// Each option sets what a test does not exercise: nobody is banned or belongs to a
// guild, characters hold nothing, and records, news, letters and points are dropped. Asset
// writes fail until the test supplies their repository. Options passed after it replace them.
package socialtest

import (
	"context"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/collection"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/helperquest"
	"github.com/witchcraze/party2re/internal/job"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func Character() character.Option {
	return func(s *character.Service) {
		character.WithTransactionProvider(txtest.Passthrough{})(s)
		character.WithTransactionRunner(txtest.UnusedRunner{})(s)
		character.WithGuildChecker(stub{})(s)
		character.WithFleaMarketChecker(stub{})(s)
		character.WithExileChecker(stub{})(s)
		character.WithCleanupHook(stub{})(s)
		character.WithJobDefinitionProvider(jobCatalog())(s)
		character.WithReferralDelivery(func(context.Context, string, corecharacter.Character) error { return errUnused })(s)
		character.WithMemoryRepository(stub{})(s)
		character.WithImageUnlocks(stub{})(s)
		character.WithPlayerReader(players{})(s)
		character.WithNewsPublisher(dropNews)(s)
		s.SetCostumeResetter(stub{})
	}
}

func Job() job.Option {
	return func(s *job.Service) {
		job.WithCatalog(jobCatalog())(s)
		job.WithCharacterRepository(Characters{})(s)
		job.WithInventoryRepository(inventories{})(s)
		job.WithEquipmentRepository(equipment{})(s)
		job.WithEconomy(txtest.UnusedRunner{})(s)
		job.WithFutureMemoryRepository(futureMemories{})(s)
		job.WithGuildPointAwarder(stub{})(s)
		job.WithNewsPublisher(dropNews)(s)
		job.WithMemoryRecorder(stub{}.AppendMemory)(s)
		s.SetCostumeResetter(stub{})
		s.SetJobChangeTracker(stub{})
		s.SetJobPopularityTracker(stub{})
		s.SetLegendInductor(stub{})
	}
}

func Guild() guild.ServiceOption {
	return func(s *guild.Service) {
		guild.WithTransactionProvider(txtest.Passthrough{})(s)
		guild.WithCharacterReader(Characters{})(s)
		guild.WithLetterSender(stub{})(s)
		guild.WithNewsPublisher(dropNews)(s)
		guild.WithMemoryRecorder(stub{}.AppendMemory)(s)
		s.SetMutationCheck(allow)
		s.SetFounderMover(func(context.Context, string, string) error { return nil })
	}
}

func Monster() monster.Option {
	return func(s *monster.Service) {
		monster.WithTransactionProvider(txtest.Passthrough{})(s)
		monster.WithCharacterNames(stub{})(s)
		monster.WithHomeCompanionStore(companions{})(s)
		s.SetMutationCheck(allow)
	}
}

// NewHelperQuest is a service whose depot, farm and monster lookup are stubs unless opts replace them.
func NewHelperQuest(t testing.TB, quests helperquest.QuestRepository, chars helperquest.CharacterRepository, guilds helperquest.GuildRepository, tx helperquest.TransactionProvider, opts ...helperquest.Option) *helperquest.Service {
	t.Helper()
	svc, err := helperquest.NewService(quests, chars, guilds, tx, append([]helperquest.Option{
		helperquest.WithDepotRepository(depots{}),
		helperquest.WithFarmRepository(farm{}),
		helperquest.WithMonsterLookup(func(string) (string, bool) { return "", false }),
	}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func Collection() collection.Option {
	return func(s *collection.Service) {
		items, err := item.DefaultCatalog()
		if err != nil {
			panic(err)
		}
		collection.WithItemDefinitionProvider(items)(s)
		collection.WithCharacterRepository(Characters{})(s)
		collection.WithNewsPublisher(dropNews)(s)
		collection.WithMemoryRecorder(stub{}.AppendMemory)(s)
		s.SetLegendInductor(stub{})
	}
}

var errUnused = errors.New("unexpected write on socialtest stubs")

func allow(context.Context, string) error { return nil }

func dropNews(context.Context, string, string) error { return nil }

func jobCatalog() *corejob.Catalog {
	catalog, err := corejob.InitialCatalog()
	if err != nil {
		panic(err)
	}
	return catalog
}

// Characters finds an otherwise empty character for every ID.
type Characters struct{}

func (Characters) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id}, nil
}
func (Characters) FindByIDForUpdate(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id}, nil
}
func (Characters) Update(context.Context, corecharacter.Character) error { return errUnused }

// players finds an active player for every ID.
type players struct{}

func (players) FindByID(_ context.Context, id string) (coreplayer.Player, error) {
	return coreplayer.Player{ID: id}, nil
}

// Guilds finds no member.
type Guilds struct{}

func (Guilds) FindGuildIDByCharacterID(context.Context, string) (string, error) { return "", nil }
func (Guilds) AddGuildPoints(context.Context, string, int) error                { return errUnused }

type inventories struct{}

func (inventories) FindByCharacterID(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.New(id)
}
func (inventories) FindByCharacterIDForUpdate(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.New(id)
}
func (inventories) Save(context.Context, coreinventory.Inventory) error { return errUnused }

type equipment struct{}

func (equipment) FindByCharacterID(_ context.Context, id string) (coreequipment.Equipment, error) {
	return coreequipment.New(id)
}
func (equipment) FindByCharacterIDForUpdate(_ context.Context, id string) (coreequipment.Equipment, error) {
	return coreequipment.New(id)
}
func (equipment) Save(context.Context, coreequipment.Equipment) error { return errUnused }

type futureMemories struct{}

func (futureMemories) FindByCharacterID(context.Context, string) ([]corecharacter.FutureMemory, error) {
	return nil, nil
}
func (futureMemories) Save(context.Context, corecharacter.FutureMemory) error { return errUnused }
func (futureMemories) Delete(context.Context, string, string) error           { return errUnused }

type companions struct{}

func (companions) ListHomeCompanions(context.Context, string) ([]monster.HomeCompanion, error) {
	return nil, nil
}
func (companions) FindHomeCompanionForUpdate(context.Context, string) (monster.HomeCompanion, error) {
	return monster.HomeCompanion{}, monster.ErrMonsterNotFound
}
func (companions) DeleteHomeCompanion(context.Context, string, string) error { return errUnused }

type depots struct{}

func (depots) FindByCharacterIDForUpdate(context.Context, string) (depot.Depot, error) {
	return depot.Depot{}, depot.ErrNotFound
}
func (depots) Save(context.Context, depot.Depot) error { return errUnused }

type farm struct{}

func (farm) ListRanchMonsters(context.Context, string) ([]helperquest.FarmMonster, error) {
	return nil, nil
}
func (farm) Delete(context.Context, string) error { return errUnused }

type stub struct{}

func (stub) IsInGuild(context.Context, string) (bool, error)         { return false, nil }
func (stub) HasActiveListings(context.Context, string) (bool, error) { return false, nil }
func (stub) IsInvolved(context.Context, string) (bool, error)        { return false, nil }
func (stub) CleanupCharacters(context.Context, ...string) error      { return nil }
func (stub) AppendMemory(context.Context, string, corecharacter.MemoryKind, string) error {
	return nil
}
func (stub) ListMemories(context.Context, string, int) ([]character.Memory, error) { return nil, nil }
func (stub) ImageUnlocks(context.Context, string) (character.ImageUnlocks, error) {
	return character.ImageUnlocks{}, nil
}
func (stub) FindByName(context.Context, string) (corecharacter.Character, error) {
	return corecharacter.Character{}, corecharacter.ErrNotFound
}
func (stub) ResetCostume(context.Context, string) error               { return nil }
func (stub) AddGuildPoints(context.Context, string, int) error        { return nil }
func (stub) RecordJobChange(context.Context, string, string) error    { return nil }
func (stub) RecordLegend(context.Context, string, string) error       { return nil }
func (stub) SendLetter(context.Context, string, string, string) error { return nil }
func (stub) RecordJobPopularity(context.Context, string, corecharacter.Gender, int) error {
	return nil
}
