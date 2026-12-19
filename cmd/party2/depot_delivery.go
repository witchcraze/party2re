package main

import (
	"context"

	"github.com/witchcraze/party2re/internal/depot"
)

type storeDelivery struct{ depot.Delivery }

func (d storeDelivery) HoldPayment(ctx context.Context, recipient, buyer string, amount int) error {
	return d.HoldGold(ctx, recipient, buyer, amount, depot.RemittanceStorePayment)
}

type fleaMarketDelivery struct{ depot.Delivery }

func (d fleaMarketDelivery) HoldPayment(ctx context.Context, recipient, buyer string, amount int) error {
	return d.HoldGold(ctx, recipient, buyer, amount, depot.RemittanceFleaMarketPayment)
}

type pvpPrizeRemitter struct{ depot.Delivery }

func (d pvpPrizeRemitter) HoldPrize(ctx context.Context, recipient, arena string, amount int) error {
	return d.HoldGold(ctx, recipient, arena, amount, depot.RemittancePvPPrize)
}
