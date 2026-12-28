package shop_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
)

type failingCatalog struct {
	item.DefinitionProvider
	err      error
	overflow bool
}

func (c failingCatalog) FindByID(id string) (item.Definition, error) {
	if id == "item-007" && c.err != nil {
		return item.Definition{}, c.err
	}
	def, err := c.DefinitionProvider.FindByID(id)
	if id == "item-007" && c.overflow {
		def.Price = math.MaxInt
	}
	return def, err
}

func TestGetCatalogFailsWithoutPartialDefinitionOrPriceProjection(t *testing.T) {
	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []error{errors.New("catalog storage failed"), item.ErrDefinitionNotFound, shop.ErrPriceOverflow} {
		t.Run(want.Error(), func(t *testing.T) {
			provider := failingCatalog{DefinitionProvider: catalog, err: want}
			if want == shop.ErrPriceOverflow {
				provider.err, provider.overflow = nil, true
			}
			chars := newCharacterRepoStub()
			char := createTestCharacter(t, chars, "Hero", 0)
			svc, err := shop.NewService(chars, newInventoryRepoStub(), provider, tradetest.Shop(), shop.WithTransactionProvider(&mockTxProvider{}))
			if err != nil {
				t.Fatal(err)
			}
			got, err := svc.GetCatalog(context.Background(), shop.ShopTypeItem, char.ID)
			if !errors.Is(err, want) || got.Items != nil {
				t.Fatalf("partial catalog: %+v %v", got, err)
			}
		})
	}
}

func TestAllShopTypesAndHasItem(t *testing.T) {
	kinds := shop.AllShopTypes()
	if len(kinds) != 4 {
		t.Fatalf("AllShopTypes() = %v, want 4 types", kinds)
	}
	for _, kind := range kinds {
		if !shop.ValidateShopType(kind) {
			t.Fatalf("invalid shop type in AllShopTypes: %q", kind)
		}
	}

	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	chars := newCharacterRepoStub()
	char := createTestCharacter(t, chars, "Hero", 0)
	svc, err := shop.NewService(chars, newInventoryRepoStub(), catalog, tradetest.Shop(), shop.WithTransactionProvider(&mockTxProvider{}))
	if err != nil {
		t.Fatal(err)
	}

	if ok, err := svc.HasItem(ctx, shop.ShopTypeWeapon, char.ID, "weapon-01"); err != nil || !ok {
		t.Fatalf("offered weapon = (%t, %v), want (true, nil)", ok, err)
	}
	if ok, err := svc.HasItem(ctx, shop.ShopTypeArmor, char.ID, "weapon-01"); err != nil || ok {
		t.Fatalf("wrong shop = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := svc.HasItem(ctx, shop.ShopTypeWeapon, char.ID, "unknown"); err != nil || ok {
		t.Fatalf("unknown item = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := svc.HasItem(ctx, shop.ShopType("bogus"), char.ID, "weapon-01"); ok || !errors.Is(err, shop.ErrInvalidShopType) {
		t.Fatalf("invalid shop type = (%t, %v), want ErrInvalidShopType", ok, err)
	}

	readErr := errors.New("catalog read failed")
	failingSvc, err := shop.NewService(chars, newInventoryRepoStub(), failingCatalog{DefinitionProvider: catalog, err: readErr}, tradetest.Shop(), shop.WithTransactionProvider(&mockTxProvider{}))
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := failingSvc.HasItem(ctx, shop.ShopTypeItem, char.ID, "item-007"); ok || !errors.Is(err, readErr) {
		t.Fatalf("catalog error = (%t, %v), want (false, %v)", ok, err, readErr)
	}
}
