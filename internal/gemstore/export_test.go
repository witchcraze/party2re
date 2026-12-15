package gemstore

// WithRandomSource configures an explicit random source (useful for deterministic tests).
func WithRandomSource(r RandomSource) Option {
	return func(s *Service) {
		s.randomSource = r
	}
}
