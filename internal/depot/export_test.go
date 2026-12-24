package depot

import "github.com/witchcraze/party2re/internal/economy"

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
	return NewService(repo, chars, inv, append([]Option{WithTransactionProvider(tx), WithEconomy(eco)}, opts...)...)
}
