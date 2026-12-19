package store

import "time"

func WithCollectionRecorder(cr CollectionRecorder) Option {
	return func(s *Service) {
		s.collection = cr
	}
}

func WithHelperProvider(h HelperProvider) Option {
	return func(s *Service) {
		s.helper = h
	}
}

func WithNowFunc(fn func() time.Time) Option {
	return func(s *Service) {
		s.nowFunc = fn
	}
}
