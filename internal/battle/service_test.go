package battle_test

import (
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// newService defaults to txtest.Passthrough; a provider in opts replaces it.
func newService(t testing.TB, opts ...battle.Option) *battle.Service {
	t.Helper()
	svc, err := battle.NewService(append([]battle.Option{battle.WithTransactionProvider(txtest.Passthrough{})}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestNewService_RequiresTransactionProvider(t *testing.T) {
	if svc, err := battle.NewService(); err == nil || svc != nil {
		t.Fatalf("NewService without a transaction provider = %v, %v", svc, err)
	}
}
