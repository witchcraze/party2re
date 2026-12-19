package god

func WithRandFloat(fn func() float64) Option {
	return func(s *Service) {
		s.randFloatFn = fn
	}
}
