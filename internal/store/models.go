package store

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/validation"
)

const (
	StorePrice         = 50000
	StoreCycleDays     = 90
	MaxTownStores      = 10
	NameChangePrice    = 5000
	MaxInteriorCount   = 5
	InteriorPrice      = 1000
	BaseMaxListings    = 10
	MaxStoreNameLen    = 8
	MaxInteriorNameLen = 8

	SaleTypeGold   = "gold"
	SaleTypeBarter = "barter"
)

var (
	ErrNilDependency        = errors.New("store dependency is nil")
	ErrStoreNotFound        = errors.New("store not found")
	ErrAlreadyOwnsStore     = errors.New("character already owns a store")
	ErrTownMaxStoresReached = errors.New("maximum stores reached in this town")
	ErrInvalidTownID        = errors.New("invalid town id")
	ErrInvalidHouseStyle    = errors.New("invalid house style for town")
	ErrInsufficientFunds    = errors.New("insufficient funds")
	ErrMaxListingsReached   = errors.New("maximum store listings reached")
	ErrInvalidPrice         = errors.New("price must be between 1 and 999,999 gold")
	ErrItemNotFound         = errors.New("item not found in depot")
	ErrStoreExpired         = errors.New("store has expired")
	ErrCannotBuyOwnItem     = errors.New("cannot purchase from your own store")
	ErrCannotTradeOwnItem   = errors.New("cannot trade with your own store")
	ErrListingNotFound      = errors.New("listing not found")
	ErrTradeItemMissing     = errors.New("required barter item not found in depot")
	ErrMaxInteriorsReached  = errors.New("maximum interiors reached")
	ErrInvalidInterior      = errors.New("invalid interior furniture")
	ErrInteriorNotFound     = errors.New("interior not found")
	ErrInvalidStoreName     = errors.New("invalid store name")
	ErrStoreNameTaken       = errors.New("store name already exists")
	ErrInvalidWallpaper     = errors.New("invalid wallpaper")
	ErrInvalidInteriorName  = errors.New("invalid interior name")
	ErrCharacterNotFound    = errors.New("character not found")
)

var ValidFurnitures = map[string]bool{
	"001": true, "002": true, "003": true, "010": true, "011": true,
	"014": true, "015": true, "016": true, "017": true, "018": true,
	"019": true, "020": true, "021": true, "022": true, "023": true,
}

type Store struct {
	ID          string    `json:"id"`
	CharacterID string    `json:"character_id"`
	TownID      string    `json:"town_id"`
	StoreName   string    `json:"store_name"`
	HouseStyle  string    `json:"house_style"`
	Wallpaper   string    `json:"wallpaper"`
	ExpiresAt   time.Time `json:"expires_at"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (s Store) IsActive(now time.Time) bool {
	return now.Before(s.ExpiresAt)
}

// TownStore is an active store in a town with its owner's name, whom a renamed
// store's signboard no longer gives.
type TownStore struct {
	Store
	OwnerName string `json:"owner_name"`
}

type Sale struct {
	ID                   string    `json:"id"`
	StoreID              string    `json:"store_id"`
	CharacterID          string    `json:"character_id"`
	SlotNumber           int       `json:"slot_number"`
	ItemDefinitionID     string    `json:"item_definition_id"`
	ItemName             string    `json:"item_name"`
	Quantity             int       `json:"quantity"`
	EnhancementLevel     int       `json:"enhancement_level"`
	SaleType             string    `json:"sale_type"`
	Price                int       `json:"price"`
	WishItemDefinitionID string    `json:"-"`
	WishItemName         string    `json:"wish_item_name"`
	CreatedAt            time.Time `json:"created_at"`
	// Registered names the held items this listing newly entered in the item collection.
	Registered []string `json:"-"`
}

type Interior struct {
	ID          string    `json:"id"`
	StoreID     string    `json:"store_id"`
	CharacterID string    `json:"character_id"`
	FurnitureID string    `json:"furniture_id"`
	Name        string    `json:"name"`
	SlotIndex   int       `json:"slot_index"`
	CreatedAt   time.Time `json:"created_at"`
}

// Appearance is the asset ID of the interior's picture (store.cgi:651).
func (in Interior) Appearance() string { return "item_" + in.FurnitureID }

// MaxListings calculates the listing capacity according to legacy formula:
// 10 + overStore * 2 (10..20)
func MaxListings(overStore int) int {
	if overStore < 0 {
		overStore = 0
	}
	if overStore > corecharacter.MaxLimitBreakTier {
		overStore = corecharacter.MaxLimitBreakTier
	}
	return BaseMaxListings + overStore*2
}

// ValidateStoreName applies the legacy ＠かんばん rules: 1..8 characters, no
// whitespace and none of , ; " ' & < > \ / @ ＠.
func ValidateStoreName(name string) error {
	if !validLegacyName(name, MaxStoreNameLen, validation.NameChars+validation.FullwidthAt) {
		return ErrInvalidStoreName
	}
	return nil
}

// ValidateInteriorName applies the legacy ＠なづける rules: 1..8 characters,
// no whitespace and none of , ; " ' & < > ＠ (ASCII @ and / are allowed).
func ValidateInteriorName(name string) error {
	if !validLegacyName(name, MaxInteriorNameLen, validation.MarkupChars+validation.FullwidthAt) {
		return ErrInvalidInteriorName
	}
	return nil
}

func validLegacyName(name string, maxLen int, forbidden string) bool {
	name = validation.StripLegacyText(name)
	n := utf8.RuneCountInString(name)
	return n > 0 && n <= maxLen &&
		!validation.ContainsWhitespace(name) &&
		validation.CheckText(name) == nil &&
		!strings.ContainsAny(name, forbidden)
}
