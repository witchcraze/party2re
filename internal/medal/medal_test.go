package medal_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/medal"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type mockCharacterRepo struct {
	mu   sync.Mutex
	char corecharacter.Character
	err  error
}

func (m *mockCharacterRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return corecharacter.Character{}, m.err
	}
	if m.char.ID == "" || m.char.ID != id {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return m.char, nil
}

func (m *mockCharacterRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *mockCharacterRepo) Update(ctx context.Context, value corecharacter.Character) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.char = value
	return nil
}

type noopInventoryRepo struct{}

func (noopInventoryRepo) FindByCharacterIDForUpdate(_ context.Context, characterID string) (coreinventory.Inventory, error) {
	return coreinventory.New(characterID)
}

func (noopInventoryRepo) Save(_ context.Context, _ coreinventory.Inventory) error {
	return nil
}

type mockDepotRepo struct {
	mu      sync.Mutex
	dep     depot.Depot
	err     error
	saveErr error
}

func (m *mockDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, id string) (depot.Depot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dep.CharacterID == "" {
		return depot.Depot{}, depot.ErrNotFound
	}
	return m.dep, m.err
}

func (m *mockDepotRepo) Save(ctx context.Context, value depot.Depot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saveErr != nil {
		return m.saveErr
	}
	m.dep = value
	return m.err
}

type serializedTxProvider struct {
	mu sync.Mutex
}

func (p *serializedTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return fn(ctx)
}

func TestMedalService(t *testing.T) {
	rewards := []medal.Reward{{Cost: 3, ItemID: "armor-32"}, {Cost: 10, ItemID: "weapon-32"}}

	t.Run("successful claim delivers to depot", func(t *testing.T) {
		char := corecharacter.Character{ID: "char-1", SmallMedals: 5}
		d, err := depot.NewDepotWithCapacity("char-1", 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}

		charRepo := &mockCharacterRepo{char: char}
		depotRepo := &mockDepotRepo{dep: d}
		txRunner := txtest.NewEconomy(t, charRepo, noopInventoryRepo{}, txtest.Passthrough{})

		svc, err := medal.NewServiceWithRewards(depotRepo, txRunner, rewards)
		if err != nil {
			t.Fatal(err)
		}

		updatedChar, err := svc.Claim(context.Background(), "char-1", "armor-32")
		if err != nil {
			t.Fatal(err)
		}

		if updatedChar.SmallMedals != 2 {
			t.Errorf("expected 2 medals, got %d", updatedChar.SmallMedals)
		}

		if len(depotRepo.dep.Items) != 1 {
			t.Fatalf("expected 1 depot item, got %d", len(depotRepo.dep.Items))
		}
		if depotRepo.dep.Items[0].DefinitionID != "armor-32" {
			t.Errorf("expected armor-32 in depot, got %s", depotRepo.dep.Items[0].DefinitionID)
		}
	})

	t.Run("exact balance claim leaves zero medals", func(t *testing.T) {
		char := corecharacter.Character{ID: "char-exact", SmallMedals: 3}
		d, err := depot.NewDepotWithCapacity("char-exact", 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}

		charRepo := &mockCharacterRepo{char: char}
		depotRepo := &mockDepotRepo{dep: d}
		txRunner := txtest.NewEconomy(t, charRepo, noopInventoryRepo{}, txtest.Passthrough{})

		svc, err := medal.NewServiceWithRewards(depotRepo, txRunner, rewards)
		if err != nil {
			t.Fatal(err)
		}

		updatedChar, err := svc.Claim(context.Background(), "char-exact", "armor-32")
		if err != nil {
			t.Fatalf("exact balance claim failed: %v", err)
		}
		if updatedChar.SmallMedals != 0 || charRepo.char.SmallMedals != 0 {
			t.Fatalf("expected 0 medals remaining, got return=%d stored=%d", updatedChar.SmallMedals, charRepo.char.SmallMedals)
		}
	})

	t.Run("claim with uninitialized depot auto-initializes", func(t *testing.T) {
		char := corecharacter.Character{ID: "char-uninit", SmallMedals: 5, JobLevel: 3}
		charRepo := &mockCharacterRepo{char: char}
		depotRepo := &mockDepotRepo{}
		txRunner := txtest.NewEconomy(t, charRepo, noopInventoryRepo{}, txtest.Passthrough{})

		svc, err := medal.NewServiceWithRewards(depotRepo, txRunner, rewards)
		if err != nil {
			t.Fatal(err)
		}

		updatedChar, err := svc.Claim(context.Background(), "char-uninit", "armor-32")
		if err != nil {
			t.Fatalf("Claim failed on uninitialized depot: %v", err)
		}

		if updatedChar.SmallMedals != 2 {
			t.Errorf("expected 2 medals, got %d", updatedChar.SmallMedals)
		}
		if len(depotRepo.dep.Items) != 1 || depotRepo.dep.Items[0].DefinitionID != "armor-32" {
			t.Errorf("expected armor-32 in newly created depot, got %+v", depotRepo.dep.Items)
		}
	})

	t.Run("insufficient medals", func(t *testing.T) {
		char := corecharacter.Character{ID: "char-1", SmallMedals: 2}
		d, _ := depot.NewDepotWithCapacity("char-1", 0, 0, 0)

		charRepo := &mockCharacterRepo{char: char}
		depotRepo := &mockDepotRepo{dep: d}
		txRunner := txtest.NewEconomy(t, charRepo, noopInventoryRepo{}, txtest.Passthrough{})

		svc, err := medal.NewServiceWithRewards(depotRepo, txRunner, rewards)
		if err != nil {
			t.Fatal(err)
		}

		_, err = svc.Claim(context.Background(), "char-1", "armor-32")
		if !errors.Is(err, medal.ErrInsufficientMedals) {
			t.Errorf("expected ErrInsufficientMedals, got %v", err)
		}
		if charRepo.char.SmallMedals != 2 || len(depotRepo.dep.Items) != 0 {
			t.Fatalf("overdraft mutated state: medals=%d depot=%+v", charRepo.char.SmallMedals, depotRepo.dep.Items)
		}
	})

	t.Run("character not found maps to corecharacter.ErrNotFound", func(t *testing.T) {
		charRepo := &mockCharacterRepo{}
		depotRepo := &mockDepotRepo{}
		txRunner := txtest.NewEconomy(t, charRepo, noopInventoryRepo{}, txtest.Passthrough{})

		svc, err := medal.NewServiceWithRewards(depotRepo, txRunner, rewards)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := svc.Claim(context.Background(), "missing", "armor-32"); !errors.Is(err, corecharacter.ErrNotFound) {
			t.Fatalf("got %v, want corecharacter.ErrNotFound", err)
		}
	})

	t.Run("depot save failure preserves small medals", func(t *testing.T) {
		char := corecharacter.Character{ID: "char-fail", SmallMedals: 5}
		d, _ := depot.NewDepotWithCapacity("char-fail", 0, 0, 0)

		charRepo := &mockCharacterRepo{char: char}
		depotRepo := &mockDepotRepo{dep: d, saveErr: errors.New("depot save failed")}
		txRunner := txtest.NewEconomy(t, charRepo, noopInventoryRepo{}, txtest.Passthrough{})

		svc, err := medal.NewServiceWithRewards(depotRepo, txRunner, rewards)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := svc.Claim(context.Background(), "char-fail", "armor-32"); err == nil {
			t.Fatal("expected depot save error")
		}
		if charRepo.char.SmallMedals != 5 {
			t.Fatalf("depot save failure deducted medals: got %d, want 5", charRepo.char.SmallMedals)
		}
	})

	t.Run("reward not found", func(t *testing.T) {
		char := corecharacter.Character{ID: "char-1", SmallMedals: 10}
		d, _ := depot.NewDepotWithCapacity("char-1", 0, 0, 0)

		charRepo := &mockCharacterRepo{char: char}
		depotRepo := &mockDepotRepo{dep: d}
		txRunner := txtest.NewEconomy(t, charRepo, noopInventoryRepo{}, txtest.Passthrough{})

		svc, err := medal.NewServiceWithRewards(depotRepo, txRunner, rewards)
		if err != nil {
			t.Fatal(err)
		}

		_, err = svc.Claim(context.Background(), "char-1", "non-existent-item")
		if !errors.Is(err, medal.ErrRewardNotFound) {
			t.Errorf("expected ErrRewardNotFound, got %v", err)
		}
	})

	t.Run("full depot still receives the reward", func(t *testing.T) {
		char := corecharacter.Character{ID: "char-1", SmallMedals: 10}
		d := depot.Depot{
			CharacterID: "char-1",
			Capacity:    5,
			Items: []coreitem.Instance{
				{ID: "item-1", DefinitionID: "armor-01", Quantity: 1},
				{ID: "item-2", DefinitionID: "armor-02", Quantity: 1},
				{ID: "item-3", DefinitionID: "armor-03", Quantity: 1},
				{ID: "item-4", DefinitionID: "armor-04", Quantity: 1},
				{ID: "item-5", DefinitionID: "armor-05", Quantity: 1},
			},
		}

		charRepo := &mockCharacterRepo{char: char}
		depotRepo := &mockDepotRepo{dep: d}
		txRunner := txtest.NewEconomy(t, charRepo, noopInventoryRepo{}, txtest.Passthrough{})

		svc, err := medal.NewServiceWithRewards(depotRepo, txRunner, rewards)
		if err != nil {
			t.Fatal(err)
		}

		// medal.cgi:80 sends the prize with send_item, which ignores capacity.
		_, err = svc.Claim(context.Background(), "char-1", "armor-32")
		if err != nil || len(depotRepo.dep.Items) != 6 || depotRepo.dep.Quantity("armor-32") != 1 {
			t.Errorf("want armor-32 as a 6th slot, got %+v, %v", depotRepo.dep.Items, err)
		}
	})

	t.Run("claim refreshes depot capacity with JobLevel and OverDepot", func(t *testing.T) {
		char := corecharacter.Character{
			ID:          "char-1",
			SmallMedals: 5,
			JobLevel:    10, // base 55
			OverDepot:   1,  // +50
		}
		// Stale depot with ExDepot = 1 (+5) and stale capacity 5
		d := depot.Depot{
			CharacterID: "char-1",
			ExDepot:     1,
			Capacity:    5,
		}

		charRepo := &mockCharacterRepo{char: char}
		depotRepo := &mockDepotRepo{dep: d}
		txRunner := txtest.NewEconomy(t, charRepo, noopInventoryRepo{}, txtest.Passthrough{})

		svc, err := medal.NewServiceWithRewards(depotRepo, txRunner, rewards)
		if err != nil {
			t.Fatal(err)
		}

		_, err = svc.Claim(context.Background(), "char-1", "armor-32")
		if err != nil {
			t.Fatal(err)
		}

		// Expected capacity: JobLevel 10 (55) + ExDepot 1 (5) + OverDepot 1 (50) = 110
		expectedCap := depot.CalculateCapacity(10, 1, 1)
		if depotRepo.dep.Capacity != expectedCap {
			t.Errorf("expected refreshed depot capacity %d, got %d", expectedCap, depotRepo.dep.Capacity)
		}
	})

	t.Run("claim initializes new depot with JobLevel and OverDepot when not found", func(t *testing.T) {
		char := corecharacter.Character{
			ID:          "char-1",
			SmallMedals: 5,
			JobLevel:    15, // base 80
			OverDepot:   2,  // +100
		}

		charRepo := &mockCharacterRepo{char: char}
		depotRepo := &mockDepotRepo{} // empty dep returns ErrNotFound
		txRunner := txtest.NewEconomy(t, charRepo, noopInventoryRepo{}, txtest.Passthrough{})

		svc, err := medal.NewServiceWithRewards(depotRepo, txRunner, rewards)
		if err != nil {
			t.Fatal(err)
		}

		_, err = svc.Claim(context.Background(), "char-1", "armor-32")
		if err != nil {
			t.Fatal(err)
		}

		// Expected capacity: JobLevel 15 (80) + OverDepot 2 (100) = 180
		expectedCap := depot.CalculateCapacity(15, 0, 2)
		if depotRepo.dep.Capacity != expectedCap {
			t.Errorf("expected newly created depot capacity %d, got %d", expectedCap, depotRepo.dep.Capacity)
		}
	})
}

func TestMedalService_ConcurrentClaim(t *testing.T) {
	rewards := []medal.Reward{
		{Cost: 3, ItemID: "armor-32"},
	}

	char := corecharacter.Character{ID: "char-1", SmallMedals: 5} // only enough for 1 claim (cost 3)
	d, _ := depot.NewDepotWithCapacity("char-1", 0, 0, 0)

	charRepo := &mockCharacterRepo{char: char}
	depotRepo := &mockDepotRepo{dep: d}
	txRunner := txtest.NewEconomy(t, charRepo, noopInventoryRepo{}, &serializedTxProvider{})

	svc, err := medal.NewServiceWithRewards(depotRepo, txRunner, rewards)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.Claim(context.Background(), "char-1", "armor-32")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	finalChar, _ := charRepo.FindByID(context.Background(), "char-1")
	if finalChar.SmallMedals != 2 {
		t.Fatalf("expected 2 small medals remaining after 1 successful claim, got %d", finalChar.SmallMedals)
	}
}

func TestNewService_RequiresDependencies(t *testing.T) {
	txRunner := txtest.NewEconomy(t, &mockCharacterRepo{}, noopInventoryRepo{}, txtest.Passthrough{})
	if _, err := medal.NewService(&mockDepotRepo{}, nil); !errors.Is(err, medal.ErrNilDependency) {
		t.Fatalf("nil txRunner: got %v, want ErrNilDependency", err)
	}
	if _, err := medal.NewService(nil, txRunner); !errors.Is(err, medal.ErrNilDependency) {
		t.Fatalf("nil depots: got %v, want ErrNilDependency", err)
	}
}

type failingDepotRepo struct {
	*database.DepotRepository
	failSave bool
}

func (r *failingDepotRepo) Save(ctx context.Context, dep depot.Depot) error {
	if r.failSave {
		return errors.New("simulated depot save failure")
	}
	return r.DepotRepository.Save(ctx, dep)
}

func TestMedalClaimRollback_Integration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	db := database.OpenTestDB(t)
	chars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	invs, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	baseDepots, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	actor, err := database.CreateTestCharacterWithFunds(ctx, db, "MedalRB", 0)
	if err != nil {
		t.Fatal(err)
	}
	actor.SmallMedals = 3
	if err := chars.Update(ctx, actor); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cleanupCancel()
		if err := chars.Delete(cleanupCtx, actor.ID); err != nil {
			t.Error(err)
		}
	})

	depots := &failingDepotRepo{DepotRepository: baseDepots, failSave: true}
	txRunner := txtest.NewEconomy(t, chars, invs, database.NewTransactionProvider(db))
	svc, err := medal.NewService(depots, txRunner)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Claim(ctx, actor.ID, "armor-32"); err == nil {
		t.Fatal("expected Claim to fail when depot Save fails")
	}
	gotChar, err := chars.FindByID(ctx, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotChar.SmallMedals != 3 {
		t.Fatalf("failed Claim mutated small medals: got %d, want 3", gotChar.SmallMedals)
	}

	depots.failSave = false
	updated, err := svc.Claim(ctx, actor.ID, "armor-32")
	if err != nil {
		t.Fatalf("exact-balance Claim failed: %v", err)
	}
	if updated.SmallMedals != 0 {
		t.Fatalf("exact-balance Claim returned %d medals, want 0", updated.SmallMedals)
	}
	gotChar, err = chars.FindByID(ctx, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotChar.SmallMedals != 0 {
		t.Fatalf("stored medals = %d, want 0", gotChar.SmallMedals)
	}
	gotDepot, err := baseDepots.FindByCharacterID(ctx, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotDepot.Quantity("armor-32") != 1 {
		t.Fatalf("expected armor-32 in depot, got %+v", gotDepot.Items)
	}
}
