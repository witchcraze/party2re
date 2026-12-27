package database

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestDepotRepositoryNilDB(t *testing.T) {
	if _, err := NewDepotRepository(nil); err == nil {
		t.Fatal("NewDepotRepository(nil) expected error, got nil")
	}
}

func TestDepotRepositoryPreservesItemOrder(t *testing.T) {
	db := OpenTestDB(t)
	ctx := context.Background()
	actor, err := CreateTestCharacter(ctx, db, "Depot order")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	items := []item.Instance{
		{ID: actor.ID[:30] + "ff", DefinitionID: "weapon-01", Quantity: 1, EnhancementLevel: 6},
		{ID: actor.ID[:30] + "bb", DefinitionID: "armor-02", Quantity: 1},
		{ID: actor.ID[:30] + "aa", DefinitionID: "item-001", Quantity: 8},
	}
	dep, err := CreateTestDepot(ctx, db, actor.ID, 0, items)
	if err != nil {
		t.Fatal(err)
	}
	assertOrder := func(want []item.Instance) {
		t.Helper()
		got, err := repo.FindByCharacterID(ctx, actor.ID)
		if err != nil || !reflect.DeepEqual(got.Items, want) {
			t.Fatalf("public reload: %+v, error=%v, want=%+v", got.Items, err, want)
		}
		if err := RunInTx(ctx, db, func(txCtx context.Context) error {
			got, err := repo.FindByCharacterIDForUpdate(txCtx, actor.ID)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(got.Items, want) {
				t.Errorf("locked reload: %+v, want=%+v", got.Items, want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	assertOrder(items)
	slices.Reverse(dep.Items)
	if err := repo.Save(ctx, dep); err != nil {
		t.Fatal(err)
	}
	assertOrder(dep.Items)
	// Replacing an existing depot with an unsorted multi-kind slice (including kind-3 shield item-071)
	// must not implicitly sort on Save or reload.
	unsorted := []item.Instance{
		{ID: actor.ID[:30] + "aa", DefinitionID: "item-071", Quantity: 1},
		{ID: actor.ID[:30] + "bb", DefinitionID: "item-001", Quantity: 8},
		{ID: actor.ID[:30] + "cc", DefinitionID: "armor-02", Quantity: 1},
		{ID: actor.ID[:30] + "dd", DefinitionID: "armor-01", Quantity: 1, EnhancementLevel: 2},
		{ID: actor.ID[:30] + "ee", DefinitionID: "weapon-02", Quantity: 1},
		{ID: actor.ID[:30] + "ff", DefinitionID: "weapon-01", Quantity: 1, EnhancementLevel: 6},
	}
	dep.Items = slices.Clone(unsorted)
	if err := repo.Save(ctx, dep); err != nil {
		t.Fatal(err)
	}
	assertOrder(unsorted)
	before := slices.Clone(dep.Items)
	dep.Items = append(dep.Items, dep.Items[0])
	if err := repo.Save(ctx, dep); err == nil {
		t.Fatal("duplicate instance must fail")
	}
	assertOrder(before)
	// Rows created before the migration share position zero and retain ID ordering.
	if _, err := db.ExecContext(ctx, "UPDATE depot_items SET sort_position = 0 WHERE character_id = ?", actor.ID); err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(before, func(a, b item.Instance) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	assertOrder(before)
}

func TestDepotRepositorySaveAndFind(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	depotRepo, err := NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	char, err := CreateTestCharacter(ctx, db, "Depot DB Test")
	if err != nil {
		t.Fatal(err)
	}

	inst, err := item.NewInstance("item-001", 5)
	if err != nil {
		t.Fatal(err)
	}
	_, err = CreateTestDepot(ctx, db, char.ID, 2, []item.Instance{inst})
	if err != nil {
		t.Fatalf("CreateTestDepot error = %v", err)
	}

	restored, err := depotRepo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatalf("FindByCharacterID() error = %v", err)
	}

	if restored.CharacterID != char.ID || restored.ExDepot != 2 || len(restored.Items) != 1 || restored.Items[0].Quantity != 5 {
		t.Fatalf("restored depot mismatch: %#v", restored)
	}
}

func TestDepotRepositoryExecuteTransaction(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	invRepo, err := NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depotRepo, err := NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	char, err := CreateTestCharacter(ctx, db, "Depot Tx Test")
	if err != nil {
		t.Fatal(err)
	}
	char.Money = 500000
	if err := charRepo.Update(ctx, char); err != nil {
		t.Fatal(err)
	}

	inv, err := coreinventory.New(char.ID)
	if err != nil {
		t.Fatal(err)
	}
	potion, _ := item.NewInstance("item-001", 2)
	inv.Items = []item.Instance{potion} // An older inventory can still contain a stack.
	if err := invRepo.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}

	catalog, err := item.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	txProvider := NewTransactionProvider(db)
	service, err := depot.NewService(depotRepo, charRepo, invRepo, depot.WithEconomy(txtest.NewEconomy(t, charRepo, invRepo, txProvider)), depot.WithTransactionProvider(txProvider), depot.WithItemDefinitionProvider(catalog))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Deposit item
	dep, err := service.DepositItem(ctx, char.ID, potion.ID)
	if err != nil {
		t.Fatalf("DepositItem error: %v", err)
	}
	if len(dep.Items) != 1 {
		t.Errorf("depot items count = %d, want 1", len(dep.Items))
	}

	// Verify restored inventory is empty
	restoredInv, err := invRepo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(restoredInv.Items) != 0 {
		t.Errorf("restored inventory count = %d, want 0", len(restoredInv.Items))
	}

	// 2. Expand depot
	dep.Depot, err = service.Expand(ctx, char.ID)
	if err != nil {
		t.Fatalf("Expand error: %v", err)
	}
	if dep.ExDepot != 1 {
		t.Errorf("depot ex_depot = %d, want 1", dep.ExDepot)
	}

	// 3. Withdraw item
	dep, _, err = service.WithdrawItem(ctx, char.ID, potion.ID)
	if err != nil {
		t.Fatalf("WithdrawItem error: %v", err)
	}
	if len(dep.Items) != 1 || dep.Items[0].ID != potion.ID || dep.Items[0].Quantity != 1 {
		t.Errorf("depot items after first withdraw = %#v, want 1 remaining unit", dep.Items)
	}
}

func TestDepotRepositorySavesMoreItemsThanOneBatch(t *testing.T) {
	db := OpenTestDB(t)
	ctx := context.Background()
	actor, err := CreateTestCharacter(ctx, db, "Depot batches")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, actor)
	items := make([]item.Instance, 2*depotSaveBatch+1)
	for i := range items {
		items[i] = item.Instance{ID: fmt.Sprintf("%s%04d", actor.ID[:28], len(items)-i), DefinitionID: "item-001", Quantity: i + 1}
	}
	dep, err := CreateTestDepot(ctx, db, actor.ID, 0, items)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range [][]item.Instance{items, items[1 : len(items)-1]} { // then remove from both ends
		dep.Items = want
		if err := repo.Save(ctx, dep); err != nil {
			t.Fatal(err)
		}
		if got, err := repo.FindByCharacterID(ctx, actor.ID); err != nil || !slices.Equal(got.Items, want) {
			t.Fatalf("reloaded %d items in a different order or content, want %d: %v", len(got.Items), len(want), err)
		}
	}
}

func TestDepotRepositoryCannotUpdateOtherCharacterItem(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	repo, err := NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	char1, err := CreateTestCharacter(ctx, db, "Depot Owner 1")
	if err != nil {
		t.Fatal(err)
	}
	char2, err := CreateTestCharacter(ctx, db, "Depot Owner 2")
	if err != nil {
		t.Fatal(err)
	}

	// Char 1 saves an initial item
	origItem := item.Instance{
		ID:               char1.ID[:30] + "01",
		DefinitionID:     "weapon-01",
		Quantity:         1,
		EnhancementLevel: 5,
	}
	if _, err := CreateTestDepot(ctx, db, char1.ID, 0, []item.Instance{origItem}); err != nil {
		t.Fatal(err)
	}

	// Char 2 attempts to save depot containing an item sharing Char 1's instance ID
	hijackedItem := item.Instance{
		ID:               origItem.ID,
		DefinitionID:     "armor-99",
		Quantity:         99,
		EnhancementLevel: 9,
	}
	dep2, err := depot.NewDepotWithCapacity(char2.ID, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	own := item.Instance{ID: char2.ID[:30] + "01", DefinitionID: "weapon-02", Quantity: 1}
	dep2.Items = []item.Instance{own}
	if err := repo.Save(ctx, dep2); err != nil {
		t.Fatal(err)
	}
	changed := own
	changed.EnhancementLevel = 3
	dep2.Items = []item.Instance{changed, hijackedItem}

	err = repo.Save(ctx, dep2)
	if err == nil {
		t.Fatal("expected error when saving depot with item ID owned by another character, got nil")
	}

	// The items saved with it are rolled back too.
	if d2, err := repo.FindByCharacterID(ctx, char2.ID); err != nil || !slices.Equal(d2.Items, []item.Instance{own}) {
		t.Fatalf("rejected save changed its own depot: %+v, %v", d2.Items, err)
	}

	// Verify Char 1's depot is completely untouched
	d1, err := repo.FindByCharacterID(ctx, char1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d1.Items) != 1 || d1.Items[0] != origItem {
		t.Fatalf("char1's item was modified or corrupted: got %+v, want %+v", d1.Items, []item.Instance{origItem})
	}
}

func TestDepotRepositoryFindByCharacterIDForUpdateReadsLatestCommittedData(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	repo, err := NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	char, err := CreateTestCharacter(ctx, db, "Depot Freshness Test")
	if err != nil {
		t.Fatal(err)
	}

	itemInitial, _ := item.NewInstance("weapon-01", 1)
	if _, err := CreateTestDepot(ctx, db, char.ID, 0, []item.Instance{itemInitial}); err != nil {
		t.Fatal(err)
	}

	itemFromTrx1, _ := item.NewInstance("armor-01", 1)
	itemFromTrx2, _ := item.NewInstance("item-001", 5)

	trx1Started := make(chan struct{})
	trx1CanCommit := make(chan struct{})
	trx2Done := make(chan error, 1)

	// Trx 1 acquires lock on char's depot, adds itemFromTrx1, but holds transaction open
	go func() {
		_ = RunInTx(ctx, db, func(tx1Ctx context.Context) error {
			dep1, err := repo.FindByCharacterIDForUpdate(tx1Ctx, char.ID)
			if err != nil {
				t.Errorf("Trx 1 FindByCharacterIDForUpdate error: %v", err)
				close(trx1Started)
				return err
			}
			if err := dep1.AddItem(itemFromTrx1); err != nil {
				t.Errorf("Trx 1 AddItem error: %v", err)
				close(trx1Started)
				return err
			}
			if err := repo.Save(tx1Ctx, dep1); err != nil {
				t.Errorf("Trx 1 Save error: %v", err)
				close(trx1Started)
				return err
			}
			close(trx1Started)
			<-trx1CanCommit
			return nil
		})
	}()

	<-trx1Started

	// Trx 2 tries to call FindByCharacterIDForUpdate concurrently.
	// It must block until Trx 1 commits, then read Trx 1's newly committed item (not stale snapshot).
	go func() {
		trx2Done <- RunInTx(ctx, db, func(tx2Ctx context.Context) error {
			dep2, err := repo.FindByCharacterIDForUpdate(tx2Ctx, char.ID)
			if err != nil {
				return err
			}
			// Verify Trx 2 sees Trx 1's newly committed item
			hasItem1 := false
			for _, it := range dep2.Items {
				if it.ID == itemFromTrx1.ID {
					hasItem1 = true
					break
				}
			}
			if !hasItem1 {
				return fmt.Errorf("stale read: dep2 missing itemFromTrx1: %+v", dep2.Items)
			}
			if err := dep2.AddItem(itemFromTrx2); err != nil {
				return err
			}
			return repo.Save(tx2Ctx, dep2)
		})
	}()

	// Wait briefly to ensure Trx 2 is blocked waiting on Trx 1's row lock
	time.Sleep(50 * time.Millisecond)

	// Unblock Trx 1 to commit
	close(trx1CanCommit)

	if err := <-trx2Done; err != nil {
		t.Fatalf("Trx 2 failed: %v", err)
	}

	// Final verification: depot must contain all 3 items (initial, Trx 1, Trx 2)
	finalDep, err := repo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(finalDep.Items) != 3 {
		t.Fatalf("expected 3 items in depot, got %d: %+v", len(finalDep.Items), finalDep.Items)
	}
}

// TestDepotRepositoryPriorNonLockingReadPreventsStaleSnapshotAndItemLoss verifies that under
// READ COMMITTED with FOR UPDATE on depot_items, even if a transaction previously executed a non-locking
// SELECT, FindByCharacterIDForUpdate always retrieves the latest committed items and subsequent Save
// does not erase items added by concurrent transactions.
func TestDepotRepositoryPriorNonLockingReadPreventsStaleSnapshotAndItemLoss(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	repo, err := NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	char, err := CreateTestCharacter(ctx, db, "Depot Snapshot Guard")
	if err != nil {
		t.Fatal(err)
	}

	initialItem, _ := item.NewInstance("weapon-31", 1)
	if _, err := CreateTestDepot(ctx, db, char.ID, 0, []item.Instance{initialItem}); err != nil {
		t.Fatal(err)
	}

	itemFromTx1, _ := item.NewInstance("armor-34", 1)
	itemFromTx2, _ := item.NewInstance("weapon-40", 1)

	tx2SnapshotEstablished := make(chan struct{})
	var onceEstablished sync.Once
	notifyEstablished := func() { onceEstablished.Do(func() { close(tx2SnapshotEstablished) }) }

	tx1Done := make(chan struct{})
	var onceTx1 sync.Once
	notifyTx1Done := func() { onceTx1.Do(func() { close(tx1Done) }) }

	tx2Done := make(chan error, 1)

	// Tx 2 starts first and executes a non-locking SELECT on an InnoDB table
	go func() {
		defer notifyEstablished()
		tx2Done <- RunInTx(ctx, db, func(tx2Ctx context.Context) error {
			defer notifyEstablished()
			var dummy string
			if err := ExecutorFromContext(tx2Ctx, db).QueryRowContext(tx2Ctx, "SELECT id FROM characters WHERE id = ?", char.ID).Scan(&dummy); err != nil {
				return fmt.Errorf("Tx 2 early non-locking SELECT failed: %w", err)
			}
			notifyEstablished()

			select {
			case <-tx1Done:
			case <-ctx.Done():
				return ctx.Err()
			}

			// Read depot under lock
			dep2, err := repo.FindByCharacterIDForUpdate(tx2Ctx, char.ID)
			if err != nil {
				return fmt.Errorf("FindByCharacterIDForUpdate failed: %w", err)
			}

			// Must see itemFromTx1 committed by Tx 1
			hasItem1 := false
			for _, it := range dep2.Items {
				if it.ID == itemFromTx1.ID {
					hasItem1 = true
					break
				}
			}
			if !hasItem1 {
				return fmt.Errorf("stale read: dep2 missing newly committed itemFromTx1: %+v", dep2.Items)
			}

			// Tx 2 adds another item and saves
			if err := dep2.AddItem(itemFromTx2); err != nil {
				return err
			}
			return repo.Save(tx2Ctx, dep2)
		})
	}()

	// Wait for Tx 2 to establish its snapshot, or abort immediately if Tx 2 failed early
	select {
	case <-tx2SnapshotEstablished:
	case err := <-tx2Done:
		t.Fatalf("Tx 2 failed before establishing snapshot: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for Tx 2 snapshot establishment")
	}

	// Tx 1 modifies depot and commits
	err = RunInTx(ctx, db, func(tx1Ctx context.Context) error {
		dep1, err := repo.FindByCharacterIDForUpdate(tx1Ctx, char.ID)
		if err != nil {
			return err
		}
		if err := dep1.AddItem(itemFromTx1); err != nil {
			return err
		}
		return repo.Save(tx1Ctx, dep1)
	})
	notifyTx1Done()
	if err != nil {
		t.Fatalf("Tx 1 failed: %v", err)
	}

	// Wait for Tx 2 to complete, guarded against hangs
	select {
	case err := <-tx2Done:
		if err != nil {
			t.Fatalf("Tx 2 failed with stale snapshot / item loss error: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for Tx 2 completion")
	}

	// Final verification: depot must contain all 3 items (initialItem, itemFromTx1, itemFromTx2)
	finalDep, err := repo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(finalDep.Items) != 3 {
		t.Fatalf("item loss detected: expected 3 items in depot, got %d: %+v", len(finalDep.Items), finalDep.Items)
	}
}
