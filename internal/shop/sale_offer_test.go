package shop_test

import (
	"context"
	"errors"
	"testing"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/shop"
)

func TestGetSaleOfferReturnsTheShopHand(t *testing.T) {
	svc, chars, invs, _, _, _ := setupParityTest(t)
	char := createTestCharacter(t, chars, "Hero", 0)
	weapon, _ := item.NewInstance("weapon-01", 1)
	herb, _ := item.NewInstance("item-001", 1)
	if err := invs.Save(context.Background(), coreinventory.Inventory{CharacterID: char.ID, Items: []item.Instance{weapon, herb}}); err != nil {
		t.Fatal(err)
	}
	for shopType, want := range map[shop.ShopType]*shop.SaleOffer{
		shop.ShopTypeWeapon:    {ItemInstanceID: weapon.ID, ItemDefinitionID: "weapon-01", Name: "Club", Payout: 25},
		shop.ShopTypeArmor:     nil,
		shop.ShopTypeItem:      {ItemInstanceID: herb.ID, ItemDefinitionID: "item-001", Name: "Herb", Payout: 5},
		shop.ShopTypeAccessory: {ItemInstanceID: herb.ID, ItemDefinitionID: "item-001", Name: "Herb", Payout: 5},
	} {
		got, err := svc.GetSaleOffer(context.Background(), shopType, char.ID)
		if err != nil {
			t.Fatal(err)
		}
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("%s offer = %+v, want %+v", shopType, got, want)
		}
	}
	if _, err := svc.GetSaleOffer(context.Background(), "bogus", char.ID); err != shop.ErrInvalidShopType {
		t.Fatalf("invalid shop type error = %v", err)
	}
}

func TestGetCatalogShowsNominalWeaponAndArmorStats(t *testing.T) {
	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	chars := newCharacterRepoStub()
	char := createTestCharacter(t, chars, "Hero", 0)
	svc, err := shop.NewService(chars, newInventoryRepoStub(), catalog, shop.WithTransactionProvider(&mockTxProvider{}))
	if err != nil {
		t.Fatal(err)
	}
	for shopType, nominal := range map[shop.ShopType]func(string) (int, int){
		shop.ShopTypeWeapon: item.NominalWeaponStats,
		shop.ShopTypeArmor:  item.NominalArmorStats,
	} {
		got, err := svc.GetCatalog(context.Background(), shopType, char.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range got.Items {
			power, weight := nominal(it.ID)
			if it.Power != power || it.Weight != weight || power == 0 {
				t.Errorf("%s %s stats = %d/%d, want nonzero %d/%d", shopType, it.ID, it.Power, it.Weight, power, weight)
			}
		}
	}
}

func TestGetSaleOfferRejectsAmbiguousToolHand(t *testing.T) {
	ctx := context.Background()
	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	chars := newCharacterRepoStub()
	invs := newInventoryRepoStub()
	char := createTestCharacter(t, chars, "Hero", 0)
	svc, err := shop.NewService(chars, invs, catalog, shop.WithTransactionProvider(&mockTxProvider{}))
	if err != nil {
		t.Fatal(err)
	}

	makeItem := func(defID string, qty int) item.Instance {
		inst, err := item.NewInstance(defID, qty)
		if err != nil {
			t.Fatalf("NewInstance(%s, %d): %v", defID, qty, err)
		}
		return inst
	}

	weapon := makeItem("weapon-01", 1)
	hiyaku := makeItem("item-180", 1)
	herb := makeItem("item-001", 1)
	stacked := makeItem("item-180", 2)

	tests := []struct {
		name      string
		items     []item.Instance
		wantDefID string
		wantErr   error
	}{
		{name: "empty hand", items: []item.Instance{weapon}},
		{name: "single item-180", items: []item.Instance{weapon, hiyaku}, wantDefID: "item-180"},
		{name: "single non-item-180", items: []item.Instance{weapon, herb}, wantDefID: "item-001"},
		{name: "multiple kind-3 rows", items: []item.Instance{weapon, herb, hiyaku}, wantErr: shop.ErrAmbiguousToolHand},
		{name: "stacked kind-3 row", items: []item.Instance{weapon, stacked}, wantErr: shop.ErrAmbiguousToolHand},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := invs.Save(ctx, coreinventory.Inventory{CharacterID: char.ID, Items: tc.items}); err != nil {
				t.Fatal(err)
			}
			for _, shopType := range []shop.ShopType{shop.ShopTypeItem, shop.ShopTypeAccessory} {
				got, err := svc.GetSaleOffer(ctx, shopType, char.ID)
				if tc.wantErr != nil {
					if !errors.Is(err, tc.wantErr) || got != nil {
						t.Fatalf("%s GetSaleOffer() = (%+v, %v), want (nil, %v)", shopType, got, err, tc.wantErr)
					}
					continue
				}
				if err != nil {
					t.Fatalf("%s GetSaleOffer() unexpected error = %v", shopType, err)
				}
				if tc.wantDefID == "" {
					if got != nil {
						t.Fatalf("%s GetSaleOffer() = %+v, want nil", shopType, got)
					}
				} else if got == nil || got.ItemDefinitionID != tc.wantDefID {
					t.Fatalf("%s GetSaleOffer() = %+v, want def %s", shopType, got, tc.wantDefID)
				}
			}
			// Weapon hand remains unaffected by tool-hand ambiguity.
			gotWeapon, err := svc.GetSaleOffer(ctx, shop.ShopTypeWeapon, char.ID)
			if err != nil || gotWeapon == nil || gotWeapon.ItemDefinitionID != "weapon-01" {
				t.Fatalf("weapon GetSaleOffer() = (%+v, %v), want weapon-01", gotWeapon, err)
			}
		})
	}
}
