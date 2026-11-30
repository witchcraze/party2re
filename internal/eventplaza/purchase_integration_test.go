package eventplaza_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/eventplaza"
	"github.com/witchcraze/party2re/internal/testutil"
)

type tierOnePlaza struct {
	eventplaza.PresenceTracker
	visits atomic.Int64
}

func (p *tierOnePlaza) Visit(context.Context, string, time.Time) (eventplaza.PresenceSnapshot, error) {
	p.visits.Add(1)
	return eventplaza.PresenceSnapshot{Stored: eventplaza.Tier1Threshold}, nil
}

type failingRecorder struct{ err error }

func (r failingRecorder) RecordItemDiscovered(context.Context, string, string, string, string) error {
	return r.err
}

// newPurchaseFixture returns a tier-1 service, its visit counter, the buyer and a gold/bought-item reader.
func newPurchaseFixture(t *testing.T, money int, opts ...eventplaza.Option) (*eventplaza.Service, *tierOnePlaza, string, func() (int, int)) {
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
	plaza := &tierOnePlaza{}
	opts = append(opts, eventplaza.WithTransactionProvider(database.NewTransactionProvider(db)), eventplaza.WithDepotRepository(depots))
	svc, err := eventplaza.NewService(plaza, characters, inventories, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return svc, plaza, char.ID, func() (gold, items int) {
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
	svc, plaza, charID, assets := newPurchaseFixture(t, affordable*bazaarPrice)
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
	if plaza.visits.Load() != res.TotalOps {
		t.Fatalf("visits=%d, want one per request (%d)", plaza.visits.Load(), res.TotalOps)
	}
}

func TestPurchaseBazaarItemRollbackKeepsVisit(t *testing.T) {
	recordErr := errors.New("collection unavailable")
	svc, plaza, charID, assets := newPurchaseFixture(t, bazaarPrice, eventplaza.WithCollectionRecorder(failingRecorder{recordErr}))
	if _, err := svc.PurchaseBazaarItem(context.Background(), charID, bazaarItem); !errors.Is(err, recordErr) {
		t.Fatalf("purchase error = %v, want %v", err, recordErr)
	}
	if gold, items := assets(); gold != bazaarPrice || items != 0 {
		t.Fatalf("rollback left gold=%d items=%d", gold, items)
	}
	if plaza.visits.Load() != 1 {
		t.Fatalf("visits=%d, want the request visit before rollback", plaza.visits.Load())
	}
}
