package depot

import (
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/placelog"
)

func WithTransactionRunner(runner TransactionRunner) Option {
	return func(s *Service) { s.runner = runner }
}

func WithCollectionRecorder(recorder CollectionRecorder) Option {
	return func(s *Service) { s.collector = recorder }
}

func newDepotTestService(repo Repository, chars CharacterRepository, inv InventoryRepository, tx TransactionProvider, opts ...Option) (*Service, error) {
	eco, err := economy.NewService(chars, inv, economy.WithTransactionProvider(tx))
	if err != nil {
		return nil, err
	}
	base := []Option{WithTransactionProvider(tx), WithEconomy(eco)}
	if names, ok := chars.(placelog.CharacterNameLookup); ok {
		base = append(base, WithCharacterNames(names))
	}
	return NewService(repo, chars, inv, append(base, opts...)...)
}
