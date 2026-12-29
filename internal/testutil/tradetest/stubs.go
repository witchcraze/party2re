// Package tradetest supplies the dependencies of the shop, crafting and storage services for tests.
//
// Each option sets what a test does not exercise: characters hold nothing, no
// helper quest is active, notices are dropped, and Depot, gem and payment writes
// fail until the test supplies their repository. Options passed after it replace them.
package tradetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/alchemy"
	"github.com/witchcraze/party2re/internal/blackmarket"
	"github.com/witchcraze/party2re/internal/blacksmith"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/eventplaza"
	"github.com/witchcraze/party2re/internal/fleamarket"
	"github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/secretshop"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func Shop() shop.Option {
	return func(s *shop.Service) {
		shop.WithTransactionProvider(txtest.Passthrough{})(s)
		shop.WithDepotRepository(depots{})(s)
		shop.WithEquipmentRepository(equipment{})(s)
		s.SetHelperProvider(helpers{})
		s.SetCollectionRecorder(collection{})
	}
}

func Store() store.Option {
	return func(s *store.Service) {
		store.WithTransactionRunner(txtest.UnusedRunner{})(s)
		store.WithDeliveryService(stub{})(s)
		store.WithGuildPoints(stub{})(s)
		store.WithHomeWallpaperRepository(stub{})(s)
		store.WithInventoryRepository(inventories{})(s)
		store.WithCostumeRepository(costume.NewMemoryCostumeRepository())(s)
		s.SetHelperProvider(helpers{})
		s.SetCollectionRecorder(collection{})
		s.SetMutationCheck(allow)
	}
}

// CostumeStore is a store service that only applies and resets costumes.
func CostumeStore(t testing.TB, costumes costume.Repository, opts ...store.Option) *store.Service {
	t.Helper()
	svc, err := store.NewService(struct{ store.StoreRepository }{}, struct{ store.CharacterRepository }{}, depots{}, struct{ store.ItemCatalog }{},
		txtest.Passthrough{}, append([]store.Option{Store(), store.WithCostumeRepository(costumes)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func BlackMarket() blackmarket.ServiceOption {
	return func(s *blackmarket.Service) {
		blackmarket.WithTransactionProvider(txtest.Passthrough{})(s)
		blackmarket.WithDepotRepository(depots{})(s)
		blackmarket.WithEquipmentRepository(equipment{})(s)
		blackmarket.WithItemDefinitionProvider(catalog{})(s)
	}
}

func Depot() depot.Option {
	return func(s *depot.Service) {
		depot.WithTransactionProvider(txtest.Passthrough{})(s)
		depot.WithEconomy(txtest.UnusedRunner{})(s)
		depot.WithCharacterNames(stub{})(s)
		depot.WithItemDefinitionProvider(catalog{})(s)
		depot.WithEquipmentRepository(equipment{})(s)
		depot.WithRemittanceRepository(stub{})(s)
		s.SetCollectionRecorder(collection{})
		s.SetDeliveryNotifier(stub{})
		s.SetMutationCheck(allow)
	}
}

func Blacksmith() blacksmith.Option {
	return func(s *blacksmith.Service) {
		blacksmith.WithTransactionProvider(txtest.Passthrough{})(s)
		blacksmith.WithEquipmentRepository(equipment{})(s)
		blacksmith.WithStorageRepository(storage{})(s)
	}
}

func GemStore() gemstore.Option {
	return func(s *gemstore.Service) {
		gemstore.WithTransactionProvider(txtest.Passthrough{})(s)
		gemstore.WithTransactionRunner(txtest.UnusedRunner{})(s)
		gemstore.WithGemBoxRepository(gemBoxes{})(s)
		gemstore.WithDepotRepository(depots{})(s)
		gemstore.WithItemDefinitionProvider(catalog{})(s)
		gemstore.WithCharacterNames(stub{})(s)
		s.SetDeliveryNotifier(stub{})
		s.SetMutationCheck(allow)
	}
}

func FleaMarket() fleamarket.Option {
	return func(s *fleamarket.Service) {
		fleamarket.WithTransactionProvider(txtest.Passthrough{})(s)
		fleamarket.WithInventoryRepository(inventories{})(s)
		fleamarket.WithItemDefinitionProvider(catalog{})(s)
		s.SetPaymentHolder(stub{})
		s.SetCollectionRecorder(collection{})
		s.SetMutationCheck(allow)
	}
}

func SecretShop() secretshop.Option {
	return func(s *secretshop.Service) {
		secretshop.WithTransactionProvider(txtest.Passthrough{})(s)
		secretshop.WithDepotRepository(depots{})(s)
		secretshop.WithHelperFilter(helperFilter{})(s)
		s.SetCollectionRecorder(collection{})
	}
}

func EventPlaza() eventplaza.Option {
	return func(s *eventplaza.Service) {
		eventplaza.WithTransactionProvider(txtest.Passthrough{})(s)
		eventplaza.WithDepotRepository(depots{})(s)
		s.SetHelperProvider(helpers{})
		s.SetCollectionRecorder(collection{})
	}
}

func Alchemy() alchemy.Option {
	return func(s *alchemy.Service) {
		alchemy.WithTransactionProvider(txtest.Passthrough{})(s)
		alchemy.WithMemoryRecorder(func(context.Context, string, corecharacter.MemoryKind, string) error { return nil })(s)
		s.SetNewsPublisher(func(context.Context, string, string) error { return nil })
		s.SetLegendInductor(stub{})
	}
}

var errUnused = errors.New("unexpected write on tradetest stubs")

func allow(context.Context, string) error { return nil }

type helpers struct{}

func (helpers) GetActiveHelperItemIDs(context.Context, time.Time) ([]string, error) { return nil, nil }

type helperFilter struct{}

func (helperFilter) GetActiveHelperItemIDs(context.Context) ([]string, error) { return nil, nil }

type collection struct{}

func (collection) RecordHeldItems(context.Context, string, coreinventory.Inventory, ...map[string]string) ([]string, error) {
	return nil, nil
}

type depots struct{}

func (depots) FindByCharacterID(context.Context, string) (depot.Depot, error) {
	return depot.Depot{}, depot.ErrNotFound
}
func (depots) FindByCharacterIDForUpdate(context.Context, string) (depot.Depot, error) {
	return depot.Depot{}, depot.ErrNotFound
}
func (depots) Save(context.Context, depot.Depot) error { return errUnused }

// equipment finds nothing equipped and drops what a purchase equips.
type equipment struct{}

func (equipment) FindByCharacterID(_ context.Context, id string) (coreequipment.Equipment, error) {
	return coreequipment.New(id)
}
func (equipment) FindByCharacterIDForUpdate(_ context.Context, id string) (coreequipment.Equipment, error) {
	return coreequipment.New(id)
}
func (equipment) Save(context.Context, coreequipment.Equipment) error { return nil }

type inventories struct{}

func (inventories) FindByCharacterIDForUpdate(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.New(id)
}
func (inventories) Save(context.Context, coreinventory.Inventory) error { return errUnused }

type catalog struct{}

func (catalog) FindByID(string) (item.Definition, error) {
	return item.Definition{}, item.ErrDefinitionNotFound
}

type storage struct{}

func (storage) ListByCharacterID(context.Context, string) ([]blacksmith.Deposit, error) {
	return nil, nil
}
func (storage) ListByCharacterIDForUpdate(context.Context, string) ([]blacksmith.Deposit, error) {
	return nil, nil
}
func (storage) Save(context.Context, blacksmith.Deposit) error { return errUnused }
func (storage) Delete(context.Context, string, int) error      { return errUnused }

type gemBoxes struct{}

func (gemBoxes) FindByCharacterID(context.Context, string) (gemstore.GemBox, error) {
	return gemstore.GemBox{}, gemstore.ErrGemBoxNotFound
}
func (gemBoxes) FindByCharacterIDForUpdate(context.Context, string) (gemstore.GemBox, error) {
	return gemstore.GemBox{}, gemstore.ErrGemBoxNotFound
}
func (gemBoxes) Save(context.Context, gemstore.GemBox) error { return errUnused }

type stub struct{}

func (stub) FindByName(context.Context, string) (corecharacter.Character, error) {
	return corecharacter.Character{}, corecharacter.ErrNotFound
}
func (stub) AddDeliveryNotice(context.Context, string, string, string) error { return nil }
func (stub) AddDeliveryFlag(context.Context, string, string, string) error   { return nil }
func (stub) NotifyItem(context.Context, string, string, string) error        { return nil }
func (stub) HoldPayment(context.Context, string, string, int) error          { return errUnused }
func (stub) AddGuildPoints(context.Context, string, int) error               { return nil }
func (stub) UpdateHomeWallpaper(context.Context, string, string) error       { return nil }
func (stub) RecordLegend(context.Context, string, string) error              { return nil }
func (stub) AddRemittance(context.Context, depot.Remittance) error           { return errUnused }
func (stub) ListRemittances(context.Context, string) ([]depot.Remittance, error) {
	return nil, nil
}
func (stub) SetRemittanceAmount(context.Context, string, string, int) error { return errUnused }
