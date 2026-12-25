package plantation

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

// RNG represents a random number generator for plantation outcomes.
type RNG interface {
	Intn(n int) int
}

type defaultRNG struct{}

func (defaultRNG) Intn(n int) int {
	if n <= 0 {
		return 0
	}
	return rand.IntN(n)
}

// CharacterRepository defines required character operations.
type CharacterRepository interface {
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
}

// InventoryRepository defines required inventory operations.
type InventoryRepository interface {
	FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error)
}

// DepotRepository defines required depot operations.
type DepotRepository interface {
	FindByCharacterID(ctx context.Context, characterID string) (depot.Depot, error)
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error)
	Save(ctx context.Context, dep depot.Depot) error
}

// Repository defines storage operations for plantation plots.
type Repository interface {
	GetPlot(ctx context.Context, characterID string) (Plot, error)
	GetPlotForUpdate(ctx context.Context, characterID string) (Plot, error)
	SavePlot(ctx context.Context, plot Plot) error
	DeletePlot(ctx context.Context, characterID string) error
}

// TransactionProvider defines ambient transaction execution.
type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(txCtx context.Context) error) error
}

// Service coordinates plantation operations.
type Service struct {
	characters  CharacterRepository
	inventories InventoryRepository
	depots      DepotRepository
	plots       Repository
	items       coreitem.DefinitionProvider
	txProvider  TransactionProvider
	txRunner    economy.TransactionRunner
	now         func() time.Time
	rng         RNG
}

// Option configures Service.
type Option func(*Service)

// WithTransactionProvider sets the transaction provider.
func WithTransactionProvider(txProvider TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = txProvider
	}
}

// WithTransactionRunner sets the economy transaction runner for single-character wallet/inventory mutations.
func WithTransactionRunner(txRunner economy.TransactionRunner) Option {
	return func(s *Service) {
		s.txRunner = txRunner
	}
}

// NewService constructs a new plantation Service.
func NewService(
	characters CharacterRepository,
	inventories InventoryRepository,
	depots DepotRepository,
	plots Repository,
	items coreitem.DefinitionProvider,
	opts ...Option,
) (*Service, error) {
	if characters == nil {
		return nil, errors.New("characters repository is nil")
	}
	if inventories == nil {
		return nil, errors.New("inventories repository is nil")
	}
	if depots == nil {
		return nil, errors.New("depots repository is nil")
	}
	if plots == nil {
		return nil, errors.New("plantation repository is nil")
	}
	if items == nil {
		return nil, errors.New("item definition provider is nil")
	}

	s := &Service{
		characters:  characters,
		inventories: inventories,
		depots:      depots,
		plots:       plots,
		items:       items,
		now:         time.Now,
		rng:         defaultRNG{},
	}

	for _, opt := range opts {
		opt(s)
	}
	if s.txProvider == nil {
		return nil, errors.New("transaction provider is nil")
	}
	if s.txRunner == nil {
		return nil, errors.New("transaction runner is nil")
	}

	return s, nil
}

// GetStatus returns the current plantation status for a character.
func (s *Service) GetStatus(ctx context.Context, characterID string) (StatusResponse, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return StatusResponse{}, ErrInvalidCharacterID
	}

	plot, err := s.plots.GetPlot(ctx, characterID)
	if err != nil && !errors.Is(err, ErrPlotNotFound) {
		return StatusResponse{}, err
	}

	status := StatusNone
	var plotPtr *Plot
	if err == nil {
		plotPtr = &plot
		now := s.now()
		if now.Before(plot.MaturesAt) {
			status = StatusGrowing
		} else {
			status = StatusReady
		}
	}

	ferts, err := s.usableFertilizers(ctx, characterID)
	if err != nil {
		return StatusResponse{}, err
	}
	return StatusResponse{
		Plot:        plotPtr,
		Status:      status,
		Seeds:       AllSeeds(),
		Fertilizers: ferts,
	}, nil
}

// usableFertilizers lists gold fertilizers and the item fertilizers the
// character holds in the Depot or Inventory; legacy hides the others.
func (s *Service) usableFertilizers(ctx context.Context, characterID string) ([]Fertilizer, error) {
	inv, err := s.inventories.FindByCharacterID(ctx, characterID)
	if err != nil {
		return nil, err
	}
	dep, err := s.depots.FindByCharacterID(ctx, characterID)
	if err != nil && !errors.Is(err, depot.ErrNotFound) {
		return nil, err
	}
	out := []Fertilizer{}
	for _, f := range AllFertilizers() {
		if f.IsItem {
			if _, err := depot.ResolveItem(&inv, &dep, depot.QueryByDefinitionID(f.ItemID), depot.PriorityDepotFirst); err != nil {
				continue
			}
		}
		out = append(out, f)
	}
	return out, nil
}

func mapEconomyError(err error) error {
	if errors.Is(err, economy.ErrInsufficientGold) {
		return ErrInsufficientGold
	}
	if errors.Is(err, economy.ErrCharacterNotFound) {
		return corecharacter.ErrNotFound
	}
	if errors.Is(err, economy.ErrInvalidCharacterID) {
		return ErrInvalidCharacterID
	}
	return err
}

// Sow seeds a plot for the character after deducting seed purchase cost.
// Transaction: ExecuteTransaction
// Lock Order: characters(2) -> plantation_plots(8)
func (s *Service) Sow(ctx context.Context, characterID string, seedID string) (SowResult, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return SowResult{}, ErrInvalidCharacterID
	}

	seed, ok := FindSeed(seedID)
	if !ok {
		return SowResult{}, ErrInvalidSeedID
	}

	var res SowResult
	_, err := s.txRunner.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID: characterID,
	}, func(tc *economy.TxContext) error {
		// Rank 8: Lock Plantation Plot (Rank 2 character already locked by ExecuteTransaction)
		_, err := s.plots.GetPlotForUpdate(tc, characterID)
		if err == nil {
			return ErrPlotAlreadySown
		}
		if !errors.Is(err, ErrPlotNotFound) {
			return err
		}

		if err := tc.Character.DeductMoney(seed.Price); err != nil {
			return ErrInsufficientGold
		}

		now := s.now()
		maturesAt := timer.NextMidnightJST(now)
		plot := Plot{
			CharacterID: characterID,
			SeedID:      seed.ID,
			SownAt:      now,
			MaturesAt:   maturesAt,
			CreatedAt:   now,
			UpdatedAt:   now,
		}

		if err := s.plots.SavePlot(tc, plot); err != nil {
			return fmt.Errorf("save plantation plot: %w", err)
		}

		res = SowResult{
			Plot:     plot,
			SeedName: seed.Name,
		}
		return nil
	})
	if err != nil {
		return SowResult{}, mapEconomyError(err)
	}

	return res, nil
}

// Fertilize applies fertilizer to an existing plot.
// Transaction: ExecuteTransaction
// Lock Order: characters(2) -> [inventory_items(3) -> character_depots(5)] -> plantation_plots(8)
func (s *Service) Fertilize(ctx context.Context, characterID string, fertilizerID string) (FertilizeResult, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return FertilizeResult{}, ErrInvalidCharacterID
	}

	fert, ok := FindFertilizer(fertilizerID)
	if !ok || fert.ID == "none" {
		return FertilizeResult{}, ErrInvalidFertilizerID
	}

	var res FertilizeResult
	_, err := s.txRunner.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID:   characterID,
		LockInventory: fert.IsItem,
	}, func(tc *economy.TxContext) error {
		var dep depot.Depot
		if fert.IsItem {
			// Rank 5: Lock Depot (Rank 2 character and Rank 3 inventory already locked by ExecuteTransaction)
			var err error
			dep, err = depot.FindOrCreate(tc, s.depots, tc.Character)
			if err != nil {
				return err
			}
		}

		// Rank 8: Lock Plantation Plot
		plot, err := s.plots.GetPlotForUpdate(tc, characterID)
		if err != nil {
			if errors.Is(err, ErrPlotNotFound) {
				return ErrNoActivePlot
			}
			return err
		}

		if plot.FertilizerID != nil {
			appliedName := *plot.FertilizerID
			if applied, ok := FindFertilizer(*plot.FertilizerID); ok {
				appliedName = applied.Name
			}
			return FertilizerAppliedError{Name: appliedName}
		}

		if !fert.IsItem {
			if err := tc.Character.DeductMoney(fert.Price); err != nil {
				return ErrInsufficientGold
			}
		} else {
			// Item consumed from Depot first, then Inventory (legacy parity).
			// Inventory consumption mutates tc.Inventory and is saved by ExecuteTransaction.
			consumed, err := depot.ConsumeItem(&tc.Inventory, &dep, depot.QueryByDefinitionID(fert.ItemID), depot.PriorityDepotFirst, 1)
			if err != nil {
				if errors.Is(err, depot.ErrItemNotFound) {
					return ErrMissingFertilizerItem
				}
				return fmt.Errorf("consume fertilizer: %w", err)
			}
			if consumed.Location == depot.LocationDepot {
				if err := s.depots.Save(tc, dep); err != nil {
					return fmt.Errorf("save fertilizer consumption: %w", err)
				}
			}
		}

		plot.FertilizerID = &fert.ID
		plot.UpdatedAt = s.now()
		if err := s.plots.SavePlot(tc, plot); err != nil {
			return fmt.Errorf("save plantation plot: %w", err)
		}

		res = FertilizeResult{
			Plot:           plot,
			FertilizerName: fert.Name,
		}
		return nil
	})
	if err != nil {
		return FertilizeResult{}, mapEconomyError(err)
	}

	return res, nil
}
