package shop_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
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
	svc, err := shop.NewService(chars, newInventoryRepoStub(), catalog, tradetest.Shop(), shop.WithTransactionProvider(&mockTxProvider{}))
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
	svc, err := shop.NewService(chars, invs, catalog, tradetest.Shop(), shop.WithTransactionProvider(&mockTxProvider{}))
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

func TestSellRejectsAmbiguousToolHand(t *testing.T) {
	ctx := context.Background()
	catalog, err := item.DefaultCatalog()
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

	for _, tc := range []struct {
		name  string
		items func() ([]item.Instance, string)
	}{
		{
			name: "multiple kind-3 rows",
			items: func() ([]item.Instance, string) {
				weapon := makeItem("weapon-01", 1)
				herb := makeItem("item-001", 1)
				hiyaku := makeItem("item-180", 1)
				return []item.Instance{weapon, herb, hiyaku}, herb.ID
			},
		},
		{
			name: "stacked kind-3 row",
			items: func() ([]item.Instance, string) {
				weapon := makeItem("weapon-01", 1)
				stacked := makeItem("item-180", 2)
				return []item.Instance{weapon, stacked}, stacked.ID
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chars := newCharacterRepoStub()
			invs := newInventoryRepoStub()
			equips := newEquipmentRepoStub()
			char := createTestCharacter(t, chars, "Hero", 100)
			svc, err := shop.NewService(chars, invs, catalog, tradetest.Shop(), shop.WithEquipmentRepository(equips), shop.WithTransactionProvider(&mockTxProvider{}))
			if err != nil {
				t.Fatal(err)
			}
			items, targetID := tc.items()
			if err := invs.Save(ctx, coreinventory.Inventory{CharacterID: char.ID, Items: items}); err != nil {
				t.Fatal(err)
			}
			eq, err := coreequipment.New(char.ID)
			if err != nil {
				t.Fatal(err)
			}
			eq.Slots[item.SlotAccessory] = targetID
			if err := equips.Save(ctx, eq); err != nil {
				t.Fatal(err)
			}

			for _, shopType := range []shop.ShopType{shop.ShopTypeItem, shop.ShopTypeAccessory} {
				if _, err := svc.Sell(ctx, char.ID, shopType, targetID); !errors.Is(err, shop.ErrAmbiguousToolHand) {
					t.Fatalf("%s Sell() error = %v, want %v", shopType, err, shop.ErrAmbiguousToolHand)
				}
			}

			gotChar, _ := chars.FindByID(ctx, char.ID)
			gotInv, _ := invs.FindByCharacterID(ctx, char.ID)
			gotEq, _ := equips.FindByCharacterIDForUpdate(ctx, char.ID)
			if gotChar.Money != 100 || !reflect.DeepEqual(gotInv.Items, items) || gotEq.Slots[item.SlotAccessory] != targetID {
				t.Fatalf("rejected sale mutated state: money=%d items=%+v eq=%+v", gotChar.Money, gotInv.Items, gotEq.Slots)
			}

			// Weapon hand remains unaffected by tool-hand ambiguity.
			if _, err := svc.Sell(ctx, char.ID, shop.ShopTypeWeapon, items[0].ID); err != nil {
				t.Fatalf("weapon Sell() error = %v", err)
			}
		})
	}

	t.Run("single-unit tool hand sells normally", func(t *testing.T) {
		for _, shopType := range []shop.ShopType{shop.ShopTypeItem, shop.ShopTypeAccessory} {
			chars := newCharacterRepoStub()
			invs := newInventoryRepoStub()
			char := createTestCharacter(t, chars, "Hero", 100)
			svc, err := shop.NewService(chars, invs, catalog, tradetest.Shop(), shop.WithTransactionProvider(&mockTxProvider{}))
			if err != nil {
				t.Fatal(err)
			}
			weapon := makeItem("weapon-01", 1)
			herb := makeItem("item-001", 1)
			if err := invs.Save(ctx, coreinventory.Inventory{CharacterID: char.ID, Items: []item.Instance{weapon, herb}}); err != nil {
				t.Fatal(err)
			}
			res, err := svc.Sell(ctx, char.ID, shopType, herb.ID)
			if err != nil {
				t.Fatalf("%s Sell() error = %v", shopType, err)
			}
			if res.SoldInstance.ID != herb.ID || res.Character.Money <= 100 || len(res.Inventory.Items) != 1 || res.Inventory.Items[0].ID != weapon.ID {
				t.Fatalf("%s Sell() result = %+v", shopType, res)
			}
		}
	})
}
