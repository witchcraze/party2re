package depot

func WithTransactionRunner(runner TransactionRunner) Option {
	return func(s *Service) { s.runner = runner }
}

func WithCollectionRecorder(recorder CollectionRecorder) Option {
	return func(s *Service) { s.collector = recorder }
}
