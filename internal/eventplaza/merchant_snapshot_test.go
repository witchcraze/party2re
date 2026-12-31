package eventplaza

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"testing"
	"time"
)

// Visitors stored elsewhere and the crowd select the merchant together, and an
// observation changes neither.
func TestVisitorsAndCrowdSelectTheMerchant(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	for count, want := range map[int]int{4: 0, 9: 0, 10: 1, 19: 1, 20: 2, 29: 2, 30: 3} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			store := newMockSortedSetStore()
			tracker := newTestTracker(t, store.Client())
			// One of the four crowd rows has expired: it still counts but is not shown.
			if err := tracker.AppendCrowd(ctx, []Presence{{Name: "a", Marker: now}, {Name: "b", Marker: now}, {Name: "c", Marker: now}, {Name: "gone", Marker: now.Add(-time.Hour)}}); err != nil {
				t.Fatal(err)
			}
			visitors := func(context.Context) (int, error) { return count - 4, nil }
			svc, err := NewService(tracker, visitors, newMemoryCharacterRepo(), newMemoryInventoryRepo(), withStubs, WithClock(&mockClock{now: now}), WithTransactionProvider(noopTxProvider{}))
			if err != nil {
				t.Fatal(err)
			}
			before := maps.Clone(store.members)
			plaza, err := svc.Observe(ctx)
			if err != nil || plaza.Tier != want || len(plaza.Crowd) != 3 || (len(plaza.Goods) > 0) != (want > 0) {
				t.Fatalf("plaza = %+v, %v; want tier %d", plaza, err, want)
			}
			for _, item := range plaza.Goods {
				if item.Tier != want {
					t.Fatalf("wrong catalog item: %+v", item)
				}
			}
			if !maps.Equal(before, store.members) {
				t.Fatal("observation wrote")
			}
			if _, tier, left := visitPlaza(t, svc, store); tier != want || left != 3+min(want, 1) {
				t.Fatalf("visit: tier=%d left=%d", tier, left)
			}
			// The merchant's own row is not a crowd guest.
			if plaza, err = svc.Observe(ctx); err != nil || len(plaza.Crowd) != 3 {
				t.Fatalf("after the visit: %+v, %v", plaza, err)
			}
		})
	}
}

func TestVisitorCountFailure(t *testing.T) {
	down := errors.New("down")
	store := newMockSortedSetStore()
	svc, err := NewService(newTestTracker(t, store.Client()), func(context.Context) (int, error) { return 0, down },
		newMemoryCharacterRepo(), newMemoryInventoryRepo(), withStubs, WithTransactionProvider(noopTxProvider{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Visit(context.Background()); !errors.Is(err, down) {
		t.Fatalf("visit = %v", err)
	}
	if _, err := svc.Observe(context.Background()); !errors.Is(err, down) {
		t.Fatalf("observe = %v", err)
	}
}
