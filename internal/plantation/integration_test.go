package plantation_test

import (
	"context"
	"errors"
	"testing"
	"time"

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

func TestPlantationRollbackOnPlotSaveFailure_Integration(t *testing.T) {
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
	depots, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	basePlots, err := database.NewPlantationRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	itemDefs, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}

	txProvider := database.NewTransactionProvider(db)
	txRunner := txtest.NewEconomy(t, chars, invs, txProvider)
	plots := &failingPlotRepo{PlantationRepository: basePlots}

	svc, err := plantation.NewService(
		chars, invs, depots, plots, itemDefs,
		plantation.WithTransactionProvider(txProvider),
		plantation.WithTransactionRunner(txRunner),
	)
	if err != nil {
		t.Fatal(err)
	}

	actor, err := database.CreateTestCharacterWithFunds(ctx, db, "PlantRB", 200)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cleanupCancel()
		if err := chars.Delete(cleanupCtx, actor.ID); err != nil {
			t.Error(err)
		}
	})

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
