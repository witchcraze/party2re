package economy

import "github.com/witchcraze/party2re/internal/core/event"

// WithEventDispatcher sets the in-process domain event dispatcher.
func WithEventDispatcher(dispatcher *event.Dispatcher) Option {
	return func(s *Service) {
		s.dispatcher = dispatcher
	}
}
