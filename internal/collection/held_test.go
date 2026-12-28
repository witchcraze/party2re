package collection_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/collection"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
)

type heldCall struct {
	CharacterID string
	ItemID      string
	ItemName    string
	Category    string
}

type heldMockRepo struct {
	mockCollectionRepo
	calls  []heldCall
	err    error
	failAt int // 1-based call index to fail on when > 0
}

func (m *heldMockRepo) RecordItemDiscovered(ctx context.Context, charID, itemID, itemName string, category coreitem.CollectionCategory) (bool, error) {
	if m.err != nil && (m.failAt == 0 || len(m.calls)+1 >= m.failAt) {
		return false, m.err
	}
	m.calls = append(m.calls, heldCall{
		CharacterID: charID,
		ItemID:      itemID,
		ItemName:    itemName,
		Category:    string(category),
	})
	return m.mockCollectionRepo.RecordItemDiscovered(ctx, charID, itemID, itemName, category)
}

type mapCatalog map[string]coreitem.Definition

func (c mapCatalog) FindByID(id string) (coreitem.Definition, error) {
	def, ok := c[id]
	if !ok {
		return coreitem.Definition{}, coreitem.ErrDefinitionNotFound
	}
	return def, nil
}

func TestRecordHeldItems_DefaultCatalog(t *testing.T) {
	ctx := context.Background()
	repo := &heldMockRepo{}
	svc, err := collection.NewService(repo, 0, 0, socialtest.Collection())
	if err != nil {
		t.Fatal(err)
	}

	catalog, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}

	inv1, err := coreinventory.New("char-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"weapon-01", "armor-01", "item-071"} {
		inst, err := coreitem.NewInstance(id, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := inv1.Add(inst); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.RecordHeldItems(ctx, "char-1", inv1); err != nil {
		t.Fatalf("RecordHeldItems(inv1) failed: %v", err)
	}

	for _, id := range []string{"item-012", "item-001"} {
		inv, err := coreinventory.New("char-1")
		if err != nil {
			t.Fatal(err)
		}
		inst, err := coreitem.NewInstance(id, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := inv.Add(inst); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RecordHeldItems(ctx, "char-1", inv); err != nil {
			t.Fatalf("RecordHeldItems(%s) failed: %v", id, err)
		}
	}

	want := []heldCall{
		{CharacterID: "char-1", ItemID: "weapon-01", ItemName: mustDefName(t, catalog, "weapon-01"), Category: "weapon"},
		{CharacterID: "char-1", ItemID: "armor-01", ItemName: mustDefName(t, catalog, "armor-01"), Category: "armor"},
		{CharacterID: "char-1", ItemID: "item-071", ItemName: mustDefName(t, catalog, "item-071"), Category: "item"},
		{CharacterID: "char-1", ItemID: "item-012", ItemName: mustDefName(t, catalog, "item-012"), Category: "item"},
		{CharacterID: "char-1", ItemID: "item-001", ItemName: mustDefName(t, catalog, "item-001"), Category: "item"},
	}
	if !slices.Equal(repo.calls, want) {
		t.Fatalf("calls = %+v, want %+v", repo.calls, want)
	}
}

func TestRecordHeldItems_CustomCatalogAndFallbacks(t *testing.T) {
	ctx := context.Background()
	repo := &heldMockRepo{}
	custom := mapCatalog{
		"syn-wea":   {ID: "syn-wea", Name: "試作剣", Slot: coreitem.SlotMainHand},
		"syn-arm":   {ID: "syn-arm", Name: "試作鎧", Slot: coreitem.SlotBody},
		"syn-shd":   {ID: "syn-shd", Name: "試作盾", Slot: coreitem.SlotOffHand},
		"syn-acc":   {ID: "syn-acc", Name: "試作指輪", Slot: coreitem.SlotAccessory},
		"weapon-01": {ID: "weapon-01", Name: "カスタム剣", Slot: coreitem.SlotMainHand},
	}
	svc, err := collection.NewService(repo, 0, 0, socialtest.Collection(), collection.WithItemDefinitionProvider(custom))
	if err != nil {
		t.Fatal(err)
	}

	inv, err := coreinventory.New("char-2")
	if err != nil {
		t.Fatal(err)
	}
	inv.Items = []coreitem.Instance{
		{ID: "1", DefinitionID: "syn-wea", Quantity: 1},
		{ID: "2", DefinitionID: "syn-arm", Quantity: 1},
		{ID: "3", DefinitionID: "syn-shd", Quantity: 1},
		{ID: "4", DefinitionID: "syn-acc", Quantity: 1},
		{ID: "5", DefinitionID: "weapon-01", Quantity: 1},
		{ID: "6", DefinitionID: "item-044", Quantity: 1},
		{ID: "7", DefinitionID: "armor-99", Quantity: 1},
	}

	fallback := map[string]string{
		"weapon-01": "上書きされない名前",
		"item-044":  "ピンクスカート",
	}
	if _, err := svc.RecordHeldItems(ctx, "char-2", inv, fallback); err != nil {
		t.Fatalf("RecordHeldItems failed: %v", err)
	}

	want := []heldCall{
		{CharacterID: "char-2", ItemID: "syn-wea", ItemName: "試作剣", Category: "weapon"},
		{CharacterID: "char-2", ItemID: "syn-arm", ItemName: "試作鎧", Category: "armor"},
		{CharacterID: "char-2", ItemID: "syn-shd", ItemName: "試作盾", Category: "item"},
		{CharacterID: "char-2", ItemID: "syn-acc", ItemName: "試作指輪", Category: "item"},
		{CharacterID: "char-2", ItemID: "weapon-01", ItemName: "カスタム剣", Category: "weapon"},
		{CharacterID: "char-2", ItemID: "item-044", ItemName: "ピンクスカート", Category: "item"},
		{CharacterID: "char-2", ItemID: "armor-99", ItemName: "armor-99", Category: "armor"},
	}
	if !slices.Equal(repo.calls, want) {
		t.Fatalf("calls = %+v, want %+v", repo.calls, want)
	}
}

func TestRecordHeldItems_EmptyAndValidationAndErrorPropagation(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("collection write failed")
	repo := &heldMockRepo{err: boom}
	svc, err := collection.NewService(repo, 0, 0, socialtest.Collection())
	if err != nil {
		t.Fatal(err)
	}

	emptyInv, err := coreinventory.New("char-empty")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecordHeldItems(ctx, "char-empty", emptyInv); err != nil {
		t.Fatalf("empty inventory returned error: %v", err)
	}
	if len(repo.calls) != 0 {
		t.Fatalf("expected 0 calls for empty inventory, got %+v", repo.calls)
	}

	if _, err := svc.RecordHeldItems(ctx, "", emptyInv); !errors.Is(err, collection.ErrInvalidCharacterID) {
		t.Fatalf("empty characterID = %v, want ErrInvalidCharacterID", err)
	}

	repo.failAt = 2
	inv, err := coreinventory.New("char-fail")
	if err != nil {
		t.Fatal(err)
	}
	inv.Items = []coreitem.Instance{
		{ID: "1", DefinitionID: "weapon-01", Quantity: 1},
		{ID: "2", DefinitionID: "armor-01", Quantity: 1},
		{ID: "3", DefinitionID: "item-001", Quantity: 1},
	}
	if _, err := svc.RecordHeldItems(ctx, "char-fail", inv); !errors.Is(err, boom) {
		t.Fatalf("RecordHeldItems error = %v, want %v", err, boom)
	}
	if len(repo.calls) != 1 || repo.calls[0].ItemID != "weapon-01" {
		t.Fatalf("expected stop on first error after weapon-01, got %+v", repo.calls)
	}
}

func mustDefName(t *testing.T, cat coreitem.DefinitionProvider, id string) string {
	t.Helper()
	def, err := cat.FindByID(id)
	if err != nil {
		t.Fatalf("FindByID(%q): %v", id, err)
	}
	return def.Name
}

// Only new entries are named, in legacy hand order whatever the inventory order.
func TestRecordHeldItems_ReturnsOnlyNewEntries(t *testing.T) {
	ctx := context.Background()
	svc, err := collection.NewService(&mockCollectionRepo{}, 0, 0, socialtest.Collection())
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	hands := func(ids ...string) (inv coreinventory.Inventory) {
		for _, id := range ids {
			inv.Items = append(inv.Items, coreitem.Instance{DefinitionID: id, Quantity: 1})
		}
		return inv
	}
	for _, tc := range []struct{ held, want []string }{
		{[]string{"armor-01"}, []string{"armor-01"}},
		{[]string{"item-071", "armor-01", "weapon-01"}, []string{"weapon-01", "item-071"}},
		{[]string{"item-071", "armor-01", "weapon-01"}, nil},
	} {
		var want []string
		for _, id := range tc.want {
			want = append(want, mustDefName(t, catalog, id))
		}
		if got, err := svc.RecordHeldItems(ctx, "char-1", hands(tc.held...)); err != nil || !slices.Equal(got, want) {
			t.Fatalf("held %v: got %v, %v; want %v", tc.held, got, err, want)
		}
	}
}

func TestRecordMonsterDefeat_ReportsNewEntryAndCompletion(t *testing.T) {
	svc, err := collection.NewService(&mockCollectionRepo{}, 2, 0, socialtest.Collection())
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct {
		id               string
		added, completed bool
	}{{"monster-001", true, false}, {"monster-001", false, false}, {"monster-002", true, true}, {"monster-002", false, false}} {
		added, completed, err := svc.RecordMonsterDefeat(context.Background(), "char-1", collection.DefeatedMonsterRecord{MonsterID: tc.id})
		if err != nil || added != tc.added || completed != tc.completed {
			t.Fatalf("defeat %d: added=%t completed=%t err=%v, want %t %t", i, added, completed, err, tc.added, tc.completed)
		}
	}
}
