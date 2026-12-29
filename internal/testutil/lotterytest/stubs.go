// Package lotterytest supplies lottery dependencies for tests.
package lotterytest

import (
	"context"
	"errors"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// WithStubs sets the dependencies a test does not exercise. Every character
// exists with an empty inventory and Depot, and saves are dropped. Options
// passed after it replace them.
func WithStubs() lottery.Option {
	return func(s *lottery.Service) {
		catalog, err := coreitem.DefaultCatalog()
		if err != nil {
			panic(err)
		}
		lottery.WithTransactionProvider(txtest.Passthrough{})(s)
		lottery.WithInventoryRepository(inventories{})(s)
		lottery.WithDepotRepository(depots{})(s)
		lottery.WithCharacterRepository(characters{})(s)
		lottery.WithItemDefinitionProvider(catalog)(s)
		lottery.WithDeliveryNotifier(notices{})(s)
	}
}

// AnyBuyer is a ticket purchase check that admits everyone.
func AnyBuyer(context.Context, string) error { return nil }

type inventories struct{}

func (inventories) FindByCharacterID(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.New(id)
}
func (inventories) FindByCharacterIDForUpdate(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.New(id)
}
func (inventories) Save(context.Context, coreinventory.Inventory) error { return nil }

type depots struct{}

func (depots) FindByCharacterID(_ context.Context, id string) (depot.Depot, error) {
	return depot.Depot{CharacterID: id}, nil
}
func (depots) FindByCharacterIDForUpdate(_ context.Context, id string) (depot.Depot, error) {
	return depot.Depot{CharacterID: id}, nil
}
func (depots) Save(context.Context, depot.Depot) error { return nil }

type characters struct{}

func (characters) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id}, nil
}
func (characters) FindByIDForUpdate(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id}, nil
}
func (characters) Update(context.Context, corecharacter.Character) error {
	return errors.New("unexpected character write on lotterytest stubs")
}

type notices struct{}

func (notices) AddDeliveryNotice(context.Context, string, string, string) error { return nil }

// Scheduler accepts every reservation and holds none.
type Scheduler struct{}

func (Scheduler) ScheduleWithID(context.Context, string, string, string, map[string]string, time.Time) error {
	return nil
}
func (Scheduler) FindPendingByActorID(context.Context, string) ([]scheduling.ScheduledAction, error) {
	return nil, nil
}
func (Scheduler) RequeuePending(context.Context, scheduling.ScheduledAction) error { return nil }
