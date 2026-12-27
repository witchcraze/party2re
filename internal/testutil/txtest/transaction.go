package txtest

import (
	"context"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/economy"
)

// Passthrough is for in-memory tests that do not need rollback or isolation.
type Passthrough struct{}

func (Passthrough) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

// UnusedRunner satisfies economy.TransactionRunner in tests that never exercise wallet writes.
type UnusedRunner struct{}

func (UnusedRunner) ExecuteTransaction(context.Context, economy.TransactionRequest, economy.TransactionCallback) (*economy.TransactionResult, error) {
	return nil, errors.New("unexpected ExecuteTransaction call on txtest.UnusedRunner")
}

func NewEconomy(t testing.TB, chars economy.CharacterRepository, inv economy.InventoryRepository, tx economy.TransactionProvider) *economy.Service {
	t.Helper()
	svc, err := economy.NewService(chars, inv, economy.WithTransactionProvider(tx))
	if err != nil {
		t.Fatal(err)
	}
	return svc
}
