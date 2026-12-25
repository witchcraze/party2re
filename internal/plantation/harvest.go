package plantation

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
)

// Harvest collects the matured crop, evaluates wither and yield bonuses, and deposits harvested items into Depot.
func (s *Service) Harvest(ctx context.Context, characterID string) (HarvestResult, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return HarvestResult{}, ErrInvalidCharacterID
	}

	var res HarvestResult
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		// Rank 2: Lock Character
		char, err := s.characters.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}

		// Rank 5: Lock Depot
		dep, err := depot.FindOrCreate(txCtx, s.depots, char)
		if err != nil {
			return err
		}

		// Rank 8: Lock Plantation Plot
		plot, err := s.plots.GetPlotForUpdate(txCtx, characterID)
		if err != nil {
			if errors.Is(err, ErrPlotNotFound) {
				return ErrNoActivePlot
			}
			return err
		}

		now := s.now()
		if now.Before(plot.MaturesAt) {
			return ErrCropNotMatured
		}

		seed, ok := FindSeedByID(plot.SeedID)
		if !ok {
			return ErrInvalidSeedID
		}

		fert := GetDefaultFertilizer()
		if plot.FertilizerID != nil {
			if f, found := FindFertilizerByID(*plot.FertilizerID); found {
				fert = f
			}
		}

		// Check Wither failure rate: $ferts[$plant_fert][3] >= rand(100)
		witherRoll := s.rng.Intn(100)
		if witherRoll < fert.WitherRate {
			if err := s.plots.DeletePlot(txCtx, characterID); err != nil {
				return fmt.Errorf("delete plantation plot: %w", err)
			}
			res = HarvestResult{
				Withered: true,
				SeedName: seed.Name,
			}
			return nil
		}

		// Determine yield count: 1 + int(rand(fert.YieldBonus + 1))
		yieldCount := 1
		if fert.YieldBonus > 0 {
			yieldCount += s.rng.Intn(fert.YieldBonus + 1)
		}

		high, low := make(map[string]int), make(map[string]int)
		for range yieldCount {
			group, itemNo, spread := low, seed.LowBase, seed.LowRand
			if s.rng.Intn(100) < seed.HighRate+fert.ProbBonus {
				group, itemNo, spread = high, seed.HighBase, seed.HighRand
			}
			if spread > 0 {
				itemNo += s.rng.Intn(spread)
			}
			group[fmt.Sprintf("item-%03d", itemNo)]++
		}

		// getSeed sends every high item before the low ones, each by item number.
		var yields []HarvestYield
		for _, group := range []map[string]int{high, low} {
			for _, itemID := range slices.Sorted(maps.Keys(group)) {
				inst, err := coreitem.NewInstance(itemID, group[itemID])
				if err != nil {
					return fmt.Errorf("create harvested item instance: %w", err)
				}
				dep.Deliver(inst)
				name := itemID
				if def, err := s.items.FindByID(itemID); err == nil {
					name = def.Name
				}
				yields = append(yields, HarvestYield{ItemID: itemID, ItemName: name, Quantity: group[itemID]})
			}
		}

		if err := s.depots.Save(txCtx, dep); err != nil {
			return fmt.Errorf("save depot: %w", err)
		}

		if err := s.plots.DeletePlot(txCtx, characterID); err != nil {
			return fmt.Errorf("delete plantation plot: %w", err)
		}

		res = HarvestResult{
			Withered: false,
			Yields:   yields,
		}
		return nil
	})
	if err != nil {
		return HarvestResult{}, err
	}

	return res, nil
}
