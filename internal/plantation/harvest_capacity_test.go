package plantation_test

import (
	"context"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/plantation"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type notFoundDepotRepo struct {
	savedDepot depot.Depot
	saveCalled bool
}

func (m *notFoundDepotRepo) FindByCharacterID(_ context.Context, _ string) (depot.Depot, error) {
	if m.saveCalled {
		return m.savedDepot, nil
	}
	return depot.Depot{}, depot.ErrNotFound
}

func (m *notFoundDepotRepo) FindByCharacterIDForUpdate(_ context.Context, _ string) (depot.Depot, error) {
	if m.saveCalled {
		return m.savedDepot, nil
	}
	return depot.Depot{}, depot.ErrNotFound
}

func (m *notFoundDepotRepo) Save(_ context.Context, d depot.Depot) error {
	m.savedDepot = d
	m.saveCalled = true
	return nil
}

func TestHarvest_RefreshesDepotCapacityWithJobLevelAndOverDepot(t *testing.T) {
	rng := &mockRNG{values: []int{50, 0, 50, 0}} // no wither, base yield
	svc, charRepo, _, depotRepo, plotRepo := setupTestHarness(t, plantation.WithRNG(rng))

	charID := "c_farmer_lv10"
	charRepo.chars[charID] = corecharacter.Character{
		ID:        charID,
		Name:      "Farmer",
		JobLevel:  10, // base 55
		OverDepot: 1,  // +50
	}

	// Depot with ExDepot = 2 (+10) and stale capacity 5
	existingDepot, _ := depot.NewDepotWithCapacity(charID, 0, 0, 0)
	existingDepot.ExDepot = 2
	existingDepot.Capacity = 5
	_ = depotRepo.Save(context.Background(), existingDepot)

	now := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	fertID := "magic_powder" // 0% wither
	plotRepo.plots[charID] = plantation.Plot{
		CharacterID:  charID,
		SeedID:       "red",
		FertilizerID: &fertID,
		SownAt:       now.Add(-24 * time.Hour),
		MaturesAt:    now.Add(-1 * time.Hour),
	}

	res, err := svc.Harvest(context.Background(), charID)
	if err != nil {
		t.Fatalf("Harvest failed: %v", err)
	}
	if res.Withered {
		t.Fatal("expected harvest not to wither")
	}

	dep, err := depotRepo.FindByCharacterID(context.Background(), charID)
	if err != nil {
		t.Fatalf("depot not found: %v", err)
	}

	// Expected capacity: JobLevel 10 (55) + ExDepot 2 (10) + OverDepot 1 (50) = 115
	expectedCap := depot.CalculateCapacity(10, 2, 1)
	if dep.Capacity != expectedCap {
		t.Errorf("expected refreshed depot capacity %d, got %d", expectedCap, dep.Capacity)
	}
}

func TestHarvest_InitializesNewDepotWhenNotFound(t *testing.T) {
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	depotRepo := &notFoundDepotRepo{}
	plotRepo := newMockPlotRepo()
	itemDefs, _ := coreitem.InitialCatalog()

	charID := "c_farmer_fresh"
	charRepo.chars[charID] = corecharacter.Character{
		ID:        charID,
		Name:      "FreshFarmer",
		JobLevel:  8, // base 45
		OverDepot: 1, // +50
	}

	now := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	fertID := "magic_powder"
	plotRepo.plots[charID] = plantation.Plot{
		CharacterID:  charID,
		SeedID:       "red",
		FertilizerID: &fertID,
		SownAt:       now.Add(-24 * time.Hour),
		MaturesAt:    now.Add(-1 * time.Hour),
	}

	rng := &mockRNG{values: []int{50, 0, 50, 0}}
	svc, err := plantation.NewService(
		charRepo, invRepo, depotRepo, plotRepo, itemDefs,
		plantation.WithTransactionProvider(txtest.Passthrough{}),
		plantation.WithTransactionRunner(txtest.NewEconomy(t, charRepo, invRepo, txtest.Passthrough{})),
		plantation.WithNow(func() time.Time { return now }),
		plantation.WithRNG(rng),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	res, err := svc.Harvest(context.Background(), charID)
	if err != nil {
		t.Fatalf("Harvest failed: %v", err)
	}
	if res.Withered {
		t.Fatal("expected harvest not to wither")
	}

	// Expected capacity: JobLevel 8 (45) + OverDepot 1 (50) = 95
	expectedCap := depot.CalculateCapacity(8, 0, 1)
	if depotRepo.savedDepot.Capacity != expectedCap {
		t.Errorf("expected newly initialized depot capacity %d, got %d", expectedCap, depotRepo.savedDepot.Capacity)
	}
}

func TestFertilize_WithUninitializedDepot(t *testing.T) {
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	depotRepo := &notFoundDepotRepo{}
	plotRepo := newMockPlotRepo()
	itemDefs, _ := coreitem.InitialCatalog()

	charID := "c_farmer_fert"
	charRepo.chars[charID] = corecharacter.Character{
		ID:       charID,
		Name:     "FertFarmer",
		JobLevel: 5,
		Money:    1000,
	}

	now := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	plotRepo.plots[charID] = plantation.Plot{
		CharacterID: charID,
		SeedID:      "red",
		SownAt:      now.Add(-1 * time.Hour),
		MaturesAt:   now.Add(23 * time.Hour),
	}

	svc, err := plantation.NewService(
		charRepo, invRepo, depotRepo, plotRepo, itemDefs,
		plantation.WithTransactionProvider(txtest.Passthrough{}),
		plantation.WithTransactionRunner(txtest.NewEconomy(t, charRepo, invRepo, txtest.Passthrough{})),
		plantation.WithNow(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	res, err := svc.Fertilize(context.Background(), charID, "rice_bran")
	if err != nil {
		t.Fatalf("Fertilize failed on uninitialized depot: %v", err)
	}
	if charRepo.chars[charID].Money != 850 {
		t.Errorf("expected remaining money 850, got %d", charRepo.chars[charID].Money)
	}
	if res.FertilizerName != "こめぬか" {
		t.Errorf("unexpected fertilizer name: %s", res.FertilizerName)
	}
}
