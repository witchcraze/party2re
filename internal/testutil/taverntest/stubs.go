// Package taverntest supplies tavern dependencies for tests.
package taverntest

import (
	"context"

	"github.com/witchcraze/party2re/internal/tavern"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// WithStubs sets the dependencies a test does not exercise. Options passed after it replace them.
func WithStubs() tavern.Option {
	return func(s *tavern.Service) {
		tavern.WithTransactionRunner(txtest.UnusedRunner{})(s)
		tavern.WithLotteryRepository(stub{})(s)
		tavern.WithGuildPointAwarder(stub{})(s)
	}
}

type stub struct{}

func (stub) AddRaffleTickets(_ context.Context, _ string, count int) (int, error) { return count, nil }
func (stub) GetRaffleTickets(context.Context, string) (int, error)                { return 0, nil }
func (stub) AddGuildPoints(context.Context, string, int) error                    { return nil }
