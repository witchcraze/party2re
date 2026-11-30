package eventplaza

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
)

type failAfterTx struct{ err error }

func (p failAfterTx) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	if err := fn(ctx); err != nil {
		return err
	}
	return p.err
}

func visitMarker(store *mockSortedSetStore, name string) (time.Time, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	for member, score := range store.members {
		if strings.HasSuffix(member, ":"+name) {
			return time.Unix(int64(score), 0).UTC(), true
		}
	}
	return time.Time{}, false
}

// newVisitFixture seeds `others` distinct visitors and a buyer whose visit is
// stale by one minute, so each request's refresh is observable.
func newVisitFixture(t *testing.T, others, money int, opts ...Option) (*Service, *mockSortedSetStore, corecharacter.Character, *memoryCharacterRepo, *memoryInventoryRepo, time.Time) {
	t.Helper()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	store := newMockSortedSetStore()
	tracker := NewValkeyPresenceTracker(store.Client())
	crowd := make([]Presence, 0, others)
	for i := 0; i < others; i++ {
		crowd = append(crowd, Presence{fmt.Sprint("visitor-", i), now})
	}
	if len(crowd) > 0 {
		if err := tracker.AppendCrowd(context.Background(), crowd); err != nil {
			t.Fatal(err)
		}
	}
	characters, inventories := newMemoryCharacterRepo(), newMemoryInventoryRepo()
	char, err := corecharacter.New("Buyer")
	if err != nil {
		t.Fatal(err)
	}
	char.Money = money
	characters.characters[char.ID] = char
	opts = append([]Option{WithClock(&mockClock{now: now}), WithDepotRepository(newMemoryDepotRepo())}, opts...)
	svc, err := NewService(tracker, characters, inventories, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return svc, store, char, characters, inventories, now
}

func TestPurchaseSelectsMerchantBeforeVisitRefresh(t *testing.T) {
	svc, store, char, _, _, now := newVisitFixture(t, 9, 50000)
	if _, err := svc.PurchaseBazaarItem(context.Background(), char.ID, "item-072"); !errors.Is(err, ErrMerchantNotPresent) {
		t.Fatalf("first purchase = %v, want merchant absent from the 9-row snapshot", err)
	}
	if marker, ok := visitMarker(store, char.Name); !ok || !marker.Equal(now) {
		t.Fatalf("rejected request visit = %v/%v, want %v", marker, ok, now)
	}
	if _, err := svc.PurchaseBazaarItem(context.Background(), char.ID, "item-072"); err != nil {
		t.Fatalf("second purchase after the visit raised the count to 10: %v", err)
	}
}

func TestPurchaseRecordsVisitForEveryOutcome(t *testing.T) {
	for _, tc := range []struct {
		name      string
		money     int
		handFull  bool
		wantErr   error
		wantDepot bool
	}{
		{name: "inventory", money: 2400},
		{name: "depot", money: 2400, handFull: true, wantDepot: true},
		{name: "insufficient gold", money: 2399, wantErr: ErrInsufficientGold},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, store, char, characters, inventories, now := newVisitFixture(t, 10, tc.money)
			if tc.handFull {
				inv, _ := coreinventory.New(char.ID)
				held, _ := coreitem.NewInstance("item-081", 1)
				if err := inv.Add(held); err != nil {
					t.Fatal(err)
				}
				inventories.inventories[char.ID] = inv
			}
			res, err := svc.PurchaseBazaarItem(context.Background(), char.ID, "item-072")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("purchase error = %v, want %v", err, tc.wantErr)
			}
			if marker, ok := visitMarker(store, char.Name); !ok || !marker.Equal(now) {
				t.Fatalf("visit = %v/%v, want %v", marker, ok, now)
			}
			if tc.wantErr != nil {
				if characters.characters[char.ID].Money != tc.money {
					t.Fatal("rejected purchase charged gold")
				}
				return
			}
			if res.TransferredToDepot != tc.wantDepot || res.TotalPrice != 2400 || res.RemainingGold != tc.money-2400 {
				t.Fatalf("result = %+v", res)
			}
		})
	}
}

func TestPurchaseCommitFailureKeepsVisit(t *testing.T) {
	commitErr := errors.New("commit failed")
	svc, store, char, _, _, now := newVisitFixture(t, 10, 50000, WithTransactionProvider(failAfterTx{commitErr}))
	if _, err := svc.PurchaseBazaarItem(context.Background(), char.ID, "item-072"); !errors.Is(err, commitErr) {
		t.Fatalf("purchase error = %v, want %v", err, commitErr)
	}
	if marker, ok := visitMarker(store, char.Name); !ok || !marker.Equal(now) {
		t.Fatalf("visit = %v/%v, want the visit to survive the failed commit", marker, ok)
	}
}

func TestPurchaseVisitFailureRunsNoSQL(t *testing.T) {
	svc, store, char, characters, inventories, _ := newVisitFixture(t, 10, 50000)
	store.fail = "EXEC"
	if _, err := svc.PurchaseBazaarItem(context.Background(), char.ID, "item-072"); err == nil {
		t.Fatal("visit failure was ignored")
	}
	if characters.characters[char.ID].Money != 50000 || len(inventories.inventories[char.ID].Items) != 0 {
		t.Fatal("purchase ran after the visit failed")
	}
}
