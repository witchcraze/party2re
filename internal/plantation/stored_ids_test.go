package plantation_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/plantation"
)

func maturedPlot(seedID, fertilizerID string) plantation.Plot {
	return plantation.Plot{
		CharacterID: "c1", SeedID: seedID, FertilizerID: &fertilizerID,
		MaturesAt: time.Date(2026, 9, 12, 0, 0, 0, 0, time.UTC),
	}
}

// Decoy entries listed first are named after the IDs of the real ones.
func TestIDsWinOverCollidingNames(t *testing.T) {
	plantation.UseCatalog(t,
		[]plantation.Seed{
			{ID: "decoy", Name: "red", Price: 1, HighBase: 22, LowBase: 22},
			{ID: "red", Name: "赤の種", Price: 50, HighBase: 16, LowBase: 2},
		},
		[]plantation.Fertilizer{
			{ID: "decoy", Name: "lime", Price: 1, WitherRate: 100},
			{ID: "lime", Name: "石灰", Price: 200},
		})
	ctx := context.Background()
	svc, chars, _, _, plots := setupTestHarness(t, plantation.WithRNG(&mockRNG{}))
	chars.chars["c1"] = corecharacter.Character{ID: "c1", Money: 250}

	if res, err := svc.Sow(ctx, "c1", "red"); err != nil || res.Plot.SeedID != "red" {
		t.Fatalf("sow = %+v, %v", res, err)
	}
	if res, err := svc.Fertilize(ctx, "c1", "lime"); err != nil || *res.Plot.FertilizerID != "lime" {
		t.Fatalf("fertilize = %+v, %v", res, err)
	}
	var applied plantation.FertilizerAppliedError
	if _, err := svc.Fertilize(ctx, "c1", "lime"); !errors.As(err, &applied) || applied.Name != "石灰" {
		t.Fatalf("applied fertilizer err = %v, want 石灰", err)
	}
	plots.plots["c1"] = maturedPlot("red", "lime")
	res, err := svc.Harvest(ctx, "c1")
	if err != nil || res.Withered || len(res.Yields) != 1 || res.Yields[0].ItemID != "item-002" {
		t.Fatalf("harvest = %+v, %v; want item-002", res, err)
	}
}

func TestHarvestIgnoresStoredNames(t *testing.T) {
	ctx := context.Background()
	// A roll of 5 withers an unfertilized plot (10%) but never one with magic_powder (0%).
	svc, chars, _, _, plots := setupTestHarness(t, plantation.WithRNG(&mockRNG{values: []int{5}}))
	chars.chars["c1"] = corecharacter.Character{ID: "c1"}

	plots.plots["c1"] = maturedPlot("赤の種", "magic_powder")
	if _, err := svc.Harvest(ctx, "c1"); !errors.Is(err, plantation.ErrInvalidSeedID) {
		t.Fatalf("stored seed name err = %v, want ErrInvalidSeedID", err)
	}
	if _, ok := plots.plots["c1"]; !ok {
		t.Fatal("refused harvest cleared the plot")
	}
	plots.plots["c1"] = maturedPlot("red", "魔法の粉")
	if res, err := svc.Harvest(ctx, "c1"); err != nil || !res.Withered {
		t.Fatalf("stored fertilizer name took effect: %+v, %v", res, err)
	}
}

// getSeed sends the sorted high items, then the sorted low items (plantation.cgi:215-270).
func TestHarvestDeliversHighItemsFirst(t *testing.T) {
	// No wither, 4 extra draws, then low 003, high 018, low 002, high 016 and high 018 again.
	rng := &mockRNG{values: []int{50, 4, 99, 1, 0, 2, 99, 0, 0, 0, 0, 2}}
	svc, chars, _, depots, plots := setupTestHarness(t, plantation.WithRNG(rng))
	chars.chars["c1"] = corecharacter.Character{ID: "c1"}
	plots.plots["c1"] = maturedPlot("red", "superb")

	res, err := svc.Harvest(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	var yields, rows []string
	for _, y := range res.Yields {
		yields = append(yields, fmt.Sprintf("%s:%d", y.ItemID, y.Quantity))
	}
	for _, item := range depots.depots["c1"].Items {
		rows = append(rows, fmt.Sprintf("%s:%d", item.DefinitionID, item.Quantity))
	}
	const want = "[item-016:1 item-018:2 item-002:1 item-003:1]"
	if fmt.Sprint(yields) != want || fmt.Sprint(rows) != want {
		t.Fatalf("yields = %v, depot = %v, want %s", yields, rows, want)
	}
}
