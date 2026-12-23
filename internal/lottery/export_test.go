package lottery

func WithClock(c Clock) Option {
	return func(s *Service) { s.clock = c }
}
