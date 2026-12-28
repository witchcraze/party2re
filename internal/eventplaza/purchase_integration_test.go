package eventplaza_test

import (
	"context"
	"errors"
	"testing"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/eventplaza"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
)

type emptyPresenceTracker struct{ eventplaza.PresenceTracker }

func (emptyPresenceTracker) Rows(context.Context) ([]eventplaza.Presence, error) { return nil, nil }

type failingRecorder struct{ err error }

func (r failingRecorder) RecordHeldItems(context.Context, string, coreinventory.Inventory, ...map[string]string) ([]string, error) {
	return nil, r.err
}

// newPurchaseFixture returns a service, the buyer and a gold/bought-item reader.
func newPurchaseFixture(t *testing.T, money int, opts ...eventplaza.Option) (*eventplaza.Service, string, func() (int, int)) {
	t.Helper()
	db := database.OpenTestDB(t)
	ctx := context.Background()
	char, err := database.CreateTestCharacterWithFunds(ctx, db, "Bazaar_"+t.Name(), money)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, char)
	characters, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	inventories, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depots, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	opts = append(opts, eventplaza.WithTransactionProvider(database.NewTransactionProvider(db)), eventplaza.WithDepotRepository(depots))
	svc, err := eventplaza.NewService(emptyPresenceTracker{}, func(context.Context) (int, error) { return eventplaza.Tier1Threshold, nil }, characters, inventories, append([]eventplaza.Option{tradetest.EventPlaza()}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return svc, char.ID, func() (gold, items int) {
		c, err := characters.FindByID(ctx, char.ID)
		if err != nil {
			t.Fatal(err)
		}
		inv, err := inventories.FindByCharacterID(ctx, char.ID)
		if err != nil {
			t.Fatal(err)
		}
		dep, err := depots.FindByCharacterID(ctx, char.ID)
		if err != nil {
			t.Fatal(err)
		}
		return c.Money, inv.Quantity(bazaarItem) + dep.Quantity(bazaarItem)
	}
}

const (
	bazaarItem  = "item-072"
	bazaarPrice = 2400
)

func TestPurchaseBazaarItemConcurrentConservesAssets(t *testing.T) {
	const affordable = 20
	svc, charID, assets := newPurchaseFixture(t, affordable*bazaarPrice)
	cfg := testutil.GetStressConfig()
	res := testutil.RunConcurrentStressTest(t, cfg, func(int, int) error {
		_, err := svc.PurchaseBazaarItem(context.Background(), charID, bazaarItem)
		return err
	})
	if res.Deadlocks != 0 || res.Successes != affordable {
		t.Fatalf("purchases = %+v, want %d successes and no deadlocks", res, affordable)
	}
	if gold, items := assets(); gold != 0 || items != affordable {
		t.Fatalf("gold=%d items=%d, want 0/%d", gold, items, affordable)
	}
}

func TestPurchaseBazaarItemRollsBack(t *testing.T) {
	recordErr := errors.New("collection unavailable")
	svc, charID, assets := newPurchaseFixture(t, bazaarPrice, eventplaza.WithCollectionRecorder(failingRecorder{recordErr}))
	if _, err := svc.PurchaseBazaarItem(context.Background(), charID, bazaarItem); !errors.Is(err, recordErr) {
		t.Fatalf("purchase error = %v, want %v", err, recordErr)
	}
	if gold, items := assets(); gold != bazaarPrice || items != 0 {
		t.Fatalf("rollback left gold=%d items=%d", gold, items)
	}
}
