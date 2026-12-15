package secretshop

func WithCollectionRecorder(recorder CollectionRecorder) Option {
	return func(s *Service) {
		s.collectionRecorder = recorder
	}
}
