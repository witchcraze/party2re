package shop_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
)

type errCollectionRecorder struct {
	err error
}

func (m *errCollectionRecorder) RecordHeldItems(_ context.Context, _ string, _ coreinventory.Inventory, _ ...map[string]string) ([]string, error) {
	return nil, m.err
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
		catalog, tradetest.Shop(),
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
		res, err := svc.PurchaseInShop(ctx, char.ID, tc.shopType, tc.itemID)
		if err != nil {
			t.Fatalf("PurchaseInShop(%s, %s) failed: %v", tc.shopType, tc.itemID, err)
		}
		if !slices.Contains(res.Registered, tc.itemID) {
			t.Fatalf("registered = %v, want %s", res.Registered, tc.itemID)
		}
	}

	want := []string{
		"weapon-01",
		"weapon-01", "armor-01",
		"weapon-01", "armor-01", "item-145",
	}
	if len(recorder.recorded) != len(want) {
		t.Fatalf("recorded = %+v, want %+v", recorder.recorded, want)
	}
	for i, w := range want {
		if recorder.recorded[i] != w {
			t.Errorf("recorded[%d] = %s, want %s", i, recorder.recorded[i], w)
		}
	}
}

func TestPurchase_RegistersAllHeldItemsAndSkipsDepotDelivery(t *testing.T) {
	ctx := context.Background()
	svc, charRepo, invRepo, _, _, recorder := setupParityTest(t)

	char := character.Character{
		ID:       "char-held-buyer",
		Name:     "Buyer",
		JobLevel: 10,
		Money:    50000,
	}
	if err := charRepo.Update(ctx, char); err != nil {
		t.Fatal(err)
	}

	// Pre-hold an unregistered tool in the tool hand before buying a weapon.
	inv, err := coreinventory.New(char.ID)
	if err != nil {
		t.Fatal(err)
	}
	raffleTool, err := item.NewInstance("item-001", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.Add(raffleTool); err != nil {
		t.Fatal(err)
	}
	if err := invRepo.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}

	res, err := svc.PurchaseInShop(ctx, char.ID, shop.ShopTypeWeapon, "weapon-01")
	if err != nil {
		t.Fatalf("PurchaseInShop(weapon-01) failed: %v", err)
	}
	if res.TransferredToDepot {
		t.Fatal("expected weapon-01 in hand, got depot delivery")
	}
	want := []string{"item-001", "weapon-01"}
	if !slices.Equal(recorder.recorded, want) {
		t.Fatalf("recorded = %v, want %v", recorder.recorded, want)
	}

	// Buying a second weapon delivers to Depot and must register nothing.
	recorder.recorded = nil
	res2, err := svc.PurchaseInShop(ctx, char.ID, shop.ShopTypeWeapon, "weapon-02")
	if err != nil {
		t.Fatalf("PurchaseInShop(weapon-02) failed: %v", err)
	}
	if !res2.TransferredToDepot {
		t.Fatal("expected weapon-02 to transfer to depot")
	}
	if len(recorder.recorded) != 0 {
		t.Fatalf("depot delivery must register nothing, got %v", recorder.recorded)
	}
}
