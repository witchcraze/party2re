package casino

import (
	"context"
	_ "embed"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

var (
	ErrPrizeNotFound = errors.New("casino prize not found")
	ErrInvalidCount  = errors.New("exchange count must be positive")
)

type Prize struct {
	CostCoins int64  `json:"cost_coins"`
	ItemID    string `json:"item_id"`
	ItemName  string `json:"item_name"`
	Category  int    `json:"category"` // 1: weapon, 2: armor, 3: consumable
}

//go:embed prizes.json
var defaultPrizesData []byte

var prizeCatalog = mustLoadPrizes()

func mustLoadPrizes() []Prize {
	items, err := item.DefaultCatalog()
	if err != nil {
		panic(fmt.Sprintf("casino: load item catalog for prizes: %v", err))
	}
	prizes, err := loadPrizes(defaultPrizesData, items)
	if err != nil {
		panic(fmt.Sprintf("casino: %v", err))
	}
	return prizes
}

// loadPrizes takes names and categories from the item catalog. Players pick a
// prize by its cost, so costs are unique (party2/lib/casino.cgi:44).
func loadPrizes(data []byte, items *item.Catalog) ([]Prize, error) {
	var rows []struct {
		CostCoins int64  `json:"cost_coins"`
		ItemID    string `json:"item_id"`
	}
	if err := jsonv2.Unmarshal(data, &rows, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("decode prize catalog: %w", err)
	}
	if len(rows) == 0 {
		return nil, errors.New("prize catalog is empty")
	}
	prizes := make([]Prize, 0, len(rows))
	costs := make(map[int64]bool, len(rows))
	for _, row := range rows {
		if row.CostCoins <= 0 || costs[row.CostCoins] {
			return nil, fmt.Errorf("prize cost %d is not positive or is duplicated", row.CostCoins)
		}
		costs[row.CostCoins] = true
		def, err := items.FindByID(row.ItemID)
		if err != nil {
			return nil, fmt.Errorf("prize for %d coins, item %q: %w", row.CostCoins, row.ItemID, err)
		}
		prizes = append(prizes, Prize{CostCoins: row.CostCoins, ItemID: def.ID, ItemName: def.Name, Category: def.LegacyHandKind()})
	}
	return prizes, nil
}

// GetPrizes returns a copy of all available casino prizes.
func GetPrizes() []Prize {
	return slices.Clone(prizeCatalog)
}

// GetPrizeByCost returns the prize associated with the given coin cost.
func GetPrizeByCost(cost int64) (Prize, error) {
	for _, p := range prizeCatalog {
		if p.CostCoins == cost {
			return p, nil
		}
	}
	return Prize{}, fmt.Errorf("%w: cost %d", ErrPrizeNotFound, cost)
}

type PrizeExchangeResult struct {
	Prize              Prize `json:"prize"`
	Count              int   `json:"count"`
	TotalCostCoins     int64 `json:"total_cost_coins"`
	TransferredToDepot bool  `json:"transferred_to_depot"`
	RemainingCoins     int64 `json:"remaining_coins"`
}

type DepotRepository interface {
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error)
	Save(ctx context.Context, dep depot.Depot) error
}

// ExchangePrize exchanges character's casino coins for prize items and sends them directly
// to the character's depot storage (party2/lib/casino.cgi:596-647).
func (s *Service) ExchangePrize(ctx context.Context, characterID string, costCoins int64, count int) (PrizeExchangeResult, error) {
	if characterID == "" {
		return PrizeExchangeResult{}, ErrInvalidCharacterID
	}
	if count <= 0 {
		return PrizeExchangeResult{}, ErrInvalidCount
	}
	prize, err := GetPrizeByCost(costCoins)
	if err != nil {
		return PrizeExchangeResult{}, err
	}
	if s.depotRepo == nil {
		return PrizeExchangeResult{}, errors.New("depot repository is required for prize exchange")
	}
	if s.charRepo == nil {
		return PrizeExchangeResult{}, errors.New("character repository is required")
	}

	totalCostInt, err := economy.SafeMultiply(int(prize.CostCoins), count)
	if err != nil {
		return PrizeExchangeResult{}, ErrCoinOverflow
	}
	totalCost := int64(totalCostInt)
	var remainingCoins int64

	err = s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		char, err := s.charRepo.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}
		if err := s.checkMutation(txCtx, characterID); err != nil {
			return err
		}

		dep, err := depot.FindOrCreate(txCtx, s.depotRepo, char)
		if err != nil {
			return err
		}

		acc, err := s.repo.GetAccountForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}
		if acc.Coins < totalCost {
			return ErrInsufficientCoins
		}

		for i := 0; i < count; i++ {
			itemInst, err := item.NewInstance(prize.ItemID, 1)
			if err != nil {
				return fmt.Errorf("failed to create prize item instance %s: %w", prize.ItemID, err)
			}
			dep.Deliver(itemInst)
		}

		if err := s.depotRepo.Save(txCtx, dep); err != nil {
			return err
		}

		updatedAcc, err := s.repo.AdjustCoins(txCtx, characterID, -totalCost)
		if err != nil {
			return err
		}
		remainingCoins = updatedAcc.Coins
		return nil
	})
	if err != nil {
		return PrizeExchangeResult{}, err
	}

	return PrizeExchangeResult{
		Prize:              prize,
		Count:              count,
		TotalCostCoins:     totalCost,
		TransferredToDepot: true,
		RemainingCoins:     remainingCoins,
	}, nil
}
