package contest

import "time"

func WithSettlementActorID(actorID string) Option {
	return func(s *Service) {
		s.settlementActorID = actorID
	}
}

func WithNowFunc(fn func() time.Time) Option {
	return func(s *Service) {
		s.nowFunc = fn
	}
}
