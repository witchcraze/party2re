package fleamarket

func WithPaymentHolder(holder PaymentHolder) Option {
	return func(s *Service) {
		s.payment = holder
	}
}

func WithCollectionRecorder(recorder CollectionRecorder) Option {
	return func(s *Service) {
		s.collectionRecorder = recorder
	}
}
