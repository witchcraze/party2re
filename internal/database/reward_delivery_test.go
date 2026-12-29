package database_test

import (
	"context"
	"errors"
	"testing"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/depot"
)

// The stored rows follow what StoreTreasure reports: the last space is filled,
// an equal item gains nothing once the Depot is full, and a rollback stores none.
func TestStoreTreasure_Integration(t *testing.T) {
	db := database.OpenTestDB(t)
	ctx := t.Context()
	depotRepo, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	char, err := database.CreateTestCharacter(ctx, db, "Treasure")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, char)
	char.JobLevel = 0 // capacity 5

	tx := database.NewTransactionProvider(db)
	store := func(after error, ids ...string) (stored, lost int, err error) {
		t.Helper()
		var items []coreitem.Instance
		for _, id := range ids {
			inst, err := coreitem.NewInstance(id, 1)
			if err != nil {
				t.Fatal(err)
			}
			items = append(items, inst)
		}
		err = tx.RunInTx(ctx, func(ctx context.Context) error {
			s, l, err := depot.StoreTreasure(ctx, depotRepo, char, items)
			if err != nil {
				return err
			}
			stored, lost = len(s), len(l)
			return after
		})
		return stored, lost, err
	}

	if stored, lost, err := store(nil, "weapon-01", "weapon-02", "armor-01", "item-001"); err != nil || stored != 4 || lost != 0 {
		t.Fatalf("empty Depot: stored %d, lost %d, %v", stored, lost, err)
	}
	failure := errors.New("settlement failed")
	if _, _, err := store(failure, "armor-02"); !errors.Is(err, failure) {
		t.Fatalf("rollback: %v", err)
	}
	if stored, lost, err := store(nil, "item-002", "item-001"); err != nil || stored != 1 || lost != 1 {
		t.Fatalf("last space: stored %d, lost %d, %v", stored, lost, err)
	}
	dep, err := depotRepo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(dep.Items) != 5 || dep.Quantity("item-001") != 1 || dep.Quantity("item-002") != 1 || dep.Quantity("armor-02") != 0 {
		t.Fatalf("stored rows: %+v", dep.Items)
	}
}
