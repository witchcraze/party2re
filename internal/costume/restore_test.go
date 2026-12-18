package costume_test

import (
	"context"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil"
)

// restoreContract: restore only while the applied value is current; previous nil clears.
func restoreContract(t *testing.T, repo costume.Repository) {
	t.Helper()
	ctx := context.Background()
	char := "restore-" + id.New()
	t.Cleanup(func() {
		if err := repo.ClearActiveCostume(ctx, char); err != nil {
			t.Errorf("cleanup ClearActiveCostume %s: %v", char, err)
		}
	})
	now := time.Now().UTC().Truncate(time.Second)
	prev := costume.ActiveCostume{CharacterID: char, ItemNo: 44, ItemName: "prev", Icon: "a", RentedAt: now}
	applied := costume.ActiveCostume{CharacterID: char, ItemNo: 58, ItemName: "book", Icon: "b", RentedAt: now}
	newer := costume.ActiveCostume{CharacterID: char, ItemNo: 45, ItemName: "newer", Icon: "c", RentedAt: now}
	save := func(c costume.ActiveCostume) {
		if err := repo.SaveActiveCostume(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	get := func() *costume.ActiveCostume {
		c, err := repo.GetActiveCostume(ctx, char)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	save(prev)
	save(applied)
	if ok, err := repo.RestoreActiveCostume(ctx, applied, &prev); err != nil || !ok {
		t.Fatalf("restore current: %v %v", ok, err)
	}
	if got := get(); got == nil || got.ItemNo != prev.ItemNo || got.Icon != prev.Icon {
		t.Fatalf("previous not restored: %+v", got)
	}

	save(applied)
	save(newer) // a later writer
	if ok, err := repo.RestoreActiveCostume(ctx, applied, &prev); err != nil || ok {
		t.Fatalf("restore over newer: %v %v", ok, err)
	}
	if got := get(); got == nil || got.ItemNo != newer.ItemNo {
		t.Fatalf("newer overwritten: %+v", got)
	}

	save(applied)
	if ok, err := repo.RestoreActiveCostume(ctx, applied, nil); err != nil || !ok || get() != nil {
		t.Fatalf("nil previous must clear: %v %v", ok, err)
	}
	if ok, err := repo.RestoreActiveCostume(ctx, applied, &prev); err != nil || ok || get() != nil {
		t.Fatalf("a reset must not be revived: %v %v", ok, err)
	}

	// Undoing a reset: restores previous only while still absent.
	cleared := costume.ActiveCostume{CharacterID: char}
	save(prev)
	if err := repo.ClearActiveCostume(ctx, char); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.RestoreActiveCostume(ctx, cleared, &prev); err != nil || !ok {
		t.Fatalf("restore cleared: %v %v", ok, err)
	}
	if got := get(); got == nil || got.ItemNo != prev.ItemNo || got.Icon != prev.Icon {
		t.Fatalf("previous not restored after reset: %+v", got)
	}

	if err := repo.ClearActiveCostume(ctx, char); err != nil {
		t.Fatal(err)
	}
	save(newer) // a later writer after reset
	if ok, err := repo.RestoreActiveCostume(ctx, cleared, &prev); err != nil || ok {
		t.Fatalf("restore reset over newer: %v %v", ok, err)
	}
	if got := get(); got == nil || got.ItemNo != newer.ItemNo {
		t.Fatalf("newer overwritten by reset undo: %+v", got)
	}

	// Undoing a reset with nil previous succeeds only while absent.
	if ok, err := repo.RestoreActiveCostume(ctx, cleared, nil); err != nil || ok {
		t.Fatalf("restore cleared/nil over newer: %v %v", ok, err)
	}
	if err := repo.ClearActiveCostume(ctx, char); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.RestoreActiveCostume(ctx, cleared, nil); err != nil || !ok || get() != nil {
		t.Fatalf("restore cleared/nil while absent: %v %v", ok, err)
	}
}

func TestMemoryCostumeRepository_RestoreActiveCostume(t *testing.T) {
	restoreContract(t, costume.NewMemoryCostumeRepository())
}

func TestValkeyCostumeRepository_RestoreActiveCostume(t *testing.T) {
	client := testutil.OpenValkey(t)
	restoreContract(t, costume.NewValkeyCostumeRepository(client))
}
