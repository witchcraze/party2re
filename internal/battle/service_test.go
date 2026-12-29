package battle_test

import (
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// newService stubs what opts leave out: empty characters and inventories,
// txtest.Passthrough and battletest.WithStubs.
func newService(t testing.TB, opts ...battle.Option) *battle.Service {
	t.Helper()
	all := append([]battle.Option{
		battletest.WithStubs(), battle.WithCharacterRepository(newMockCharRepo()), battle.WithInventoryRepository(newMockInvRepo()),
		battle.WithTransactionProvider(txtest.Passthrough{}),
	}, opts...)
	svc, err := battle.NewService(append(all, battle.WithRepositoryRunner())...)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestNewServiceRejectsAMissingDependency(t *testing.T) {
	for name, remove := range map[string]battle.Option{
		"characters":           battle.WithCharacterRepository(nil),
		"inventories":          battle.WithInventoryRepository(nil),
		"equipment":            battle.WithEquipmentRepository(nil),
		"depots":               battle.WithDepotRepository(nil),
		"jobs":                 battle.WithJobDefinitionProvider(nil),
		"custom skills":        battle.WithCustomSkillRepository(nil),
		"job history":          battle.WithJobHistoryRepository(nil),
		"appearances":          battle.WithAppearanceProvider(nil),
		"transaction runner":   battle.WithTransactionRunner(nil),
		"transaction provider": battle.WithTransactionProvider(nil),
		"unseal clock":         battle.WithUnsealClockWriter(nil),
	} {
		svc, err := battle.NewService(battletest.WithStubs(), battle.WithCharacterRepository(newMockCharRepo()), battle.WithInventoryRepository(newMockInvRepo()),
			battle.WithTransactionProvider(txtest.Passthrough{}), battle.WithTransactionRunner(txtest.UnusedRunner{}), remove)
		if !errors.Is(err, battle.ErrMissingDependency) || svc != nil {
			t.Errorf("without %s: %v, %v", name, svc, err)
		}
	}
}
