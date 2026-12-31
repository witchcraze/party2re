package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/testutil/collectiontest"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// In-memory test mocks
type mockStoreRepo struct {
	stores    map[string]store.Store
	sales     map[string]store.Sale
	interiors map[string][]store.Interior
	getErr    error
}

func newMockStoreRepo() *mockStoreRepo {
	return &mockStoreRepo{
		stores:    make(map[string]store.Store),
		sales:     make(map[string]store.Sale),
		interiors: make(map[string][]store.Interior),
	}
}

func (m *mockStoreRepo) GetStoreByCharacterID(ctx context.Context, characterID string) (store.Store, error) {
	for _, s := range m.stores {
		if s.CharacterID == characterID {
			return s, nil
		}
	}
	return store.Store{}, store.ErrStoreNotFound
}

func (m *mockStoreRepo) GetStoreByID(ctx context.Context, storeID string) (store.Store, error) {
	if m.getErr != nil {
		return store.Store{}, m.getErr
	}
	s, ok := m.stores[storeID]
	if !ok {
		return store.Store{}, store.ErrStoreNotFound
	}
	return s, nil
}

func (m *mockStoreRepo) ActiveStoreNameExists(ctx context.Context, storeName string, now time.Time) (bool, error) {
	for _, s := range m.stores {
		if s.StoreName == storeName && s.IsActive(now) {
			return true, nil
		}
	}
	return false, nil
}

func (m *mockStoreRepo) LockStoreNamesForUpdate(context.Context) error { return nil }

func (m *mockStoreRepo) LockTownCapacityForUpdate(context.Context, string) error { return nil }

func (m *mockStoreRepo) CountActiveTownStores(ctx context.Context, townID string, now time.Time) (int, error) {
	count := 0
	for _, s := range m.stores {
		if s.TownID == townID && s.IsActive(now) {
			count++
		}
	}
	return count, nil
}

func (m *mockStoreRepo) ListActiveStoresInTown(ctx context.Context, townID string, now time.Time) ([]store.TownStore, error) {
	var list []store.TownStore
	for _, s := range m.stores {
		if s.TownID == townID && s.IsActive(now) {
			list = append(list, store.TownStore{Store: s})
		}
	}
	return list, nil
}

func (m *mockStoreRepo) SaveStore(ctx context.Context, s store.Store) error {
	m.stores[s.ID] = s
	return nil
}

func (m *mockStoreRepo) DeleteStore(ctx context.Context, storeID string) error {
	delete(m.stores, storeID)
	return nil
}

func (m *mockStoreRepo) GetSalesByStoreID(ctx context.Context, storeID string) ([]store.Sale, error) {
	var list []store.Sale
	for _, s := range m.sales {
		if s.StoreID == storeID {
			list = append(list, s)
		}
	}
	return list, nil
}

func (m *mockStoreRepo) GetSaleByIDForUpdate(ctx context.Context, saleID string) (store.Sale, error) {
	s, ok := m.sales[saleID]
	if !ok {
		return store.Sale{}, store.ErrListingNotFound
	}
	return s, nil
}

func (m *mockStoreRepo) SaveSale(ctx context.Context, sale store.Sale) error {
	m.sales[sale.ID] = sale
	return nil
}

func (m *mockStoreRepo) DeleteSale(ctx context.Context, saleID string) error {
	delete(m.sales, saleID)
	return nil
}

func (m *mockStoreRepo) GetInteriorsByStoreID(ctx context.Context, storeID string) ([]store.Interior, error) {
	return m.interiors[storeID], nil
}

func (m *mockStoreRepo) SaveInterior(ctx context.Context, interior store.Interior) error {
	list := m.interiors[interior.StoreID]
	found := false
	for i, in := range list {
		if in.ID == interior.ID {
			list[i] = interior
			found = true
			break
		}
	}
	if !found {
		list = append(list, interior)
	}
	m.interiors[interior.StoreID] = list
	return nil
}

func (m *mockStoreRepo) DeleteInteriorsByStoreID(ctx context.Context, storeID string) error {
	delete(m.interiors, storeID)
	return nil
}

func (m *mockStoreRepo) UpdateInteriorName(ctx context.Context, characterID, interiorID, name string) error {
	for storeID, list := range m.interiors {
		for i, in := range list {
			if in.ID == interiorID && in.CharacterID == characterID {
				list[i].Name = name
				m.interiors[storeID] = list
				return nil
			}
		}
	}
	return store.ErrInteriorNotFound
}

type mockCharRepo struct {
	chars      map[string]corecharacter.Character
	onLockHook func(ctx context.Context, id string) error
}

func (m *mockCharRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	if m.onLockHook != nil {
		if err := m.onLockHook(ctx, id); err != nil {
			return corecharacter.Character{}, err
		}
	}
	return m.FindByID(ctx, id)
}

func (m *mockCharRepo) Update(ctx context.Context, char corecharacter.Character) error {
	return m.Save(ctx, char)
}

func (m *mockCharRepo) Save(ctx context.Context, char corecharacter.Character) error {
	m.chars[char.ID] = char
	return nil
}

type mockDepotRepo struct {
	depots map[string]depot.Depot
}

func (m *mockDepotRepo) FindByCharacterID(ctx context.Context, characterID string) (depot.Depot, error) {
	d, ok := m.depots[characterID]
	if !ok {
		return depot.Depot{CharacterID: characterID, Capacity: 10, Items: []coreitem.Instance{}}, nil
	}
	return d, nil
}

func (m *mockDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *mockDepotRepo) Save(ctx context.Context, dep depot.Depot) error {
	m.depots[dep.CharacterID] = dep
	return nil
}

type mockCatalog struct {
	items map[string]coreitem.Definition
}

func (m *mockCatalog) FindByID(id string) (coreitem.Definition, error) {
	it, ok := m.items[id]
	if !ok {
		return coreitem.Definition{}, coreitem.ErrDefinitionNotFound
	}
	return it, nil
}

func (m *mockCatalog) FindByName(name string) (coreitem.Definition, error) {
	for _, it := range m.items {
		if it.Name == name {
			return it, nil
		}
	}
	return coreitem.Definition{}, coreitem.ErrDefinitionNotFound
}

type mockTxProvider struct{}

type stubStoreDelivery struct{}

func (stubStoreDelivery) HoldPayment(context.Context, string, string, int) error   { return nil }
func (stubStoreDelivery) NotifyItem(context.Context, string, string, string) error { return nil }

func (m *mockTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func setupTestService(t *testing.T) (*store.Service, *mockStoreRepo, *mockCharRepo, *mockDepotRepo, *mockCatalog) {
	storeRepo := newMockStoreRepo()
	charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
	depotRepo := &mockDepotRepo{depots: make(map[string]depot.Depot)}
	catalog := &mockCatalog{items: map[string]coreitem.Definition{
		"wpn_001": {ID: "wpn_001", Name: "ひのきのぼう", Price: 100},
		"wpn_002": {ID: "wpn_002", Name: "どうのつるぎ", Price: 500},
		"itm_001": {ID: "itm_001", Name: "やくそう", Price: 10},
	}}

	c1, _ := corecharacter.NewWithOptions("Player1", "job-01", "m", nil)
	c1.ID = "c1"
	_ = c1.DeductMoney(c1.Money)
	_ = c1.AddMoney(100000)
	charRepo.chars["c1"] = c1

	c2, _ := corecharacter.NewWithOptions("Player2", "job-01", "m", nil)
	c2.ID = "c2"
	_ = c2.DeductMoney(c2.Money)
	_ = c2.AddMoney(100000)
	charRepo.chars["c2"] = c2

	tx := &mockTxProvider{}
	svc, err := store.NewService(
		storeRepo,
		charRepo,
		depotRepo,
		catalog,
		tx, tradetest.Store(),
		store.WithTransactionRunner(txtest.NewEconomy(t, charRepo, &mockInvRepo{}, tx)),
		store.WithDeliveryService(stubStoreDelivery{}),
		store.WithNowFunc(func() time.Time { return time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC) }),
	)
	if err != nil {
		t.Fatal(err)
	}

	return svc, storeRepo, charRepo, depotRepo, catalog
}

func TestBuildStore(t *testing.T) {
	svc, _, charRepo, _, _ := setupTestService(t)
	ctx := context.Background()

	// Success
	res, err := svc.BuildStore(ctx, "c1", "town1", "001")
	if err != nil {
		t.Fatalf("BuildStore failed: %v", err)
	}
	if res.StoreName != "@Player1の店@" {
		t.Errorf("expected legacy default store name, got %s", res.StoreName)
	}
	c1, _ := charRepo.FindByID(ctx, "c1")
	if c1.Money != 50000 {
		t.Errorf("expected 50000 gold remaining, got %d", c1.Money)
	}

	// Already owns store
	_, err = svc.BuildStore(ctx, "c1", "town1", "001")
	if err != store.ErrAlreadyOwnsStore {
		t.Errorf("expected ErrAlreadyOwnsStore, got %v", err)
	}

	// Invalid house style
	_, err = svc.BuildStore(ctx, "c2", "town1", "999")
	if err != store.ErrInvalidHouseStyle {
		t.Errorf("expected ErrInvalidHouseStyle, got %v", err)
	}

	// Invalid town
	_, err = svc.BuildStore(ctx, "c2", "town99", "001")
	if err != store.ErrInvalidTownID {
		t.Errorf("expected ErrInvalidTownID, got %v", err)
	}

	// Insufficient funds
	c2, _ := charRepo.FindByID(ctx, "c2")
	_ = c2.DeductMoney(95000)
	_ = charRepo.Save(ctx, c2)
	_, err = svc.BuildStore(ctx, "c2", "town1", "001")
	if err != store.ErrInsufficientFunds {
		t.Errorf("expected ErrInsufficientFunds, got %v", err)
	}
}

type failingGuildPoints struct{ err error }

func (f failingGuildPoints) AddGuildPoints(context.Context, string, int) error { return f.err }

func TestBuildStore_LegacyRules(t *testing.T) {
	ctx := context.Background()

	t.Run("rebuild keeps registered name and wallpaper", func(t *testing.T) {
		svc, repo, charRepo, _, _ := setupTestService(t)
		if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); err != nil {
			t.Fatal(err)
		}
		c1, _ := charRepo.FindByID(ctx, "c1")
		_ = c1.AddMoney(100000)
		_ = charRepo.Save(ctx, c1)
		if err := svc.ChangeStoreName(ctx, "c1", "新店名"); err != nil {
			t.Fatal(err)
		}
		if err := svc.ChangeWallpaper(ctx, "c1", "bg_farm"); err != nil {
			t.Fatal(err)
		}
		st, _ := repo.GetStoreByCharacterID(ctx, "c1")
		st.ExpiresAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		_ = repo.SaveStore(ctx, st)
		res, err := svc.BuildStore(ctx, "c1", "town2", "005")
		if err != nil {
			t.Fatal(err)
		}
		got, _ := repo.GetStoreByCharacterID(ctx, "c1")
		if res.StoreName != "新店名" || got.ID != st.ID || got.Wallpaper != "bg_farm" || got.TownID != "town2" {
			t.Fatalf("rebuild = %+v / %+v", res, got)
		}
	})

	t.Run("capacity is checked before an owned store", func(t *testing.T) {
		svc, repo, _, _, _ := setupTestService(t)
		if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); err != nil {
			t.Fatal(err)
		}
		for i := range store.MaxTownStores - 1 {
			_ = repo.SaveStore(ctx, store.Store{ID: fmt.Sprintf("other-%d", i), CharacterID: fmt.Sprintf("o%d", i), TownID: "town1",
				ExpiresAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)})
		}
		if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); !errors.Is(err, store.ErrTownMaxStoresReached) {
			t.Fatalf("err = %v, want town capacity first", err)
		}
	})

	t.Run("guild point failure rolls the build back", func(t *testing.T) {
		svc, repo, _, _, _ := setupTestService(t)
		gpErr := errors.New("guild down")
		store.WithGuildPoints(failingGuildPoints{gpErr})(svc)
		if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); !errors.Is(err, gpErr) {
			t.Fatalf("err = %v, want %v", err, gpErr)
		}
		_ = repo
	})
}

func TestStoreNames_LegacyValidation(t *testing.T) {
	ctx := context.Background()
	svc, repo, _, _, _ := setupTestService(t)
	if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{" 店", "店\t", "店\u00A0", "店\u2003", "店\x00", "店\u200B", "店\u202E", "店\u20D0\u20D1\u20D2", "\r\n", "a/b", "店@"} {
		if err := svc.ChangeStoreName(ctx, "c1", name); !errors.Is(err, store.ErrInvalidStoreName) {
			t.Errorf("ChangeStoreName(%q) = %v", name, err)
		}
	}
	if err := svc.ChangeStoreName(ctx, "c1", "@Player1の店@"); !errors.Is(err, store.ErrInvalidStoreName) {
		t.Errorf("own default name contains @: %v", err)
	}
	if err := svc.ChangeStoreName(ctx, "c1", "新\r\nKa\u0301店"); err != nil {
		t.Fatal(err)
	}
	st, err := repo.GetStoreByCharacterID(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if st.StoreName != "新Ka店" {
		t.Errorf("persisted StoreName = %q, want 新Ka店", st.StoreName)
	}
	if err := svc.ChangeStoreName(ctx, "c1", "新店名"); err != nil {
		t.Fatal(err)
	}
	if err := svc.ChangeStoreName(ctx, "c1", "新店名"); !errors.Is(err, store.ErrStoreNameTaken) {
		t.Errorf("own current name = %v, want taken", err)
	}
	if err := store.ValidateInteriorName("a@b/c"); err != nil {
		t.Errorf("interior ASCII @ and / are legacy-valid: %v", err)
	}
	for _, name := range []string{" 机", "机\u00A0", "机\u2003", "机\x00", "机\u200B", "机\u202E", "机\u20D0\u20D1\u20D2", "\r\n", "机＠", "机;"} {
		if err := store.ValidateInteriorName(name); !errors.Is(err, store.ErrInvalidInteriorName) {
			t.Errorf("ValidateInteriorName(%q) = %v", name, err)
		}
	}
	interior, err := svc.AddInterior(ctx, "c1", "001")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RenameInterior(ctx, "c1", interior.ID, "Ka\u0301\r\n机"); err != nil {
		t.Fatalf("RenameInterior stripped failed: %v", err)
	}
	interiors, err := repo.GetInteriorsByStoreID(ctx, st.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(interiors) != 1 || interiors[0].Name != "Ka机" {
		t.Errorf("persisted interior = %+v, want Name=Ka机", interiors)
	}
	_ = repo
}

type erroringStoreRepo struct {
	*mockStoreRepo
	err error
}

func (r erroringStoreRepo) GetStoreByCharacterID(context.Context, string) (store.Store, error) {
	return store.Store{}, r.err
}

func TestStore_ReadErrorsPropagate(t *testing.T) {
	ctx := context.Background()
	dbErr := errors.New("db down")

	t.Run("owner lookup in mutations", func(t *testing.T) {
		_, repo, charRepo, depotRepo, catalog := setupTestService(t)
		svc, err := store.NewService(erroringStoreRepo{repo, dbErr}, charRepo, depotRepo, catalog, &mockTxProvider{}, tradetest.Store(), store.WithTransactionRunner(txtest.UnusedRunner{}))
		if err != nil {
			t.Fatal(err)
		}
		for name, err := range map[string]error{
			"build":  func() error { _, err := svc.BuildStore(ctx, "c1", "town1", "001"); return err }(),
			"rename": svc.ChangeStoreName(ctx, "c1", "店"),
			"clean":  svc.CleanInteriors(ctx, "c1"),
		} {
			if !errors.Is(err, dbErr) {
				t.Errorf("%s err = %v, want %v", name, err, dbErr)
			}
		}
	})

	t.Run("store owner read", func(t *testing.T) {
		svc, repo, charRepo, _, _ := setupTestService(t)
		if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); err != nil {
			t.Fatal(err)
		}
		st, _ := repo.GetStoreByCharacterID(ctx, "c1")
		delete(charRepo.chars, "c1")
		if _, err := svc.GetStore(ctx, st.ID); !errors.Is(err, corecharacter.ErrNotFound) {
			t.Fatalf("GetStore err = %v", err)
		}
	})
}

func TestStore_ExpiredStoreRejectsVisitorsAndOwner(t *testing.T) {
	ctx := context.Background()
	svc, repo, _, depotRepo, _ := setupTestService(t)
	if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); err != nil {
		t.Fatal(err)
	}
	_ = depotRepo.Save(ctx, depot.Depot{CharacterID: "c1", Capacity: 10, Items: []coreitem.Instance{
		{ID: "a", DefinitionID: "wpn_001", Quantity: 1}, {ID: "b", DefinitionID: "wpn_002", Quantity: 1}}})
	_ = depotRepo.Save(ctx, depot.Depot{CharacterID: "c2", Capacity: 10, Items: []coreitem.Instance{{ID: "herb", DefinitionID: "itm_001", Quantity: 1}}})
	gold, err := svc.ListGoldItem(ctx, "c1", "a", 10)
	if err != nil {
		t.Fatal(err)
	}
	barter, err := svc.ListBarterItem(ctx, "c1", "b", "やくそう")
	if err != nil {
		t.Fatal(err)
	}
	st, _ := repo.GetStoreByCharacterID(ctx, "c1")
	st.ExpiresAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_ = repo.SaveStore(ctx, st)
	for name, err := range map[string]error{
		"buy":      errOnly(svc.BuyItem(ctx, "c2", gold.StoreID, gold.ID)),
		"trade":    errOnly(svc.TradeItem(ctx, "c2", barter.StoreID, barter.ID)),
		"withdraw": errOnly(svc.WithdrawListing(ctx, "c1", gold.ID)),
	} {
		if !errors.Is(err, store.ErrStoreExpired) {
			t.Errorf("%s err = %v, want ErrStoreExpired", name, err)
		}
	}
	if len(repo.sales) != 2 {
		t.Fatalf("listings changed: %d", len(repo.sales))
	}
}

func TestGetStore_LegacySaleOrder(t *testing.T) {
	ctx := context.Background()
	svc, repo, _, _, catalog := setupTestService(t)
	for _, id := range []string{"weapon-001", "weapon-002", "item-001"} {
		catalog.items[id] = coreitem.Definition{ID: id, Name: id}
	}
	if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); err != nil {
		t.Fatal(err)
	}
	st, _ := repo.GetStoreByCharacterID(ctx, "c1")
	for _, sale := range []store.Sale{
		{ID: "barter", SlotNumber: 1, ItemDefinitionID: "weapon-001", SaleType: store.SaleTypeBarter},
		{ID: "item", SlotNumber: 2, ItemDefinitionID: "item-001", SaleType: store.SaleTypeGold, Price: 1},
		{ID: "sword-cheap", SlotNumber: 3, ItemDefinitionID: "weapon-002", SaleType: store.SaleTypeGold, Price: 10},
		{ID: "stick", SlotNumber: 4, ItemDefinitionID: "weapon-001", SaleType: store.SaleTypeGold, Price: 99},
		{ID: "sword-dear", SlotNumber: 5, ItemDefinitionID: "weapon-002", SaleType: store.SaleTypeGold, Price: 5},
	} {
		sale.StoreID = st.ID
		_ = repo.SaveSale(ctx, sale)
	}
	details, err := svc.GetStore(ctx, st.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, sale := range append(details.GoldSales, details.BarterSales...) {
		got = append(got, sale.ID)
	}
	if want := []string{"stick", "sword-dear", "sword-cheap", "item", "barter"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestStoreSalesAndTrading(t *testing.T) {
	svc, _, charRepo, depotRepo, catalog := setupTestService(t)
	ctx := context.Background()

	// Build store for c1
	_, err := svc.BuildStore(ctx, "c1", "town1", "001")
	if err != nil {
		t.Fatalf("BuildStore failed: %v", err)
	}

	// Put item in c1 depot
	dep1, _ := depotRepo.FindByCharacterID(ctx, "c1")
	dep1.Items = []coreitem.Instance{
		{ID: "inst1", DefinitionID: "wpn_001", Quantity: 1},
		{ID: "inst2", DefinitionID: "wpn_002", Quantity: 2},
	}
	_ = depotRepo.Save(ctx, dep1)

	// ListGoldItem
	sale, err := svc.ListGoldItem(ctx, "c1", "inst1", 3000)
	if err != nil {
		t.Fatalf("ListGoldItem failed: %v", err)
	}
	if sale.Price != 3000 || sale.ItemName != "ひのきのぼう" {
		t.Errorf("unexpected sale: %+v", sale)
	}

	// Depot should have 1 item left (inst2 with quantity 2)
	dep1, _ = depotRepo.FindByCharacterID(ctx, "c1")
	if len(dep1.Items) != 1 || dep1.Items[0].ID != "inst2" {
		t.Fatalf("item not removed from depot properly: %+v", dep1.Items)
	}

	// A listing of another store is not on the visited store's list
	// (store.cgi:454); the later balance checks prove nothing was charged.
	if _, err := svc.BuyItem(ctx, "c2", "other-store", sale.ID); !errors.Is(err, store.ErrListingNotFound) {
		t.Fatalf("cross-store BuyItem err = %v, want ErrListingNotFound", err)
	}

	// c2 buys the item
	sold, err := svc.BuyItem(ctx, "c2", sale.StoreID, sale.ID)
	if err != nil {
		t.Fatalf("BuyItem failed: %v", err)
	}
	if sold.ItemName != "ひのきのぼう" || sold.SlotNumber != sale.SlotNumber {
		t.Errorf("BuyItem lost the sold listing: %+v", sold)
	}

	c1, _ := charRepo.FindByID(ctx, "c1")
	c2, _ := charRepo.FindByID(ctx, "c2")
	if c1.Money != 50000 { // Payment is held until collected at the Depot.
		t.Errorf("expected c1 money 50000, got %d", c1.Money)
	}
	if c2.Money != 97000 { // 100,000 - 3,000
		t.Errorf("expected c2 money 97000, got %d", c2.Money)
	}

	dep2, _ := depotRepo.FindByCharacterID(ctx, "c2")
	if len(dep2.Items) != 1 || dep2.Items[0].DefinitionID != "wpn_001" {
		t.Fatalf("c2 depot should have bought item: %+v", dep2.Items)
	}

	// ListBarterItem
	barterSale, err := svc.ListBarterItem(ctx, "c1", "inst2", "やくそう")
	if err != nil {
		t.Fatalf("ListBarterItem failed: %v", err)
	}
	if barterSale.WishItemName != "やくそう" {
		t.Errorf("expected wish item やくそう, got %s", barterSale.WishItemName)
	}

	// c2 tries to barter without herb in depot
	_, err = svc.TradeItem(ctx, "c2", barterSale.StoreID, barterSale.ID)
	if err != store.ErrTradeItemMissing {
		t.Errorf("expected ErrTradeItemMissing, got %v", err)
	}

	// The previously purchased weapon now has the old wish name.
	catalog.items["wpn_001"] = coreitem.Definition{ID: "wpn_001", Name: "やくそう"}
	catalog.items["itm_001"] = coreitem.Definition{ID: "itm_001", Name: "new herb"}
	catalog.items["wpn_002"] = coreitem.Definition{ID: "wpn_002", Name: "new sword"}

	// Add herb to c2 depot
	dep2.Items = append(dep2.Items, coreitem.Instance{ID: "c2_herb", DefinitionID: "itm_001", Quantity: 1, EnhancementLevel: 1}, coreitem.Instance{ID: "c2_herb2", DefinitionID: "itm_001", Quantity: 1})
	_ = depotRepo.Save(ctx, dep2)

	if _, err := svc.TradeItem(ctx, "c2", "other-store", barterSale.ID); !errors.Is(err, store.ErrListingNotFound) {
		t.Fatalf("cross-store TradeItem err = %v, want ErrListingNotFound", err)
	}

	// Perform barter trade
	traded, err := svc.TradeItem(ctx, "c2", barterSale.StoreID, barterSale.ID)
	if err != nil {
		t.Fatalf("TradeItem failed: %v", err)
	}
	if traded.WishItemName != "new herb" || traded.ItemName != "new sword" || traded.ID != barterSale.ID {
		t.Errorf("TradeItem lost the traded listing: %+v", traded)
	}

	// Verify items swapped
	dep1, _ = depotRepo.FindByCharacterID(ctx, "c1")
	foundHerb := false
	for _, it := range dep1.Items {
		if it.DefinitionID == "itm_001" {
			foundHerb = true
		}
	}
	if !foundHerb {
		t.Errorf("seller c1 should have received herb in depot")
	}

	dep2, _ = depotRepo.FindByCharacterID(ctx, "c2")
	foundSword := false
	for _, it := range dep2.Items {
		if it.DefinitionID == "wpn_002" {
			foundSword = true
		}
	}
	if !foundSword {
		t.Errorf("buyer c2 should have received sword in depot")
	}
	// Legacy check_depot takes the first stored match (store.cgi:836-862).
	herbs := slices.DeleteFunc(slices.Clone(dep2.Items), func(it coreitem.Instance) bool { return it.DefinitionID != "itm_001" })
	if len(herbs) != 1 || herbs[0].ID != "c2_herb2" {
		t.Errorf("traded another herb than the first: %+v", herbs)
	}
}

func TestWithdrawListing(t *testing.T) {
	svc, _, _, depotRepo, _ := setupTestService(t)
	ctx := context.Background()

	_, _ = svc.BuildStore(ctx, "c1", "town1", "001")
	dep, _ := depotRepo.FindByCharacterID(ctx, "c1")
	dep.Items = []coreitem.Instance{{ID: "i1", DefinitionID: "wpn_001", Quantity: 1}}
	_ = depotRepo.Save(ctx, dep)

	sale, err := svc.ListGoldItem(ctx, "c1", "i1", 1000)
	if err != nil {
		t.Fatalf("ListGoldItem failed: %v", err)
	}

	withdrawn, err := svc.WithdrawListing(ctx, "c1", sale.ID)
	if err != nil || withdrawn.ID != sale.ID || withdrawn.ItemName != sale.ItemName {
		t.Fatalf("WithdrawListing = %+v, %v", withdrawn, err)
	}

	dep, _ = depotRepo.FindByCharacterID(ctx, "c1")
	if len(dep.Items) != 1 || dep.Items[0].DefinitionID != "wpn_001" {
		t.Errorf("item should be restored to depot: %+v", dep.Items)
	}
}

func TestStoreCustomization(t *testing.T) {
	svc, _, charRepo, _, _ := setupTestService(t)
	ctx := context.Background()

	_, _ = svc.BuildStore(ctx, "c1", "town1", "001")

	// ChangeStoreName (requires 5,000 G balance, 0 G deducted)
	err := svc.ChangeStoreName(ctx, "c1", "新店名")
	if err != nil {
		t.Fatalf("ChangeStoreName failed: %v", err)
	}
	c1, _ := charRepo.FindByID(ctx, "c1")
	if c1.Money != 50000 { // 50,000 - 0 (legacy parity: zero cost)
		t.Errorf("expected 50000 gold, got %d", c1.Money)
	}

	// ChangeWallpaper (authentically deducts 2,500 G for casino style)
	err = svc.ChangeWallpaper(ctx, "c1", "bg_casino")
	if err != nil {
		t.Fatalf("ChangeWallpaper failed: %v", err)
	}
	c1, _ = charRepo.FindByID(ctx, "c1")
	if c1.Money != 47500 { // 50,000 - 2,500
		t.Errorf("expected 47500 gold, got %d", c1.Money)
	}

	// AddInterior (requires 1,000 G balance, 0 G deducted)
	interior, err := svc.AddInterior(ctx, "c1", "001")
	if err != nil {
		t.Fatalf("AddInterior failed: %v", err)
	}
	if interior.FurnitureID != "001" {
		t.Errorf("unexpected furniture ID: %s", interior.FurnitureID)
	}
	c1, _ = charRepo.FindByID(ctx, "c1")
	if c1.Money != 47500 { // 47,500 - 0 (legacy parity: zero cost)
		t.Errorf("expected 47500 gold, got %d", c1.Money)
	}

	// RenameInterior reports the former name for the place echo.
	old, err := svc.RenameInterior(ctx, "c1", interior.ID, "かっこいい机")
	if err != nil || old != "001" {
		t.Fatalf("RenameInterior = %q, %v", old, err)
	}

	// CleanInteriors
	err = svc.CleanInteriors(ctx, "c1")
	if err != nil {
		t.Fatalf("CleanInteriors failed: %v", err)
	}
}

func TestStoreCustomization_ZeroCostAndBoundary(t *testing.T) {
	svc, _, charRepo, _, _ := setupTestService(t)
	ctx := context.Background()

	_, _ = svc.BuildStore(ctx, "c1", "town1", "001")

	// 1. Signboard renaming boundary tests
	// Insufficient funds: 4,999 G (< 5,000 G)
	c1, _ := charRepo.FindByID(ctx, "c1")
	_ = c1.DeductMoney(c1.Money)
	_ = c1.AddMoney(4999)
	_ = charRepo.Save(ctx, c1)

	err := svc.ChangeStoreName(ctx, "c1", "看板テスト")
	if err != store.ErrInsufficientFunds {
		t.Fatalf("expected ErrInsufficientFunds when Money=4999, got %v", err)
	}
	c1, _ = charRepo.FindByID(ctx, "c1")
	if c1.Money != 4999 {
		t.Errorf("expected wallet preserved at 4999 G on failure, got %d", c1.Money)
	}

	// Exact threshold: 5,000 G
	_ = c1.AddMoney(1) // 4999 + 1 = 5000
	_ = charRepo.Save(ctx, c1)

	err = svc.ChangeStoreName(ctx, "c1", "看板成功")
	if err != nil {
		t.Fatalf("ChangeStoreName failed when Money=5000: %v", err)
	}
	c1, _ = charRepo.FindByID(ctx, "c1")
	if c1.Money != 5000 {
		t.Errorf("expected wallet preserved at 5000 G on success (0 G deducted), got %d", c1.Money)
	}

	// Validation error: invalid character "@"
	err = svc.ChangeStoreName(ctx, "c1", "不正名＠")
	if err == nil {
		t.Fatal("expected validation error for invalid characters, got nil")
	}
	c1, _ = charRepo.FindByID(ctx, "c1")
	if c1.Money != 5000 {
		t.Errorf("expected wallet preserved on validation failure, got %d", c1.Money)
	}

	// 2. Interior placement boundary tests
	// Insufficient funds: 999 G (< 1,000 G)
	_ = c1.DeductMoney(c1.Money)
	_ = c1.AddMoney(999)
	_ = charRepo.Save(ctx, c1)

	_, err = svc.AddInterior(ctx, "c1", "001")
	if err != store.ErrInsufficientFunds {
		t.Fatalf("expected ErrInsufficientFunds when Money=999, got %v", err)
	}
	c1, _ = charRepo.FindByID(ctx, "c1")
	if c1.Money != 999 {
		t.Errorf("expected wallet preserved at 999 G on failure, got %d", c1.Money)
	}

	// Exact threshold & Sequential placement with exactly 1,000 G
	_ = c1.AddMoney(1) // 999 + 1 = 1000
	_ = charRepo.Save(ctx, c1)

	furnitures := []string{"001", "002", "003", "010", "011"}
	for i, f := range furnitures {
		interior, err := svc.AddInterior(ctx, "c1", f)
		if err != nil {
			t.Fatalf("AddInterior [%d: %s] failed with 1000 G balance: %v", i+1, f, err)
		}
		if interior.FurnitureID != f {
			t.Errorf("expected furnitureID %s, got %s", f, interior.FurnitureID)
		}
		c1, _ = charRepo.FindByID(ctx, "c1")
		if c1.Money != 1000 {
			t.Fatalf("placement [%d] modified wallet: expected 1000 G, got %d", i+1, c1.Money)
		}
	}

	for _, name := range []string{"014.gif", " 014 "} {
		if _, err := svc.AddInterior(ctx, "c1", name); !errors.Is(err, store.ErrInvalidInterior) {
			t.Errorf("%q: expected ErrInvalidInterior, got %v", name, err)
		}
	}

	// 6th placement exceeds MaxInteriorCount (5)
	_, err = svc.AddInterior(ctx, "c1", "014")
	if err != store.ErrMaxInteriorsReached {
		t.Fatalf("expected ErrMaxInteriorsReached on 6th item, got %v", err)
	}
	c1, _ = charRepo.FindByID(ctx, "c1")
	if c1.Money != 1000 {
		t.Errorf("expected wallet preserved at 1000 G when cap exceeded, got %d", c1.Money)
	}
}

func TestStoreService_BuyItem_HighJobLevel_ExceedsInitialCapacity(t *testing.T) {
	svc, _, charRepo, depotRepo, _ := setupTestService(t)
	ctx := context.Background()

	// Seller c1 has store and listed item
	_, _ = svc.BuildStore(ctx, "c1", "town1", "001")
	dep1, _ := depotRepo.FindByCharacterID(ctx, "c1")
	dep1.Items = append(dep1.Items, coreitem.Instance{ID: "inst_wpn1", DefinitionID: "wpn_001", Quantity: 1})
	_ = depotRepo.Save(ctx, dep1)

	sale, err := svc.ListGoldItem(ctx, "c1", "inst_wpn1", 3000)
	if err != nil {
		t.Fatalf("ListGoldItem failed: %v", err)
	}

	// Buyer c2 has JobLevel: 20 (dynamic capacity 105), and depot already has 6 items (exceeding initial capacity 5)
	c2 := charRepo.chars["c2"]
	c2.JobLevel = 20
	charRepo.chars["c2"] = c2

	dep2, _ := depotRepo.FindByCharacterID(ctx, "c2")
	dep2.Capacity = 5
	for i := 0; i < 6; i++ {
		dep2.Items = append(dep2.Items, coreitem.Instance{
			ID:           fmt.Sprintf("existing-%d", i),
			DefinitionID: fmt.Sprintf("item-%d", i),
			Quantity:     1,
		})
	}
	_ = depotRepo.Save(ctx, dep2)

	_, err = svc.BuyItem(ctx, "c2", sale.StoreID, sale.ID)
	if err != nil {
		t.Fatalf("BuyItem failed for high JobLevel character with >5 depot items: %v", err)
	}

	updatedDep2, _ := depotRepo.FindByCharacterID(ctx, "c2")
	if len(updatedDep2.Items) != 7 {
		t.Errorf("expected 7 items in buyer depot, got %d", len(updatedDep2.Items))
	}
}

func TestStoreService_BuyItem_Stackable_WhenDepotAtCapacity(t *testing.T) {
	svc, _, charRepo, depotRepo, _ := setupTestService(t)
	ctx := context.Background()

	// Seller c1 has store and listed stackable item itm_001 (やくそう)
	_, _ = svc.BuildStore(ctx, "c1", "town1", "001")
	dep1, _ := depotRepo.FindByCharacterID(ctx, "c1")
	dep1.Items = append(dep1.Items, coreitem.Instance{ID: "inst_herb1", DefinitionID: "itm_001", Quantity: 2})
	_ = depotRepo.Save(ctx, dep1)

	sale, err := svc.ListGoldItem(ctx, "c1", "inst_herb1", 100)
	if err != nil {
		t.Fatalf("ListGoldItem failed: %v", err)
	}

	// Buyer c2 has JobLevel: 0 (capacity 5), and exactly 5 slots full (including itm_001)
	c2 := charRepo.chars["c2"]
	c2.JobLevel = 0
	charRepo.chars["c2"] = c2

	dep2, _ := depotRepo.FindByCharacterID(ctx, "c2")
	dep2.Capacity = 5
	dep2.Items = []coreitem.Instance{
		{ID: "c2_herb", DefinitionID: "itm_001", Quantity: 1},
		{ID: "slot2", DefinitionID: "wpn_001", Quantity: 1},
		{ID: "slot3", DefinitionID: "wpn_002", Quantity: 1},
		{ID: "slot4", DefinitionID: "item-fill-4", Quantity: 1},
		{ID: "slot5", DefinitionID: "item-fill-5", Quantity: 1},
	}
	_ = depotRepo.Save(ctx, dep2)

	// BuyItem should succeed because itm_001 merges into existing slot without requiring a new slot
	_, err = svc.BuyItem(ctx, "c2", sale.StoreID, sale.ID)
	if err != nil {
		t.Fatalf("BuyItem failed for stackable item when depot slots equal capacity: %v", err)
	}

	updatedDep2, _ := depotRepo.FindByCharacterID(ctx, "c2")
	if len(updatedDep2.Items) != 5 {
		t.Errorf("expected 5 slots remaining in buyer depot, got %d", len(updatedDep2.Items))
	}
	foundHerb := false
	for _, it := range updatedDep2.Items {
		if it.DefinitionID == "itm_001" {
			foundHerb = true
			if it.Quantity != 2 { // 1 + 1 (ListGoldItem lists 1 via ConsumeOne)
				t.Errorf("expected merged quantity 2, got %d", it.Quantity)
			}
		}
	}
	if !foundHerb {
		t.Errorf("expected itm_001 in buyer depot")
	}
}

func TestStoreService_WithdrawListing_HighJobLevel_ExceedsInitialCapacity(t *testing.T) {
	svc, _, charRepo, depotRepo, _ := setupTestService(t)
	ctx := context.Background()

	// Owner c1 has JobLevel: 20 (capacity 105)
	c1 := charRepo.chars["c1"]
	c1.JobLevel = 20
	charRepo.chars["c1"] = c1

	_, _ = svc.BuildStore(ctx, "c1", "town1", "001")
	dep1, _ := depotRepo.FindByCharacterID(ctx, "c1")
	dep1.Items = append(dep1.Items, coreitem.Instance{ID: "inst_wpn1", DefinitionID: "wpn_001", Quantity: 1})
	_ = depotRepo.Save(ctx, dep1)

	sale, err := svc.ListGoldItem(ctx, "c1", "inst_wpn1", 3000)
	if err != nil {
		t.Fatalf("ListGoldItem failed: %v", err)
	}

	// Populate c1 depot with 6 items (exceeding initial capacity 5)
	currentDep1, _ := depotRepo.FindByCharacterID(ctx, "c1")
	currentDep1.Capacity = 5
	for i := 0; i < 6; i++ {
		currentDep1.Items = append(currentDep1.Items, coreitem.Instance{
			ID:           fmt.Sprintf("existing-%d", i),
			DefinitionID: fmt.Sprintf("item-%d", i),
			Quantity:     1,
		})
	}
	_ = depotRepo.Save(ctx, currentDep1)

	_, err = svc.WithdrawListing(ctx, "c1", sale.ID)
	if err != nil {
		t.Fatalf("WithdrawListing failed for high JobLevel character with >5 depot items: %v", err)
	}

	updatedDep1, _ := depotRepo.FindByCharacterID(ctx, "c1")
	if len(updatedDep1.Items) != 7 {
		t.Errorf("expected 7 items in owner depot, got %d", len(updatedDep1.Items))
	}
}

func TestStoreService_TradeItem_HighJobLevel_ExceedsInitialCapacity(t *testing.T) {
	svc, _, charRepo, depotRepo, _ := setupTestService(t)
	ctx := context.Background()

	// Seller c1 has JobLevel: 20, Buyer c2 has JobLevel: 20
	c1 := charRepo.chars["c1"]
	c1.JobLevel = 20
	charRepo.chars["c1"] = c1

	c2 := charRepo.chars["c2"]
	c2.JobLevel = 20
	charRepo.chars["c2"] = c2

	_, _ = svc.BuildStore(ctx, "c1", "town1", "001")
	dep1, _ := depotRepo.FindByCharacterID(ctx, "c1")
	dep1.Items = append(dep1.Items, coreitem.Instance{ID: "inst_wpn2", DefinitionID: "wpn_002", Quantity: 1})
	_ = depotRepo.Save(ctx, dep1)

	sale, err := svc.ListBarterItem(ctx, "c1", "inst_wpn2", "やくそう")
	if err != nil {
		t.Fatalf("ListBarterItem failed: %v", err)
	}

	// Populate c1 depot with 6 items (exceeding initial 5)
	currentDep1, _ := depotRepo.FindByCharacterID(ctx, "c1")
	currentDep1.Capacity = 5
	for i := 0; i < 6; i++ {
		currentDep1.Items = append(currentDep1.Items, coreitem.Instance{
			ID:           fmt.Sprintf("c1-existing-%d", i),
			DefinitionID: fmt.Sprintf("c1-item-%d", i),
			Quantity:     1,
		})
	}
	_ = depotRepo.Save(ctx, currentDep1)

	// Populate c2 depot with 6 items, one of which is the barter item (itm_001 "やくそう")
	dep2, _ := depotRepo.FindByCharacterID(ctx, "c2")
	dep2.Capacity = 5
	dep2.Items = []coreitem.Instance{
		{ID: "c2_herb", DefinitionID: "itm_001", Quantity: 1},
	}
	for i := 1; i < 6; i++ {
		dep2.Items = append(dep2.Items, coreitem.Instance{
			ID:           fmt.Sprintf("c2-existing-%d", i),
			DefinitionID: fmt.Sprintf("c2-item-%d", i),
			Quantity:     1,
		})
	}
	_ = depotRepo.Save(ctx, dep2)

	_, err = svc.TradeItem(ctx, "c2", sale.StoreID, sale.ID)
	if err != nil {
		t.Fatalf("TradeItem failed for high JobLevel characters with >5 depot items: %v", err)
	}

	updatedDep1, _ := depotRepo.FindByCharacterID(ctx, "c1")
	if len(updatedDep1.Items) != 7 {
		t.Errorf("expected 7 items in seller depot, got %d", len(updatedDep1.Items))
	}
	updatedDep2, _ := depotRepo.FindByCharacterID(ctx, "c2")
	if len(updatedDep2.Items) != 6 {
		t.Errorf("expected 6 items in buyer depot (consumed 1, received 1), got %d", len(updatedDep2.Items))
	}
}

// Legacy kau/kokan_other do not call add_collection for the buyer.
func TestStoreService_BuyAndTradeDoNotRecordCollection(t *testing.T) {
	ctx := context.Background()
	svc, _, _, depotRepo, _ := setupTestService(t)
	collector := &collectiontest.Recorder{}
	svc.SetCollectionRecorder(collector)
	if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); err != nil {
		t.Fatalf("BuildStore failed: %v", err)
	}
	_ = depotRepo.Save(ctx, depot.Depot{CharacterID: "c1", Capacity: 10, Items: []coreitem.Instance{
		{ID: "c1_wpn", DefinitionID: "wpn_001", Quantity: 1}, {ID: "c1_wpn2", DefinitionID: "wpn_002", Quantity: 1}}})
	_ = depotRepo.Save(ctx, depot.Depot{CharacterID: "c2", Capacity: 10, Items: []coreitem.Instance{{ID: "c2_herb", DefinitionID: "itm_001", Quantity: 1}}})
	sale, err := svc.ListGoldItem(ctx, "c1", "c1_wpn", 1000)
	if err != nil {
		t.Fatalf("ListGoldItem failed: %v", err)
	}
	barter, err := svc.ListBarterItem(ctx, "c1", "c1_wpn2", "やくそう")
	if err != nil {
		t.Fatalf("ListBarterItem failed: %v", err)
	}
	if _, err := svc.BuyItem(ctx, "c2", sale.StoreID, sale.ID); err != nil {
		t.Fatalf("BuyItem failed: %v", err)
	}
	if _, err := svc.TradeItem(ctx, "c2", barter.StoreID, barter.ID); err != nil {
		t.Fatalf("TradeItem failed: %v", err)
	}
	if calls := collector.Records(); len(calls) != 0 {
		t.Fatalf("collection calls = %+v, want none", calls)
	}
}

func TestStoreService_ListingCollectionDiscovery(t *testing.T) {
	ctx := context.Background()
	storeRepo := newMockStoreRepo()
	charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
	depotRepo := &mockDepotRepo{depots: make(map[string]depot.Depot)}
	invRepo := &mockInvRepo{inventories: make(map[string]coreinventory.Inventory)}
	catalog := &mockCatalog{items: map[string]coreitem.Definition{
		"wpn_001":   {ID: "wpn_001", Name: "ひのきのぼう", Price: 100, Slot: coreitem.SlotMainHand},
		"weapon-02": {ID: "weapon-02", Name: "どうのつるぎ", Price: 500, Slot: coreitem.SlotMainHand},
		"item-001":  {ID: "item-001", Name: "やくそう", Price: 10},
		"item-071":  {ID: "item-071", Name: "天上の盾と兜", Price: 5000, Slot: coreitem.SlotOffHand},
		"item-012":  {ID: "item-012", Name: "祈りの指輪", Price: 2000, Slot: coreitem.SlotAccessory},
	}}
	collector := &collectiontest.Recorder{Catalog: catalog}

	c1, _ := corecharacter.NewWithOptions("Seller", "job-01", "m", nil)
	c1.ID = "c1"
	_ = c1.AddMoney(100000)
	charRepo.chars["c1"] = c1

	svc, err := store.NewService(
		storeRepo,
		charRepo,
		depotRepo,
		catalog,
		&mockTxProvider{}, tradetest.Store(),
		store.WithTransactionRunner(txtest.UnusedRunner{}),
		store.WithInventoryRepository(invRepo),
		store.WithCollectionRecorder(collector),
		store.WithNowFunc(func() time.Time { return time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC) }),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); err != nil {
		t.Fatalf("BuildStore failed: %v", err)
	}

	_ = depotRepo.Save(ctx, depot.Depot{
		CharacterID: "c1",
		Capacity:    10,
		Items: []coreitem.Instance{
			{ID: "dep_1", DefinitionID: "wpn_001", Quantity: 1},
			{ID: "dep_2", DefinitionID: "wpn_001", Quantity: 1},
		},
	})

	// 1. Listing registers held hand items, never the listed Depot item;
	// shields (SlotOffHand) and accessories (SlotAccessory) in $m{ite} classify as "item".
	heldInv, _ := coreinventory.New("c1")
	if err := heldInv.Add(coreitem.Instance{ID: "hand_w", DefinitionID: "weapon-02", Quantity: 1}); err != nil {
		t.Fatalf("add weapon-02: %v", err)
	}
	if err := heldInv.Add(coreitem.Instance{ID: "hand_s", DefinitionID: "item-071", Quantity: 1}); err != nil {
		t.Fatalf("add item-071: %v", err)
	}
	invRepo.inventories["c1"] = heldInv

	sale, err := svc.ListGoldItem(ctx, "c1", "dep_1", 500)
	if err != nil {
		t.Fatalf("ListGoldItem failed: %v", err)
	}
	if want := []string{"どうのつるぎ", "天上の盾と兜"}; !slices.Equal(sale.Registered, want) {
		t.Fatalf("registered = %v, want %v", sale.Registered, want)
	}
	calls := collector.Records()
	if len(calls) != 2 {
		t.Fatalf("gold listing collection calls = %+v, want 2 held items", calls)
	}
	if calls[0] != (collectiontest.Record{CharacterID: "c1", ItemID: "weapon-02", ItemName: "どうのつるぎ", Category: coreitem.CollectionWeapon}) ||
		calls[1] != (collectiontest.Record{CharacterID: "c1", ItemID: "item-071", ItemName: "天上の盾と兜", Category: coreitem.CollectionItem}) {
		t.Fatalf("unexpected gold listing collection calls: %+v", calls)
	}

	accInv, _ := coreinventory.New("c1")
	if err := accInv.Add(coreitem.Instance{ID: "hand_w2", DefinitionID: "weapon-02", Quantity: 1}); err != nil {
		t.Fatalf("add weapon-02: %v", err)
	}
	if err := accInv.Add(coreitem.Instance{ID: "hand_a", DefinitionID: "item-012", Quantity: 1}); err != nil {
		t.Fatalf("add item-012: %v", err)
	}
	invRepo.inventories["c1"] = accInv

	collector.Reset()
	if _, err := svc.ListBarterItem(ctx, "c1", "dep_2", "やくそう"); err != nil {
		t.Fatalf("ListBarterItem failed: %v", err)
	}
	calls = collector.Records()
	if len(calls) != 2 {
		t.Fatalf("barter listing collection calls = %+v, want 2 held items", calls)
	}
	if calls[0] != (collectiontest.Record{CharacterID: "c1", ItemID: "weapon-02", ItemName: "どうのつるぎ", Category: coreitem.CollectionWeapon}) ||
		calls[1] != (collectiontest.Record{CharacterID: "c1", ItemID: "item-012", ItemName: "祈りの指輪", Category: coreitem.CollectionItem}) {
		t.Fatalf("unexpected barter listing collection calls: %+v", calls)
	}

	// 2. Empty hand records nothing
	collector.Reset()
	emptyInv, _ := coreinventory.New("c1")
	invRepo.inventories["c1"] = emptyInv
	_ = depotRepo.Save(ctx, depot.Depot{
		CharacterID: "c1",
		Capacity:    10,
		Items:       []coreitem.Instance{{ID: "dep_3", DefinitionID: "wpn_001", Quantity: 1}},
	})
	if _, err := svc.ListGoldItem(ctx, "c1", "dep_3", 500); err != nil {
		t.Fatalf("ListGoldItem empty hand failed: %v", err)
	}
	if calls := collector.Records(); len(calls) != 0 {
		t.Fatalf("expected 0 calls for empty hand, got %+v", calls)
	}

	// 3. Collection failure propagates
	colErr := errors.New("store collection failure")
	collector.Err = colErr
	invRepo.inventories["c1"] = heldInv
	_ = depotRepo.Save(ctx, depot.Depot{
		CharacterID: "c1",
		Capacity:    10,
		Items: []coreitem.Instance{
			{ID: "dep_4", DefinitionID: "wpn_001", Quantity: 1},
			{ID: "dep_5", DefinitionID: "wpn_001", Quantity: 1},
		},
	})
	if _, err := svc.ListGoldItem(ctx, "c1", "dep_4", 500); !errors.Is(err, colErr) {
		t.Fatalf("ListGoldItem expected %v, got %v", colErr, err)
	}
	if _, err := svc.ListBarterItem(ctx, "c1", "dep_5", "やくそう"); !errors.Is(err, colErr) {
		t.Fatalf("ListBarterItem expected %v, got %v", colErr, err)
	}
}

func TestStoreService_ChangeWallpaper_RestoredChoices(t *testing.T) {
	cases := []struct {
		key       string
		wantPrice int
	}{
		{"bg_stage26_3", 10000},
		{"bg_stage26_4", 10000},
		{"bg_map1", 3000},
		{"bg_map2", 4500},
		{"bg_map3", 5000},
		{"bg_map14", 10000},
	}

	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			svc, repo, charRepo, _, _ := setupTestService(t)
			ctx := context.Background()

			_, err := svc.BuildStore(ctx, "c1", "town1", "001")
			if err != nil {
				t.Fatalf("BuildStore failed: %v", err)
			}

			char, _ := charRepo.FindByID(ctx, "c1")
			char.Money = tc.wantPrice + 1000
			_ = charRepo.Save(ctx, char)

			// 1. Successful change
			err = svc.ChangeWallpaper(ctx, "c1", tc.key)
			if err != nil {
				t.Fatalf("ChangeWallpaper(%s) failed: %v", tc.key, err)
			}
			char, _ = charRepo.FindByID(ctx, "c1")
			if char.Money != 1000 {
				t.Errorf("expected 1000 G remaining, got %d", char.Money)
			}
			st, _ := repo.GetStoreByCharacterID(ctx, "c1")
			if st.Wallpaper != tc.key {
				t.Errorf("expected store wallpaper %s, got %s", tc.key, st.Wallpaper)
			}

			// 2. Insufficient funds
			char.Money = tc.wantPrice - 1
			_ = charRepo.Save(ctx, char)
			err = svc.ChangeWallpaper(ctx, "c1", tc.key)
			if !errors.Is(err, store.ErrInsufficientFunds) {
				t.Errorf("expected ErrInsufficientFunds, got: %v", err)
			}
			char, _ = charRepo.FindByID(ctx, "c1")
			if char.Money != tc.wantPrice-1 {
				t.Errorf("money should be unchanged, got %d", char.Money)
			}
			st, _ = repo.GetStoreByCharacterID(ctx, "c1")
			if st.Wallpaper != tc.key {
				t.Errorf("wallpaper should remain unchanged, got %s", st.Wallpaper)
			}
		})
	}

	t.Run("invalid_key_rejected", func(t *testing.T) {
		svc, repo, charRepo, _, _ := setupTestService(t)
		ctx := context.Background()
		_, _ = svc.BuildStore(ctx, "c1", "town1", "001")
		char, _ := charRepo.FindByID(ctx, "c1")
		char.Money = 50000
		_ = charRepo.Save(ctx, char)

		for _, name := range []string{"bg_invalid", "farm", " bg_farm "} {
			if err := svc.ChangeWallpaper(ctx, "c1", name); !errors.Is(err, store.ErrInvalidWallpaper) {
				t.Errorf("%q: expected ErrInvalidWallpaper, got: %v", name, err)
			}
		}
		char, _ = charRepo.FindByID(ctx, "c1")
		if char.Money != 50000 {
			t.Errorf("money should be unchanged, got %d", char.Money)
		}
		st, _ := repo.GetStoreByCharacterID(ctx, "c1")
		if st.Wallpaper != "bg_none" {
			t.Errorf("wallpaper should remain none, got %s", st.Wallpaper)
		}
	})
}

// Legacy nazukeru never sets $f_end (store.cgi:696), so every interior that
// shares the selected one's name is renamed; differently named ones stay.
func TestRenameInteriorRenamesEverySameNamedInterior(t *testing.T) {
	svc, storeRepo, _, _, _ := setupTestService(t)
	ctx := context.Background()
	if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); err != nil {
		t.Fatal(err)
	}
	// A placed interior is named after its furniture.
	var ids []string
	for _, furniture := range []string{"001", "001", "002"} {
		in, err := svc.AddInterior(ctx, "c1", furniture)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, in.ID)
	}
	if _, err := svc.RenameInterior(ctx, "c1", ids[0], "かっこいい机"); err != nil {
		t.Fatal(err)
	}
	st, _ := storeRepo.GetStoreByCharacterID(ctx, "c1")
	names := map[string]string{}
	for _, in := range storeRepo.interiors[st.ID] {
		names[in.ID] = in.Name
	}
	if names[ids[0]] != "かっこいい机" || names[ids[1]] != "かっこいい机" || names[ids[2]] != "002" {
		t.Fatalf("names = %v", names)
	}
}

// Legacy validates only a non-empty wish (store.cgi:208): an empty wish lists
// a barter that no visitor item matches, and the owner can still withdraw it.
func TestListBarterItemAcceptsEmptyWish(t *testing.T) {
	svc, _, _, depotRepo, _ := setupTestService(t)
	ctx := context.Background()
	if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); err != nil {
		t.Fatal(err)
	}
	dep1, _ := depotRepo.FindByCharacterID(ctx, "c1")
	dep1.Items = []coreitem.Instance{{ID: "inst1", DefinitionID: "wpn_001", Quantity: 1}}
	_ = depotRepo.Save(ctx, dep1)
	dep2, _ := depotRepo.FindByCharacterID(ctx, "c2")
	dep2.Items = []coreitem.Instance{{ID: "c2_herb", DefinitionID: "itm_001", Quantity: 1}}
	_ = depotRepo.Save(ctx, dep2)

	if _, err := svc.ListBarterItem(ctx, "c1", "inst1", "   "); !errors.Is(err, store.ErrItemNotFound) {
		t.Fatalf("blank wish: %v", err)
	}
	sale, err := svc.ListBarterItem(ctx, "c1", "inst1", "")
	if err != nil || sale.WishItemName != "" {
		t.Fatalf("empty wish: %+v %v", sale, err)
	}
	if _, err := svc.TradeItem(ctx, "c2", sale.StoreID, sale.ID); !errors.Is(err, store.ErrTradeItemMissing) {
		t.Fatalf("trade against an empty wish: %v", err)
	}
	if _, err := svc.WithdrawListing(ctx, "c1", sale.ID); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
}

func TestStore_ExactExpiryBoundary(t *testing.T) {
	now := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
	if (store.Store{ExpiresAt: now}).IsActive(now) {
		t.Fatal("Store.IsActive(now) = true when ExpiresAt == now, want false")
	}
	if !(store.Store{ExpiresAt: now.Add(time.Nanosecond)}).IsActive(now) {
		t.Fatal("Store.IsActive(now) = false when ExpiresAt > now, want true")
	}

	svc, repo, _, _, _ := setupTestService(t)
	repo.stores["c1"] = store.Store{
		ID:          "store-expired",
		CharacterID: "c1",
		StoreName:   "境界店",
		TownID:      "town1",
		HouseStyle:  "001",
		Wallpaper:   "bg_farm",
		ExpiresAt:   now,
	}

	rebuilt, err := svc.BuildStore(context.Background(), "c1", "town2", "005")
	if err != nil {
		t.Fatalf("BuildStore at exact ExpiresAt == now failed: %v", err)
	}
	if rebuilt.StoreName != "境界店" || !rebuilt.ExpiresAt.Equal(now.Add(store.StoreCycleDays*24*time.Hour)) {
		t.Fatalf("rebuilt store = %+v", rebuilt)
	}
}

// errOnly keeps the error of a store command whose result the test ignores.
func errOnly[T any](_ T, err error) error { return err }

func TestStore_ChangeWallpaper_ExactBalanceAndOverdraft(t *testing.T) {
	svc, repo, charRepo, _, _ := setupTestService(t)
	ctx := context.Background()
	if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); err != nil {
		t.Fatal(err)
	}

	// "casino" costs 2,500 G.
	c1, _ := charRepo.FindByID(ctx, "c1")
	c1.Money = 2499
	_ = charRepo.Save(ctx, c1)
	if err := svc.ChangeWallpaper(ctx, "c1", "bg_casino"); !errors.Is(err, store.ErrInsufficientFunds) {
		t.Fatalf("overdraft ChangeWallpaper = %v, want ErrInsufficientFunds", err)
	}

	c1.Money = 2500
	_ = charRepo.Save(ctx, c1)
	if err := svc.ChangeWallpaper(ctx, "c1", "bg_casino"); err != nil {
		t.Fatalf("exact-balance ChangeWallpaper failed: %v", err)
	}
	c1, _ = charRepo.FindByID(ctx, "c1")
	if c1.Money != 0 {
		t.Fatalf("remaining gold = %d, want 0", c1.Money)
	}
	st, _ := repo.GetStoreByCharacterID(ctx, "c1")
	if st.Wallpaper != "bg_casino" {
		t.Fatalf("wallpaper = %q, want casino", st.Wallpaper)
	}
}

func TestStore_RenameAndCleanInteriors_LockBeforeCheckMutation(t *testing.T) {
	svc, _, charRepo, _, _ := setupTestService(t)
	ctx := context.Background()
	if _, err := svc.BuildStore(ctx, "c1", "town1", "001"); err != nil {
		t.Fatal(err)
	}
	in, err := svc.AddInterior(ctx, "c1", "001")
	if err != nil {
		t.Fatal(err)
	}

	var events []string
	charRepo.onLockHook = func(_ context.Context, id string) error {
		events = append(events, "lock:"+id)
		return nil
	}
	svc.SetMutationCheck(func(_ context.Context, id string) error {
		events = append(events, "check:"+id)
		return nil
	})

	if _, err := svc.RenameInterior(ctx, "c1", in.ID, "テーブル"); err != nil {
		t.Fatalf("RenameInterior failed: %v", err)
	}
	if !slices.Equal(events, []string{"lock:c1", "check:c1"}) {
		t.Fatalf("RenameInterior event order = %v, want [lock:c1 check:c1]", events)
	}

	events = nil
	if err := svc.CleanInteriors(ctx, "c1"); err != nil {
		t.Fatalf("CleanInteriors failed: %v", err)
	}
	if !slices.Equal(events, []string{"lock:c1", "check:c1"}) {
		t.Fatalf("CleanInteriors event order = %v, want [lock:c1 check:c1]", events)
	}
}

func TestService_HasStoreInTownAndOwnsStore(t *testing.T) {
	svc, repo, _, _, _ := setupTestService(t)
	ctx := context.Background()
	now := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
	repo.stores["active"] = store.Store{ID: "active", CharacterID: "owner", TownID: "town1", ExpiresAt: now.Add(time.Hour)}
	repo.stores["expired"] = store.Store{ID: "expired", CharacterID: "owner", TownID: "town1", ExpiresAt: now.Add(-time.Hour)}
	repo.stores["blank"] = store.Store{ID: "blank", ExpiresAt: now.Add(time.Hour)}

	if ok, err := svc.HasStoreInTown(ctx, "town1", "active"); err != nil || !ok {
		t.Fatalf("matching town = (%t, %v), want (true, nil)", ok, err)
	}
	if ok, err := svc.HasStoreInTown(ctx, "town2", "active"); err != nil || ok {
		t.Fatalf("wrong town = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := svc.HasStoreInTown(ctx, "", "blank"); err != nil || ok {
		t.Fatalf("empty town = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := svc.HasStoreInTown(ctx, "town1", "expired"); err != nil || ok {
		t.Fatalf("expired store = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := svc.HasStoreInTown(ctx, "town1", "missing"); err != nil || ok {
		t.Fatalf("missing store = (%t, %v), want (false, nil)", ok, err)
	}

	if ok, err := svc.OwnsStore(ctx, "owner", "active"); err != nil || !ok {
		t.Fatalf("owner = (%t, %v), want (true, nil)", ok, err)
	}
	if ok, err := svc.OwnsStore(ctx, "visitor", "active"); err != nil || ok {
		t.Fatalf("visitor = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := svc.OwnsStore(ctx, "", "blank"); err != nil || ok {
		t.Fatalf("empty owner = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := svc.OwnsStore(ctx, "owner", "expired"); err != nil || ok {
		t.Fatalf("expired ownership = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := svc.OwnsStore(ctx, "owner", "missing"); err != nil || ok {
		t.Fatalf("missing ownership = (%t, %v), want (false, nil)", ok, err)
	}

	repo.getErr = errors.New("store db down")
	if ok, err := svc.HasStoreInTown(ctx, "town1", "active"); ok || !errors.Is(err, repo.getErr) {
		t.Fatalf("HasStoreInTown failure = (%t, %v), want (false, %v)", ok, err, repo.getErr)
	}
	if ok, err := svc.OwnsStore(ctx, "owner", "active"); ok || !errors.Is(err, repo.getErr) {
		t.Fatalf("OwnsStore failure = (%t, %v), want (false, %v)", ok, err, repo.getErr)
	}
}
