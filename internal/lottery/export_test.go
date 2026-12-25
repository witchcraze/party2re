package lottery

import "github.com/witchcraze/party2re/internal/core/random"

func WithClock(c Clock) Option {
	return func(s *Service) { s.clock = c }
}

func WithRandomSource(rng random.Source) Option {
	return func(s *Service) { s.rng = rng }
}
