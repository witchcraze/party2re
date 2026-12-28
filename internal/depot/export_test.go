package depot

import (
	"context"
	"errors"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/placelog"
)

func WithCollectionRecorder(recorder CollectionRecorder) Option {
	return func(s *Service) { s.collector = recorder }
}

func newDepotTestService(repo Repository, chars CharacterRepository, inv InventoryRepository, tx TransactionProvider, opts ...Option) (*Service, error) {
	eco, err := economy.NewService(chars, inv, economy.WithTransactionProvider(tx))
	if err != nil {
		return nil, err
	}
	base := []Option{withStubs, WithTransactionProvider(tx), WithEconomy(eco)}
	if names, ok := chars.(placelog.CharacterNameLookup); ok {
		base = append(base, WithCharacterNames(names))
	}
	return NewService(repo, chars, inv, append(base, opts...)...)
}

// withStubs answers the dependencies a test does not exercise with their empty
// result. Gold held for another character fails until the test stores it.
func withStubs(s *Service) {
	s.names, s.itemDefs, s.equipment, s.remittances = stubs{}, stubCatalog{}, stubs{}, stubs{}
	s.collector, s.notifier = stubs{}, stubs{}
	s.mutationCheck = func(context.Context, string) error { return nil }
}

type stubs struct{}

func (stubs) FindByName(context.Context, string) (corecharacter.Character, error) {
	return corecharacter.Character{}, corecharacter.ErrNotFound
}
func (stubs) FindByCharacterIDForUpdate(_ context.Context, id string) (coreequipment.Equipment, error) {
	return coreequipment.New(id)
}
func (stubs) Save(context.Context, coreequipment.Equipment) error { return nil }
func (stubs) AddRemittance(context.Context, Remittance) error {
	return errors.New("unexpected AddRemittance call on depot stubs")
}
func (stubs) ListRemittances(context.Context, string) ([]Remittance, error)   { return nil, nil }
func (stubs) SetRemittanceAmount(context.Context, string, string, int) error  { return nil }
func (stubs) AddDeliveryNotice(context.Context, string, string, string) error { return nil }
func (stubs) AddDeliveryFlag(context.Context, string, string, string) error   { return nil }
func (stubs) RecordHeldItems(context.Context, string, coreinventory.Inventory, ...map[string]string) ([]string, error) {
	return nil, nil
}

type stubCatalog struct{}

func (stubCatalog) FindByID(string) (item.Definition, error) {
	return item.Definition{}, item.ErrDefinitionNotFound
}
