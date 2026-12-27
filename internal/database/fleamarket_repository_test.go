package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/fleamarket"
	"github.com/witchcraze/party2re/internal/id"
)

// Requires a dedicated DB: ActiveListingNumbers and ListActiveListings assert market-wide counts.
func TestFleaMarketRepository_Database(t *testing.T) {
	db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "fleamarket_listings")

	ctx := context.Background()

	seller, err := database.CreateTestCharacter(ctx, db, "FleaSeller")
	if err != nil {
		t.Fatal(err)
	}

	repo, err := database.NewFleaMarketRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)

	// 1. CreateListing
	listingID := id.New()
	listing := fleamarket.Listing{
		ID:                listingID,
		Number:            7,
		SellerCharacterID: seller.ID,
		SellerName:        seller.Name,
		ItemID:            "wea-sword",
		ItemName:          "銅の剣",
		ItemCategory:      "main-hand",
		Price:             250,
		CreatedAt:         now,
	}

	if err := repo.CreateListing(ctx, listing); err != nil {
		t.Fatalf("failed to create listing: %v", err)
	}

	// 2. GetListingByIDForUpdate
	fetched, err := repo.GetListingByIDForUpdate(ctx, listingID)
	if err != nil {
		t.Fatalf("GetListingByIDForUpdate failed: %v", err)
	}
	if fetched.ID != listingID || fetched.SellerName != seller.Name || fetched.Price != 250 || fetched.Number != 7 {
		t.Errorf("unexpected fetched listing: %+v", fetched)
	}

	// 3. CountActiveListingsBySeller and ActiveListingNumbers
	count, err := repo.CountActiveListingsBySeller(ctx, seller.ID)
	if err != nil {
		t.Fatalf("CountActiveListingsBySeller failed: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 active listing, got %d", count)
	}

	numbersBefore, err := repo.ActiveListingNumbers(ctx)
	if err != nil {
		t.Fatalf("ActiveListingNumbers failed: %v", err)
	}
	if len(numbersBefore) != 1 || numbersBefore[0] != listing.Number {
		t.Errorf("expected the listing's number %d, got %v", listing.Number, numbersBefore)
	}

	// 4. ListActiveListings
	activeList, total, err := repo.ListActiveListings(ctx, 10, 0)
	if err != nil {
		t.Fatalf("ListActiveListings failed: %v", err)
	}
	if total != 1 || len(activeList) != 1 || activeList[0].ID != listingID {
		t.Errorf("expected listing %s (total 1), got total %d, list %+v", listingID, total, activeList)
	}

	// 5. GetActiveListingsBySeller
	sellerListings, err := repo.GetActiveListingsBySeller(ctx, seller.ID)
	if err != nil {
		t.Fatalf("GetActiveListingsBySeller failed: %v", err)
	}
	if len(sellerListings) != 1 {
		t.Errorf("expected 1 seller listing, got %d", len(sellerListings))
	}

	// 6. DeleteListing
	if err := repo.DeleteListing(ctx, listingID); err != nil {
		t.Fatalf("DeleteListing failed: %v", err)
	}
	if _, err := repo.GetListingByIDForUpdate(ctx, listingID); !errors.Is(err, fleamarket.ErrListingNotFound) {
		t.Fatalf("GetListingByIDForUpdate after delete = %v, want ErrListingNotFound", err)
	}

	// Count should now be 0
	countAfter, err := repo.CountActiveListingsBySeller(ctx, seller.ID)
	if err != nil {
		t.Fatalf("CountActiveListingsBySeller after sell failed: %v", err)
	}
	if countAfter != 0 {
		t.Errorf("expected 0 active listings after sell, got %d", countAfter)
	}

	numbersAfter, err := repo.ActiveListingNumbers(ctx)
	if err != nil {
		t.Fatalf("ActiveListingNumbers after sell failed: %v", err)
	}
	if len(numbersAfter) != 0 {
		t.Errorf("expected no active numbers after sell, got %v", numbersAfter)
	}

	// 7. A listing ends once.
	if err := repo.DeleteListing(ctx, listingID); !errors.Is(err, fleamarket.ErrListingNotFound) {
		t.Errorf("second DeleteListing = %v, want ErrListingNotFound", err)
	}
}

// Requires a dedicated DB: ListActiveListings and ActiveListingNumbers are market-wide.
func TestFleaMarketRepository_ExcludeSoftBannedSellers(t *testing.T) {
	db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "fleamarket_listings")
	ctx := context.Background()

	activeSeller, err := database.CreateTestCharacter(ctx, db, "ActiveFlea")
	if err != nil {
		t.Fatal(err)
	}
	bannedSeller, err := database.CreateTestCharacter(ctx, db, "BannedFlea")
	if err != nil {
		t.Fatal(err)
	}

	repo, err := database.NewFleaMarketRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	activeListing := fleamarket.Listing{
		ID:                id.New(),
		Number:            1,
		SellerCharacterID: activeSeller.ID,
		SellerName:        activeSeller.Name,
		ItemID:            "weapon-01",
		ItemName:          "銅の剣",
		ItemCategory:      "main-hand",
		Price:             250,
		CreatedAt:         now,
	}
	bannedListing := fleamarket.Listing{
		ID:                id.New(),
		Number:            2,
		SellerCharacterID: bannedSeller.ID,
		SellerName:        bannedSeller.Name,
		ItemID:            "armor-01",
		ItemName:          "布の服",
		ItemCategory:      "body",
		Price:             300,
		CreatedAt:         now.Add(time.Second),
	}

	for _, l := range []fleamarket.Listing{activeListing, bannedListing} {
		if err := repo.CreateListing(ctx, l); err != nil {
			t.Fatalf("CreateListing(%s): %v", l.ID, err)
		}
	}

	if _, err := db.ExecContext(ctx, "UPDATE players SET banned_at = ? WHERE id = ?", now, bannedSeller.PlayerID); err != nil {
		t.Fatalf("soft-ban seller: %v", err)
	}

	// ListActiveListings excludes soft-banned seller from both rows and total.
	got, total, err := repo.ListActiveListings(ctx, 10, 0)
	if err != nil {
		t.Fatalf("ListActiveListings: %v", err)
	}
	if total != 1 || len(got) != 1 || got[0].ID != activeListing.ID {
		t.Fatalf("ListActiveListings = (total=%d, %+v), want total=1 with %s", total, got, activeListing.ID)
	}

	// GetListingByIDForUpdate returns active seller's listing and rejects soft-banned seller's listing.
	fetched, err := repo.GetListingByIDForUpdate(ctx, activeListing.ID)
	if err != nil {
		t.Fatalf("GetListingByIDForUpdate(active): %v", err)
	}
	if fetched.ID != activeListing.ID || fetched.SellerCharacterID != activeSeller.ID {
		t.Fatalf("GetListingByIDForUpdate(active) = %+v, want %s", fetched, activeListing.ID)
	}
	if _, err := repo.GetListingByIDForUpdate(ctx, bannedListing.ID); !errors.Is(err, fleamarket.ErrListingNotFound) {
		t.Fatalf("GetListingByIDForUpdate(banned) = %v, want %v", err, fleamarket.ErrListingNotFound)
	}

	// ActiveListingNumbers retains all persisted listing_no values.
	numbers, err := repo.ActiveListingNumbers(ctx)
	if err != nil {
		t.Fatalf("ActiveListingNumbers: %v", err)
	}
	if len(numbers) != 2 || numbers[0] != 1 || numbers[1] != 2 {
		t.Fatalf("ActiveListingNumbers = %v, want [1 2]", numbers)
	}

	// GetListingByIDForUpdate locks only fleamarket_listings, not players (Rank 1) or characters (Rank 2).
	err = database.RunInTx(ctx, db, func(txCtx context.Context) error {
		if _, err := repo.GetListingByIDForUpdate(txCtx, activeListing.ID); err != nil {
			return err
		}
		lockCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return database.RunInTx(lockCtx, db, func(otherTx context.Context) error {
			exec := database.ExecutorFromContext(otherTx, db)
			var playerID, charID string
			if err := exec.QueryRowContext(
				otherTx,
				"SELECT id FROM players WHERE id = ? FOR UPDATE",
				activeSeller.PlayerID,
			).Scan(&playerID); err != nil {
				return err
			}
			return exec.QueryRowContext(
				otherTx,
				"SELECT id FROM characters WHERE id = ? FOR UPDATE",
				activeSeller.ID,
			).Scan(&charID)
		})
	})
	if err != nil {
		t.Fatalf("players or characters row was locked by GetListingByIDForUpdate: %v", err)
	}
}
