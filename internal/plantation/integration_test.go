package plantation_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/plantation"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type failingPlotRepo struct {
	*database.PlantationRepository
	failSave bool
}

func (r *failingPlotRepo) SavePlot(ctx context.Context, plot plantation.Plot) error {
	if r.failSave {
		return errors.New("simulated plantation plot save failure")
	}
	return r.PlantationRepository.SavePlot(ctx, plot)
}

type plantationRepos struct {
	db     *sql.DB
	chars  *database.CharacterRepository
	invs   *database.InventoryRepository
	depots *database.DepotRepository
	plots  *database.PlantationRepository
}

func newPlantationRepos(t *testing.T, db *sql.DB) plantationRepos {
	t.Helper()
	chars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	invs, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depots, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	plots, err := database.NewPlantationRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	return plantationRepos{db: db, chars: chars, invs: invs, depots: depots, plots: plots}
}

func (r plantationRepos) service(t *testing.T, plots plantation.Repository, opts ...plantation.Option) *plantation.Service {
	t.Helper()
	itemDefs, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	txProvider := database.NewTransactionProvider(r.db)
	svc, err := plantation.NewService(r.chars, r.invs, r.depots, plots, itemDefs, append([]plantation.Option{
		plantation.WithTransactionProvider(txProvider),
		plantation.WithTransactionRunner(txtest.NewEconomy(t, r.chars, r.invs, txProvider)),
	}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func (r plantationRepos) actor(ctx context.Context, t *testing.T, money int) corecharacter.Character {
	t.Helper()
	actor, err := database.CreateTestCharacterWithFunds(ctx, r.db, "Planter", money)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cleanupCancel()
		if err := r.chars.Delete(cleanupCtx, actor.ID); err != nil {
			t.Error(err)
		}
	})
	return actor
}

func TestPlantationRollbackOnPlotSaveFailure_Integration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	db := database.OpenTestDB(t)
	repos := newPlantationRepos(t, db)
	chars, invs, depots, basePlots := repos.chars, repos.invs, repos.depots, repos.plots
	plots := &failingPlotRepo{PlantationRepository: basePlots}
	svc := repos.service(t, plots)
	actor := repos.actor(ctx, t, 200)

	// 1. Sow rolls back wallet when SavePlot fails.
	plots.failSave = true
	if _, err := svc.Sow(ctx, actor.ID, "red"); err == nil {
		t.Fatal("expected Sow to fail when SavePlot fails")
	}
	gotChar, err := chars.FindByID(ctx, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotChar.Money != 200 {
		t.Fatalf("Sow failure mutated wallet: got %d, want 200", gotChar.Money)
	}
	if _, err := basePlots.GetPlot(ctx, actor.ID); !errors.Is(err, plantation.ErrPlotNotFound) {
		t.Fatalf("Sow failure persisted plot: err=%v", err)
	}

	// Succeed Sow (red costs 50 -> 150 remaining).
	plots.failSave = false
	if _, err := svc.Sow(ctx, actor.ID, "red"); err != nil {
		t.Fatalf("Sow failed: %v", err)
	}

	// 2. Gold Fertilize rolls back wallet when SavePlot fails.
	plots.failSave = true
	if _, err := svc.Fertilize(ctx, actor.ID, "rice_bran"); err == nil {
		t.Fatal("expected gold Fertilize to fail when SavePlot fails")
	}
	gotChar, err = chars.FindByID(ctx, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotChar.Money != 150 {
		t.Fatalf("gold Fertilize failure mutated wallet: got %d, want 150", gotChar.Money)
	}

	// 3. Depot item Fertilize rolls back depot write when SavePlot fails.
	powder, err := coreitem.NewInstance("item-081", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTestDepot(ctx, db, actor.ID, 0, []coreitem.Instance{powder}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Fertilize(ctx, actor.ID, "magic_powder"); err == nil {
		t.Fatal("expected depot item Fertilize to fail when SavePlot fails")
	}
	gotDepot, err := depots.FindByCharacterID(ctx, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotDepot.Quantity("item-081") != 1 {
		t.Fatalf("depot item Fertilize failure lost depot item: qty=%d", gotDepot.Quantity("item-081"))
	}

	// 4. Inventory item Fertilize rolls back inventory write when SavePlot fails.
	dung, err := coreitem.NewInstance("item-130", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTestInventoryWithItems(ctx, db, actor.ID, []coreitem.Instance{dung}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Fertilize(ctx, actor.ID, "horse_dung"); err == nil {
		t.Fatal("expected inventory item Fertilize to fail when SavePlot fails")
	}
	gotInv, err := invs.FindByCharacterID(ctx, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotInv.Quantity("item-130") != 1 {
		t.Fatalf("inventory item Fertilize failure lost inventory item: qty=%d", gotInv.Quantity("item-130"))
	}

	// 5. Exact-balance gold Fertilize succeeds (150G for rice_bran -> 0G remaining).
	plots.failSave = false
	if _, err := svc.Fertilize(ctx, actor.ID, "rice_bran"); err != nil {
		t.Fatalf("exact-balance Fertilize failed: %v", err)
	}
	gotChar, err = chars.FindByID(ctx, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotChar.Money != 0 {
		t.Fatalf("exact-balance Fertilize money = %d, want 0", gotChar.Money)
	}
}

func TestPlantationNamedChoicesHarvestAfterReload_Integration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	db := database.OpenTestDB(t)
	repos := newPlantationRepos(t, db)
	now := time.Now()
	svc := repos.service(t, repos.plots,
		plantation.WithNow(func() time.Time { return now }),
		plantation.WithRNG(&mockRNG{values: []int{99, 1, 0, 0, 99, 0}}))
	actor := repos.actor(ctx, t, 250)

	if _, err := svc.Sow(ctx, actor.ID, " 赤の種 "); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Fertilize(ctx, actor.ID, " 骨粉 "); err != nil {
		t.Fatal(err)
	}
	plot, err := repos.plots.GetPlot(ctx, actor.ID)
	if err != nil || plot.SeedID != "red" || plot.FertilizerID == nil || *plot.FertilizerID != "bone_meal" {
		t.Fatalf("stored plot = %+v, %v; want red with bone_meal", plot, err)
	}

	now = now.Add(48 * time.Hour)
	if _, err := svc.Harvest(ctx, actor.ID); err != nil {
		t.Fatal(err)
	}
	dep, err := repos.depots.FindByCharacterID(ctx, actor.ID)
	if err != nil || len(dep.Items) != 2 || dep.Items[0].DefinitionID != "item-016" || dep.Items[1].DefinitionID != "item-002" {
		t.Fatalf("reloaded depot = %+v, %v; want item-016 then item-002", dep.Items, err)
	}
	if _, err := repos.plots.GetPlot(ctx, actor.ID); !errors.Is(err, plantation.ErrPlotNotFound) {
		t.Fatalf("harvested plot remains: %v", err)
	}
}
