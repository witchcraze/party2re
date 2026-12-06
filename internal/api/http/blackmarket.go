package http

import (
	"context"

	"github.com/witchcraze/party2re/internal/blackmarket"
)

// BlackMarketService defines the black market observation, commands and retained NPC reads.
type BlackMarketService interface {
	GetStatus(ctx context.Context, characterID string) (*blackmarket.Status, error)
	SacrificeItem(ctx context.Context, characterID string, itemInstanceID string) (*blackmarket.SacrificeResult, error)
	TradePrize(ctx context.Context, characterID string, prizeID string) (*blackmarket.TradeResult, error)
}
