package database

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/fleamarket"
	"github.com/witchcraze/party2re/internal/id"
)

type FleaMarketRepository struct {
	db *sql.DB
}

func NewFleaMarketRepository(db *sql.DB) (*FleaMarketRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &FleaMarketRepository{db: db}, nil
}

func (r *FleaMarketRepository) CreateListing(ctx context.Context, listing fleamarket.Listing) error {
	if listing.ID == "" {
		listing.ID = id.New()
	}
	if listing.CreatedAt.IsZero() {
		listing.CreatedAt = time.Now().UTC()
	}

	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO fleamarket_listings (
			id, listing_no, seller_character_id, seller_name, item_id, item_name, item_category, enhancement_level,
			price, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, listing.ID, listing.Number, listing.SellerCharacterID, listing.SellerName, listing.ItemID, listing.ItemName, listing.ItemCategory, listing.EnhancementLevel,
		listing.Price, listing.CreatedAt)
	return err
}

func (r *FleaMarketRepository) scanListing(row scanner) (fleamarket.Listing, error) {
	var l fleamarket.Listing
	err := row.Scan(
		&l.ID,
		&l.Number,
		&l.SellerCharacterID,
		&l.SellerName,
		&l.ItemID,
		&l.ItemName,
		&l.ItemCategory,
		&l.EnhancementLevel,
		&l.Price,
		&l.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return fleamarket.Listing{}, fleamarket.ErrListingNotFound
	}
	if err != nil {
		return fleamarket.Listing{}, err
	}

	return l, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func (r *FleaMarketRepository) GetListingByIDForUpdate(ctx context.Context, listingID string) (fleamarket.Listing, error) {
	// EXISTS filters soft-banned sellers without acquiring FOR UPDATE locks on characters/players out of rank order.
	row := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT f.id, f.listing_no, f.seller_character_id, f.seller_name, f.item_id, f.item_name, f.item_category, f.enhancement_level,
		       f.price, f.created_at
		FROM fleamarket_listings f
		WHERE f.id = ?
		  AND EXISTS (
		      SELECT 1
		      FROM characters c
		      JOIN players p ON p.id = c.player_id
		      WHERE c.id = f.seller_character_id AND p.banned_at IS NULL
		  )
		FOR UPDATE
	`, listingID)
	return r.scanListing(row)
}

func (r *FleaMarketRepository) CountActiveListings(ctx context.Context) (int, error) {
	var total int
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM fleamarket_listings f
		JOIN characters c ON c.id = f.seller_character_id
		JOIN players p ON p.id = c.player_id AND p.banned_at IS NULL
	`).Scan(&total)
	if err != nil {
		return 0, err
	}
	return total, nil
}

// ListActiveListings orders by legacy kind, item number, price and listing number
// (free.cgi list_sort); id keeps pages stable.
func (r *FleaMarketRepository) ListActiveListings(ctx context.Context, limit, offset int) ([]fleamarket.Listing, int, error) {
	total, err := r.CountActiveListings(ctx)
	if err != nil {
		return nil, 0, err
	}

	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT f.id, f.listing_no, f.seller_character_id, f.seller_name, f.item_id, f.item_name, f.item_category, f.enhancement_level,
		       f.price, f.created_at
		FROM fleamarket_listings f
		JOIN characters c ON c.id = f.seller_character_id
		JOIN players p ON p.id = c.player_id AND p.banned_at IS NULL
		ORDER BY FIELD(SUBSTRING_INDEX(f.item_id, '-', 1), 'weapon', 'armor', 'item'),
		         CAST(SUBSTRING_INDEX(f.item_id, '-', -1) AS UNSIGNED), f.price, f.listing_no, f.id
		LIMIT ? OFFSET ?
	`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	listings := []fleamarket.Listing{}
	for rows.Next() {
		l, err := r.scanListing(rows)
		if err != nil {
			return nil, 0, err
		}
		listings = append(listings, l)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	return listings, total, nil
}

func (r *FleaMarketRepository) GetActiveListingsBySeller(ctx context.Context, sellerCharacterID string) ([]fleamarket.Listing, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT id, listing_no, seller_character_id, seller_name, item_id, item_name, item_category, enhancement_level,
		       price, created_at
		FROM fleamarket_listings
		WHERE seller_character_id = ?
		ORDER BY created_at DESC, id
	`, sellerCharacterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	listings := []fleamarket.Listing{}
	for rows.Next() {
		l, err := r.scanListing(rows)
		if err != nil {
			return nil, err
		}
		listings = append(listings, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return listings, nil
}

func (r *FleaMarketRepository) CountActiveListingsBySeller(ctx context.Context, sellerCharacterID string) (int, error) {
	var count int
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM fleamarket_listings
		WHERE seller_character_id = ?
	`, sellerCharacterID).Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, nil
}

// LockListingCapacityForUpdate holds the market-wide row for the transaction.
// READ COMMITTED has no gap locks, so locking listing rows cannot serialize inserts.
func (r *FleaMarketRepository) LockListingCapacityForUpdate(ctx context.Context) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO fleamarket_capacity_lock (id) VALUES (1)
		ON DUPLICATE KEY UPDATE id = id
	`)
	return err
}

func (r *FleaMarketRepository) ActiveListingNumbers(ctx context.Context) ([]int, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT listing_no
		FROM fleamarket_listings
		ORDER BY listing_no
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	numbers := []int{}
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		numbers = append(numbers, n)
	}
	return numbers, rows.Err()
}

func (r *FleaMarketRepository) DeleteListing(ctx context.Context, listingID string) error {
	result, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `DELETE FROM fleamarket_listings WHERE id = ?`, listingID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fleamarket.ErrListingNotFound
	}
	return nil
}
