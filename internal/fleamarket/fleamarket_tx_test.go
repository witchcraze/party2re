package fleamarket_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/fleamarket"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestFleaMarketService_PurchaseListing(t *testing.T) {
	ctx := context.Background()
	repo := newMockFleaMarketRepo()
	charRepo := newMockCharRepo()
	depotRepo := newMockDepotRepo()
	itemDefs := &mockItemDefs{}
	svc, err := fleamarket.NewService(repo, charRepo, depotRepo, fleamarket.WithTransactionProvider(txtest.Passthrough{}), fleamarket.WithItemDefinitionProvider(itemDefs))
	if err != nil {
		t.Fatal(err)
	}
	payments := &mockPaymentHolder{}
	svc.SetPaymentHolder(payments)

	sellerID := "char-seller-2"
	buyerID := "char-buyer-1"

	charRepo.characters[sellerID] = corecharacter.Character{
		ID:    sellerID,
		Name:  "SellerAlice",
		Money: 1000,
	}
	charRepo.characters[buyerID] = corecharacter.Character{
		ID:    buyerID,
		Name:  "BuyerBob",
		Money: 2000,
	}

	sellerDepot, _ := depot.NewDepotWithCapacity(sellerID, 0, 0, 0)
	sellerDepot.Capacity = 20
	inst, _ := coreitem.NewInstance("wea-sword", 1)
	_ = sellerDepot.AddItem(inst)
	_ = depotRepo.Save(ctx, sellerDepot)

	now := time.Now().UTC()
	listing, err := svc.CreateListing(ctx, sellerID, "wea-sword", 450, now)
	if err != nil {
		t.Fatalf("CreateListing failed: %v", err)
	}

	// 1. Seller cannot buy own listing
	_, err = svc.PurchaseListing(ctx, sellerID, listing.ID, now)
	if !errors.Is(err, fleamarket.ErrCannotBuyOwnListing) {
		t.Errorf("expected ErrCannotBuyOwnListing, got %v", err)
	}

	// 2. Buyer with insufficient funds
	poorBuyerID := "char-poor"
	charRepo.characters[poorBuyerID] = corecharacter.Character{
		ID:    poorBuyerID,
		Name:  "PoorGuy",
		Money: 100,
	}
	_, err = svc.PurchaseListing(ctx, poorBuyerID, listing.ID, now)
	if !errors.Is(err, fleamarket.ErrInsufficientGold) {
		t.Errorf("expected ErrInsufficientGold, got %v", err)
	}

	// 3. Successful Purchase
	result, err := svc.PurchaseListing(ctx, buyerID, listing.ID, now)
	if err != nil {
		t.Fatalf("PurchaseListing failed: %v", err)
	}

	if result.Listing.Status != fleamarket.StatusSold {
		t.Errorf("expected StatusSold, got %s", result.Listing.Status)
	}
	if result.BuyerGold != 1550 {
		t.Errorf("expected buyer gold 1550, got %d", result.BuyerGold)
	}
	sellerAfter, _ := charRepo.FindByID(ctx, sellerID)
	if sellerAfter.Money != 1000 {
		t.Errorf("expected seller wallet unchanged at 1000, got %d", sellerAfter.Money)
	}
	if len(payments.held) != 1 || payments.held[0] != (heldPayment{recipientID: sellerID, buyerName: "BuyerBob", amount: 450}) {
		t.Errorf("expected held payment {sellerID, BuyerBob, 450}, got %+v", payments.held)
	}

	// Verify buyer received item in their depot
	buyerDepot, _ := depotRepo.FindByCharacterID(ctx, buyerID)
	if len(buyerDepot.Items) != 1 || buyerDepot.Items[0].DefinitionID != "wea-sword" {
		t.Errorf("expected buyer depot to contain 1 wea-sword, got %+v", buyerDepot.Items)
	}

	// 4. Double purchase on already sold listing fails
	_, err = svc.PurchaseListing(ctx, buyerID, listing.ID, now)
	if !errors.Is(err, fleamarket.ErrListingNotActive) {
		t.Errorf("expected ErrListingNotActive for sold listing, got %v", err)
	}
}

func TestFleaMarketService_PurchaseListing_DepotFullDeliversOverCapacity(t *testing.T) {
	ctx := context.Background()
	repo := newMockFleaMarketRepo()
	charRepo := newMockCharRepo()
	depotRepo := newMockDepotRepo()
	itemDefs := &mockItemDefs{}
	svc, err := fleamarket.NewService(repo, charRepo, depotRepo, fleamarket.WithTransactionProvider(txtest.Passthrough{}), fleamarket.WithItemDefinitionProvider(itemDefs))
	if err != nil {
		t.Fatal(err)
	}
	payments := &mockPaymentHolder{}
	svc.SetPaymentHolder(payments)

	sellerID := "char-seller-full"
	buyerID := "char-buyer-full"

	charRepo.characters[sellerID] = corecharacter.Character{ID: sellerID, Name: "Seller", Money: 1000}
	charRepo.characters[buyerID] = corecharacter.Character{ID: buyerID, Name: "Buyer", Money: 5000}

	sellerDepot, _ := depot.NewDepotWithCapacity(sellerID, 0, 0, 0)
	sellerDepot.Capacity = 20
	inst, _ := coreitem.NewInstance("wea-sword", 1)
	_ = sellerDepot.AddItem(inst)
	_ = depotRepo.Save(ctx, sellerDepot)

	// Fill buyer depot to maximum capacity (5 items)
	buyerDepot, _ := depot.NewDepotWithCapacity(buyerID, 0, 0, 0)
	buyerDepot.Capacity = 5
	for i := 0; i < buyerDepot.Capacity; i++ {
		fillInst, _ := coreitem.NewInstance(fmt.Sprintf("item-fill-%d", i), 1)
		_ = buyerDepot.AddItem(fillInst)
	}
	_ = depotRepo.Save(ctx, buyerDepot)

	now := time.Now().UTC()
	listing, err := svc.CreateListing(ctx, sellerID, "wea-sword", 500, now)
	if err != nil {
		t.Fatalf("CreateListing failed: %v", err)
	}

	// free.cgi:161-171 delivers through send_item without a capacity check.
	if _, err = svc.PurchaseListing(ctx, buyerID, listing.ID, now); err != nil {
		t.Fatalf("purchase into full depot: %v", err)
	}
	got, _ := depotRepo.FindByCharacterID(ctx, buyerID)
	if len(got.Items) != 6 || got.Quantity("wea-sword") != 1 {
		t.Errorf("expected the sword as a 6th slot, got %+v", got.Items)
	}
}

func TestFleaMarketService_CancelListing(t *testing.T) {
	ctx := context.Background()
	repo := newMockFleaMarketRepo()
	charRepo := newMockCharRepo()
	depotRepo := newMockDepotRepo()
	itemDefs := &mockItemDefs{}
	svc, err := fleamarket.NewService(repo, charRepo, depotRepo, fleamarket.WithTransactionProvider(txtest.Passthrough{}), fleamarket.WithItemDefinitionProvider(itemDefs))
	if err != nil {
		t.Fatal(err)
	}
	payments := &mockPaymentHolder{}
	svc.SetPaymentHolder(payments)

	sellerID := "char-seller-3"
	otherID := "char-other"

	charRepo.characters[sellerID] = corecharacter.Character{
		ID:    sellerID,
		Name:  "SellerCharlie",
		Money: 100,
	}
	charRepo.characters[otherID] = corecharacter.Character{
		ID:    otherID,
		Name:  "OtherGuy",
		Money: 100,
	}

	sellerDepot, _ := depot.NewDepotWithCapacity(sellerID, 0, 0, 0)
	sellerDepot.Capacity = 20
	inst, _ := coreitem.NewInstance("item-herb", 1)
	_ = sellerDepot.AddItem(inst)
	_ = depotRepo.Save(ctx, sellerDepot)

	now := time.Now().UTC()
	listing, err := svc.CreateListing(ctx, sellerID, "item-herb", 50, now)
	if err != nil {
		t.Fatalf("CreateListing failed: %v", err)
	}

	// 1. Non-seller cannot cancel
	_, err = svc.CancelListing(ctx, otherID, listing.ID)
	if !errors.Is(err, fleamarket.ErrUnauthorizedSeller) {
		t.Errorf("expected ErrUnauthorizedSeller, got %v", err)
	}

	// 2. Seller cancels listing
	cancelled, err := svc.CancelListing(ctx, sellerID, listing.ID)
	if err != nil {
		t.Fatalf("CancelListing failed: %v", err)
	}
	if cancelled.Status != fleamarket.StatusCancelled {
		t.Errorf("expected StatusCancelled, got %s", cancelled.Status)
	}

	// Item returned to seller depot
	updatedDepot, _ := depotRepo.FindByCharacterID(ctx, sellerID)
	if len(updatedDepot.Items) != 1 || updatedDepot.Items[0].DefinitionID != "item-herb" {
		t.Errorf("expected 1 item-herb in seller depot, got %+v", updatedDepot.Items)
	}

	// 3. Cancelling already cancelled listing fails
	_, err = svc.CancelListing(ctx, sellerID, listing.ID)
	if !errors.Is(err, fleamarket.ErrListingNotActive) {
		t.Errorf("expected ErrListingNotActive, got %v", err)
	}
}

func TestFleaMarketService_CancelListing_DepotFullReturnsOverCapacity(t *testing.T) {
	ctx := context.Background()
	repo := newMockFleaMarketRepo()
	charRepo := newMockCharRepo()
	depotRepo := newMockDepotRepo()
	itemDefs := &mockItemDefs{}
	svc, err := fleamarket.NewService(repo, charRepo, depotRepo, fleamarket.WithTransactionProvider(txtest.Passthrough{}), fleamarket.WithItemDefinitionProvider(itemDefs))
	if err != nil {
		t.Fatal(err)
	}
	payments := &mockPaymentHolder{}
	svc.SetPaymentHolder(payments)

	sellerID := "char-seller-cancelfull"
	charRepo.characters[sellerID] = corecharacter.Character{ID: sellerID, Name: "SellerCancel"}

	sellerDepot, _ := depot.NewDepotWithCapacity(sellerID, 0, 0, 0)
	sellerDepot.Capacity = 5
	inst, _ := coreitem.NewInstance("item-herb", 1)
	_ = sellerDepot.AddItem(inst)
	_ = depotRepo.Save(ctx, sellerDepot)

	now := time.Now().UTC()
	listing, err := svc.CreateListing(ctx, sellerID, "item-herb", 50, now)
	if err != nil {
		t.Fatalf("CreateListing failed: %v", err)
	}

	// Now fill seller's depot to maximum (Capacity is 5, item was consumed so currently 0 items)
	fillDepot, _ := depotRepo.FindByCharacterID(ctx, sellerID)
	for i := 0; i < fillDepot.Capacity; i++ {
		fillInst, _ := coreitem.NewInstance(fmt.Sprintf("item-fill-%d", i), 1)
		_ = fillDepot.AddItem(fillInst)
	}
	_ = depotRepo.Save(ctx, fillDepot)

	// free.cgi:257-271 returns the item through send_item without a capacity check.
	if _, err = svc.CancelListing(ctx, sellerID, listing.ID); err != nil {
		t.Fatalf("cancel into full depot: %v", err)
	}
	got, _ := depotRepo.FindByCharacterID(ctx, sellerID)
	if len(got.Items) != 6 || got.Quantity("item-herb") != 1 {
		t.Errorf("expected the herb as a 6th slot, got %+v", got.Items)
	}
}

func TestFleaMarketService_QueriesAndPagination(t *testing.T) {
	ctx := context.Background()
	repo := newMockFleaMarketRepo()
	charRepo := newMockCharRepo()
	depotRepo := newMockDepotRepo()
	itemDefs := &mockItemDefs{}
	svc, err := fleamarket.NewService(repo, charRepo, depotRepo, fleamarket.WithTransactionProvider(txtest.Passthrough{}), fleamarket.WithItemDefinitionProvider(itemDefs))
	if err != nil {
		t.Fatal(err)
	}
	payments := &mockPaymentHolder{}
	svc.SetPaymentHolder(payments)

	sellerID := "char-seller-p"
	charRepo.characters[sellerID] = corecharacter.Character{ID: sellerID, Name: "SellerP"}
	sellerDepot, _ := depot.NewDepotWithCapacity(sellerID, 0, 0, 0)
	sellerDepot.Capacity = 20
	inst, _ := coreitem.NewInstance("item-herb", 10)
	_ = sellerDepot.AddItem(inst)
	_ = depotRepo.Save(ctx, sellerDepot)

	now := time.Now().UTC()
	var createdIDs []string
	for i := 0; i < 3; i++ {
		l, err := svc.CreateListing(ctx, sellerID, "item-herb", 100+i*10, now)
		if err != nil {
			t.Fatalf("failed to create listing %d: %v", i, err)
		}
		createdIDs = append(createdIDs, l.ID)
	}

	// 1. ListActiveListings
	listings, total, err := svc.ListActiveListings(ctx, 2, 0)
	if err != nil {
		t.Fatalf("ListActiveListings failed: %v", err)
	}
	if total != 3 || len(listings) != 2 {
		t.Errorf("expected total 3, page length 2, got total %d, length %d", total, len(listings))
	}

	// 2. GetActiveCharacterListings
	sellerListings, err := svc.GetActiveCharacterListings(ctx, sellerID)
	if err != nil {
		t.Fatalf("GetActiveCharacterListings failed: %v", err)
	}
	if len(sellerListings) != 3 {
		t.Errorf("expected 3 listings for seller, got %d", len(sellerListings))
	}

	// 4. Invalid input checks
	if _, err := svc.GetActiveCharacterListings(ctx, ""); !errors.Is(err, fleamarket.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for empty character ID, got %v", err)
	}
	if _, err := svc.CreateListing(ctx, "", "item-herb", 100, now); !errors.Is(err, fleamarket.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for empty seller ID, got %v", err)
	}
	if _, err := svc.PurchaseListing(ctx, "", createdIDs[0], now); !errors.Is(err, fleamarket.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for empty buyer ID, got %v", err)
	}
	if _, err := svc.CancelListing(ctx, "", createdIDs[0]); !errors.Is(err, fleamarket.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for empty seller ID in CancelListing, got %v", err)
	}
}

func TestFleaMarketService_PurchaseListing_HighJobLevel_ExceedsInitialCapacity(t *testing.T) {
	ctx := context.Background()
	repo := newMockFleaMarketRepo()
	charRepo := newMockCharRepo()
	depotRepo := newMockDepotRepo()
	itemDefs := &mockItemDefs{}
	svc, err := fleamarket.NewService(repo, charRepo, depotRepo, fleamarket.WithTransactionProvider(txtest.Passthrough{}), fleamarket.WithItemDefinitionProvider(itemDefs))
	if err != nil {
		t.Fatal(err)
	}
	payments := &mockPaymentHolder{}
	svc.SetPaymentHolder(payments)

	sellerID := "seller-hj"
	buyerID := "buyer-hj"

	charRepo.characters[sellerID] = corecharacter.Character{
		ID:    sellerID,
		Name:  "SellerHJ",
		Money: 0,
	}
	charRepo.characters[buyerID] = corecharacter.Character{
		ID:       buyerID,
		Name:     "BuyerHJ",
		JobLevel: 20, // dynamic depot capacity = 20*5+5 = 105
		Money:    1000,
	}

	// Seller depot with listing item
	sellerDepot, _ := depot.NewDepotWithCapacity(sellerID, 0, 0, 0)
	sellerDepot.Capacity = 20
	herbInst, _ := coreitem.NewInstance("item-herb", 1)
	_ = sellerDepot.AddItem(herbInst)
	_ = depotRepo.Save(ctx, sellerDepot)

	// Buyer depot populated with 6 distinct items (exceeds initial capacity of 5)
	buyerDepot, _ := depot.NewDepotWithCapacity(buyerID, 0, 0, 0)
	for i := 0; i < 6; i++ {
		fillInst, _ := coreitem.NewInstance(fmt.Sprintf("item-fill-%d", i), 1)
		buyerDepot.Items = append(buyerDepot.Items, fillInst)
	}
	_ = depotRepo.Save(ctx, buyerDepot)

	now := time.Now().UTC()
	listing, err := svc.CreateListing(ctx, sellerID, "item-herb", 100, now)
	if err != nil {
		t.Fatalf("CreateListing failed: %v", err)
	}

	result, err := svc.PurchaseListing(ctx, buyerID, listing.ID, now)
	if err != nil {
		t.Fatalf("PurchaseListing failed for high JobLevel character with >5 depot items: %v", err)
	}
	if result.BuyerGold != 900 {
		t.Errorf("expected buyer gold 900, got %d", result.BuyerGold)
	}

	updatedBuyerDepot, _ := depotRepo.FindByCharacterID(ctx, buyerID)
	if len(updatedBuyerDepot.Items) != 7 {
		t.Errorf("expected 7 items in buyer depot, got %d", len(updatedBuyerDepot.Items))
	}
}

type strictDepotRepo struct {
	depots map[string]depot.Depot
}

func TestFleaMarketService_PurchaseListing_NoBuyerDepot_FindOrCreate(t *testing.T) {
	ctx := context.Background()
	repo := newMockFleaMarketRepo()
	charRepo := newMockCharRepo()

	// Create depotRepo that returns ErrNotFound initially for the buyer
	depotRepo := newMockDepotRepo()
	itemDefs := &mockItemDefs{}

	_ = depotRepo
	sellerID := "char-seller-new"
	buyerID := "char-buyer-no-depot"

	charRepo.characters[sellerID] = corecharacter.Character{
		ID:    sellerID,
		Name:  "Seller",
		Money: 0,
	}
	charRepo.characters[buyerID] = corecharacter.Character{
		ID:       buyerID,
		Name:     "Buyer",
		Money:    1000,
		JobLevel: 1,
	}

	// Make sure seller has a depot and the item
	sellerDepot, _ := depot.NewDepotWithCapacity(sellerID, 0, 0, 0)
	sellerDepot.Capacity = 20
	herbInst, _ := coreitem.NewInstance("item-herb", 1)
	_ = sellerDepot.AddItem(herbInst)
	_ = depotRepo.Save(ctx, sellerDepot)

	// ensure buyer depot does not exist initially in our mock map so FindOrCreate will initialize it
	// In mockDepotRepo, FindByCharacterID auto-initializes. Let's make it act like missing depot
	// actually we just check it succeeds because FindOrCreate handles missing via FindByCharacterIDForUpdate
	// To truly test FindOrCreate lazy initialization, we'd need FindByCharacterIDForUpdate to return ErrDepotNotFound
	// Let's modify mockDepotRepo specifically for this test

	// We'll create a local implementation of DepotRepository to strictly simulate ErrNotFound
	sdr := &strictDepotRepo{depots: make(map[string]depot.Depot)}
	sdr.depots[sellerID] = sellerDepot

	svc2, err := fleamarket.NewService(repo, charRepo, sdr,
		fleamarket.WithTransactionProvider(txtest.Passthrough{}),
		fleamarket.WithItemDefinitionProvider(itemDefs),
		fleamarket.WithPaymentHolder(&mockPaymentHolder{}),
	)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	listing, err := svc2.CreateListing(ctx, sellerID, "item-herb", 100, now)
	if err != nil {
		t.Fatalf("CreateListing failed: %v", err)
	}

	result, err := svc2.PurchaseListing(ctx, buyerID, listing.ID, now)
	if err != nil {
		t.Fatalf("PurchaseListing failed with strict depot repo: %v", err)
	}

	if result.BuyerGold != 900 {
		t.Errorf("expected buyer gold 900, got %d", result.BuyerGold)
	}

	updatedBuyerDepot, ok := sdr.depots[buyerID]
	if !ok {
		t.Fatalf("buyer depot was not saved")
	}
	if len(updatedBuyerDepot.Items) != 1 {
		t.Errorf("expected 1 item in buyer depot, got %d", len(updatedBuyerDepot.Items))
	}
	if updatedBuyerDepot.Capacity != 10 { // level 1: 1*5 + 5
		t.Errorf("expected capacity 10, got %d", updatedBuyerDepot.Capacity)
	}
}

func (m *strictDepotRepo) FindByCharacterID(ctx context.Context, characterID string) (depot.Depot, error) {
	d, ok := m.depots[characterID]
	if !ok {
		return depot.Depot{}, depot.ErrNotFound
	}
	return d, nil
}

func (m *strictDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *strictDepotRepo) Save(ctx context.Context, d depot.Depot) error {
	m.depots[d.CharacterID] = d
	return nil
}

func TestFleaMarketService_CancelListing_HighJobLevel_ExceedsInitialCapacity(t *testing.T) {
	ctx := context.Background()
	repo := newMockFleaMarketRepo()
	charRepo := newMockCharRepo()
	depotRepo := newMockDepotRepo()
	itemDefs := &mockItemDefs{}
	svc, err := fleamarket.NewService(repo, charRepo, depotRepo, fleamarket.WithTransactionProvider(txtest.Passthrough{}), fleamarket.WithItemDefinitionProvider(itemDefs))
	if err != nil {
		t.Fatal(err)
	}
	payments := &mockPaymentHolder{}
	svc.SetPaymentHolder(payments)

	sellerID := "seller-cancel-hj"
	charRepo.characters[sellerID] = corecharacter.Character{
		ID:       sellerID,
		Name:     "SellerCancelHJ",
		JobLevel: 20, // dynamic capacity = 105
	}

	sellerDepot, _ := depot.NewDepotWithCapacity(sellerID, 0, 0, 0)
	sellerDepot.Capacity = 20
	herbInst, _ := coreitem.NewInstance("item-herb", 1)
	_ = sellerDepot.AddItem(herbInst)
	_ = depotRepo.Save(ctx, sellerDepot)

	now := time.Now().UTC()
	listing, err := svc.CreateListing(ctx, sellerID, "item-herb", 100, now)
	if err != nil {
		t.Fatalf("CreateListing failed: %v", err)
	}

	// Populate seller depot with 6 items (exceeding initial capacity of 5)
	currentDepot, _ := depotRepo.FindByCharacterID(ctx, sellerID)
	for i := 0; i < 6; i++ {
		fillInst, _ := coreitem.NewInstance(fmt.Sprintf("item-fill-%d", i), 1)
		currentDepot.Items = append(currentDepot.Items, fillInst)
	}
	_ = depotRepo.Save(ctx, currentDepot)

	cancelled, err := svc.CancelListing(ctx, sellerID, listing.ID)
	if err != nil {
		t.Fatalf("CancelListing failed for high JobLevel character with >5 depot items: %v", err)
	}
	if cancelled.Status != fleamarket.StatusCancelled {
		t.Errorf("expected StatusCancelled, got %s", cancelled.Status)
	}

	updatedSellerDepot, _ := depotRepo.FindByCharacterID(ctx, sellerID)
	if len(updatedSellerDepot.Items) != 7 {
		t.Errorf("expected 7 items in seller depot, got %d", len(updatedSellerDepot.Items))
	}
}

type mockRollbackTx struct {
	repo      *mockFleaMarketRepo
	charRepo  *mockCharRepo
	depotRepo *mockDepotRepo
}

func (m *mockRollbackTx) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	listings := make(map[string]fleamarket.Listing, len(m.repo.listings))
	for k, v := range m.repo.listings {
		listings[k] = v
	}
	chars := make(map[string]corecharacter.Character, len(m.charRepo.characters))
	for k, v := range m.charRepo.characters {
		chars[k] = v
	}
	depots := make(map[string]depot.Depot, len(m.depotRepo.depots))
	for k, v := range m.depotRepo.depots {
		cp := v
		cp.Items = append([]coreitem.Instance(nil), v.Items...)
		depots[k] = cp
	}
	if err := fn(ctx); err != nil {
		m.repo.listings = listings
		m.charRepo.characters = chars
		m.depotRepo.depots = depots
		return err
	}
	return nil
}

func TestFleaMarketService_PurchaseListing_AtWalletCap(t *testing.T) {
	ctx := context.Background()
	repo := newMockFleaMarketRepo()
	charRepo := newMockCharRepo()
	depotRepo := newMockDepotRepo()
	payments := &mockPaymentHolder{}

	svc, err := fleamarket.NewService(repo, charRepo, depotRepo,
		fleamarket.WithTransactionProvider(txtest.Passthrough{}),
		fleamarket.WithItemDefinitionProvider(&mockItemDefs{}),
		fleamarket.WithPaymentHolder(payments),
	)
	if err != nil {
		t.Fatal(err)
	}

	sellerID := "char-seller-cap"
	buyerID := "char-buyer-cap"
	charRepo.characters[sellerID] = corecharacter.Character{ID: sellerID, Name: "SellerCap", Money: corecharacter.MaxMoney}
	charRepo.characters[buyerID] = corecharacter.Character{ID: buyerID, Name: "BuyerCap", Money: 1000}

	sellerDepot, _ := depot.NewDepotWithCapacity(sellerID, 0, 0, 0)
	inst, _ := coreitem.NewInstance("wea-sword", 1)
	_ = sellerDepot.AddItem(inst)
	_ = depotRepo.Save(ctx, sellerDepot)

	now := time.Now().UTC()
	listing, err := svc.CreateListing(ctx, sellerID, "wea-sword", 300, now)
	if err != nil {
		t.Fatalf("CreateListing failed: %v", err)
	}

	result, err := svc.PurchaseListing(ctx, buyerID, listing.ID, now)
	if err != nil {
		t.Fatalf("PurchaseListing at wallet cap failed: %v", err)
	}
	if result.BuyerGold != 700 {
		t.Errorf("expected buyer gold 700, got %d", result.BuyerGold)
	}
	sellerAfter, _ := charRepo.FindByID(ctx, sellerID)
	if sellerAfter.Money != corecharacter.MaxMoney {
		t.Errorf("expected seller wallet unchanged at %d, got %d", corecharacter.MaxMoney, sellerAfter.Money)
	}
	if len(payments.held) != 1 || payments.held[0] != (heldPayment{recipientID: sellerID, buyerName: "BuyerCap", amount: 300}) {
		t.Errorf("expected held payment {sellerID, BuyerCap, 300}, got %+v", payments.held)
	}
}

func TestFleaMarketService_PurchaseListing_PaymentHoldFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	repo := newMockFleaMarketRepo()
	charRepo := newMockCharRepo()
	depotRepo := newMockDepotRepo()
	tx := &mockRollbackTx{repo: repo, charRepo: charRepo, depotRepo: depotRepo}
	holdErr := errors.New("remittance failure")
	payments := &mockPaymentHolder{err: holdErr}

	svc, _ := fleamarket.NewService(repo, charRepo, depotRepo,
		fleamarket.WithTransactionProvider(tx),
		fleamarket.WithItemDefinitionProvider(&mockItemDefs{}),
		fleamarket.WithPaymentHolder(payments),
	)

	sellerID := "char-seller-rb"
	buyerID := "char-buyer-rb"
	charRepo.characters[sellerID] = corecharacter.Character{ID: sellerID, Name: "SellerRB", Money: 500}
	charRepo.characters[buyerID] = corecharacter.Character{ID: buyerID, Name: "BuyerRB", Money: 1000}

	sellerDepot, _ := depot.NewDepotWithCapacity(sellerID, 0, 0, 0)
	inst, _ := coreitem.NewInstance("wea-sword", 1)
	_ = sellerDepot.AddItem(inst)
	_ = depotRepo.Save(ctx, sellerDepot)

	now := time.Now().UTC()
	listing, err := svc.CreateListing(ctx, sellerID, "wea-sword", 300, now)
	if err != nil {
		t.Fatalf("CreateListing failed: %v", err)
	}

	if _, err := svc.PurchaseListing(ctx, buyerID, listing.ID, now); !errors.Is(err, holdErr) {
		t.Fatalf("expected hold error, got %v", err)
	}

	buyerAfter, _ := charRepo.FindByID(ctx, buyerID)
	if buyerAfter.Money != 1000 {
		t.Errorf("expected buyer gold rolled back to 1000, got %d", buyerAfter.Money)
	}
	buyerDepot, _ := depotRepo.FindByCharacterID(ctx, buyerID)
	if len(buyerDepot.Items) != 0 {
		t.Errorf("expected buyer depot empty after rollback, got %+v", buyerDepot.Items)
	}
	persistedListing, _ := repo.GetListingByIDForUpdate(ctx, listing.ID)
	if persistedListing.Status != fleamarket.StatusActive {
		t.Errorf("expected listing active after rollback, got %s", persistedListing.Status)
	}
}
