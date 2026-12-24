package home

import (
	"time"

	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func WithNowFunc(fn func() time.Time) ServiceOption {
	return func(s *Service) {
		s.nowFunc = fn
	}
}

func WithRNG(rng random.Generator) ServiceOption {
	return func(s *Service) {
		s.rng = rng
	}
}

func WithJobStateRestorer(r JobStateRestorer) ServiceOption {
	return func(s *Service) {
		s.jobRestorer = r
	}
}

func WithFullnessResetter(f FullnessResetter) ServiceOption {
	return func(s *Service) {
		s.fullness = f
	}
}

func WithBlessingCleaner(b BlessingCleaner) ServiceOption {
	return func(s *Service) {
		s.chapel = b
	}
}

func WithAlchemyCompleter(a AlchemyCompleter) ServiceOption {
	return func(s *Service) {
		s.alchemy = a
	}
}

func WithCostumeResetter(c CostumeResetter) ServiceOption {
	return func(s *Service) {
		s.costume = c
	}
}

// WithWakeClaimTTL configures the safety TTL and renewal interval for Wake exclusive claims.
func WithWakeClaimTTL(ttl, renewInterval time.Duration) ServiceOption {
	return func(s *Service) {
		s.wakeClaimTTL = ttl
		s.wakeClaimRenewInterval = renewInterval
	}
}

// WithTransactionRunner sets the transaction runner for atomic operations.
func WithTransactionRunner(runner TransactionRunner) ServiceOption {
	return func(s *Service) {
		s.runner = runner
	}
}

// WithRecipeLearner configures a RecipeLearner for the Service.
func WithRecipeLearner(l RecipeLearner) ServiceOption {
	return func(s *Service) {
		s.recipeLearner = l
	}
}

func newHomeTestService(repo Repository, reader CharacterReader, opts ...ServiceOption) (*Service, error) {
	return NewService(repo, reader, append([]ServiceOption{WithTransactionProvider(txtest.Passthrough{})}, opts...)...)
}
