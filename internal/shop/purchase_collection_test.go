package shop_test

import (
	"context"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/shop"
)

type errCollectionRecorder struct {
	err error
}

func (m *errCollectionRecorder) RecordItemDiscovered(_ context.Context, _, _ string) error {
	return m.err
}

func TestPurchase_PropagatesCollectionError(t *testing.T) {
	ctx := context.Background()
	svc, charRepo, _, _, _, _ := setupParityTest(t)

	colErr := errors.New("shop collection failure")
	recorder := &errCollectionRecorder{err: colErr}
	svc.SetCollectionRecorder(recorder)

	char := character.Character{
		ID:    "char-buyer",
		Name:  "Buyer",
		Money: 5000,
	}
	if err := charRepo.Update(ctx, char); err != nil {
		t.Fatal(err)
	}

	_, err := svc.PurchaseInShop(ctx, char.ID, shop.ShopTypeWeapon, "weapon-01")
	if !errors.Is(err, colErr) {
		t.Fatalf("expected collection error %v, got: %v", colErr, err)
	}
}

func TestPurchase_RecordsItemID(t *testing.T) {
	ctx := context.Background()
	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatalf("DefaultCatalog failed: %v", err)
	}
	charRepo := newCharacterRepoStub()
	invRepo := newInventoryRepoStub()
	depotRepo := newDepotRepoStub()
	recorder := &mockCollectionRecorder{}

	svc, err := shop.NewService(
		charRepo,
		invRepo,
		catalog,
		shop.WithDepotRepository(depotRepo),
		shop.WithCollectionRecorder(recorder),
		shop.WithTransactionProvider(&mockTxProvider{}),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	char := character.Character{
		ID:       "char-cat-buyer",
		Name:     "Buyer",
		JobLevel: 50,
		Money:    100000,
	}
	if err := charRepo.Update(ctx, char); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		shopType shop.ShopType
		itemID   string
	}{
		{shop.ShopTypeWeapon, "weapon-01"},
		{shop.ShopTypeArmor, "armor-01"},
		{shop.ShopTypeAccessory, "item-145"},
	} {
		if _, err := svc.PurchaseInShop(ctx, char.ID, tc.shopType, tc.itemID); err != nil {
			t.Fatalf("PurchaseInShop(%s, %s) failed: %v", tc.shopType, tc.itemID, err)
		}
	}

	if len(recorder.recorded) != 3 {
		t.Fatalf("expected 3 collection calls, got %+v", recorder.recorded)
	}
	for i, want := range []string{"weapon-01", "armor-01", "item-145"} {
		if recorder.recorded[i] != want {
			t.Errorf("call[%d] = %s, want %s", i, recorder.recorded[i], want)
		}
	}
}
