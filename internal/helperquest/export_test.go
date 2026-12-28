package helperquest

import (
	"context"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/depot"
)

// NewTestService stubs the depot, farm and monster lookup unless opts replace them.
func NewTestService(t testing.TB, quests QuestRepository, chars CharacterRepository, guilds GuildRepository, tx TransactionProvider, opts ...Option) *Service {
	t.Helper()
	svc, err := NewService(quests, chars, guilds, tx, append([]Option{
		WithDepotRepository(stubDepots{}),
		WithFarmRepository(stubFarm{}),
		WithMonsterLookup(func(string) (string, bool) { return "", false }),
	}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

var errStubs = errors.New("unexpected write on helperquest stubs")

// NoGuilds finds no member.
type NoGuilds struct{}

func (NoGuilds) FindGuildIDByCharacterID(context.Context, string) (string, error) { return "", nil }
func (NoGuilds) AddGuildPoints(context.Context, string, int) error                { return errStubs }

type stubDepots struct{}

func (stubDepots) FindByCharacterIDForUpdate(context.Context, string) (depot.Depot, error) {
	return depot.Depot{}, depot.ErrNotFound
}
func (stubDepots) Save(context.Context, depot.Depot) error { return errStubs }

type stubFarm struct{}

func (stubFarm) ListRanchMonsters(context.Context, string) ([]FarmMonster, error) { return nil, nil }
func (stubFarm) Delete(context.Context, string) error                             { return errStubs }
