package god

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/message"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

//go:embed wishes.json
var defaultWishesData []byte

var wishes = mustLoadDefaultWishes()

// wishKinds registers every wish the executors handle and whether it grants a
// fixed amount defined in wishes.json.
var wishKinds = map[Realm]map[string]bool{
	RealmHeaven: {
		WishStats: true, WishSP: true, WishMoney: true, WishCasinoCoins: true, WishSmallMedals: true,
		WishLotteryTickets: true, WishGuildRank: true, WishRefresh: true,
		WishGuildGorgeous: false, WishAllOrbs: false, WishCelestialDragon: false, WishGodOfNewWorld: false,
		WishOrtega: false, WishCat: false, WishEroticBook: false, WishAlchemyRecipe: false, WishLover: false,
		WishLimitBreakLevel: false, WishRestoreLevelLimit: false, WishSecretMaid: false,
	},
	RealmUnderworld: {
		WishExpandDepot: false, WishExpandMonster: false, WishExpandJobMemory: false,
		WishExpandFleaMarket: false, WishExpandShopStore: false,
	},
}

type wishDefinition struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Amount      int    `json:"amount"`
}

type wishCatalog struct {
	lists   map[Realm][]Wish
	amounts map[string]int
}

func mustLoadDefaultWishes() wishCatalog {
	catalog, err := loadWishCatalog(defaultWishesData)
	if err != nil {
		panic(fmt.Sprintf("god: %v", err))
	}
	return catalog
}

func loadWishCatalog(data []byte) (wishCatalog, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var file struct {
		Heaven     []wishDefinition `json:"heaven"`
		Underworld []wishDefinition `json:"underworld"`
	}
	if err := dec.Decode(&file); err != nil {
		return wishCatalog{}, fmt.Errorf("decode wish catalog: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return wishCatalog{}, errors.New("decode wish catalog: unexpected trailing content")
	}

	catalog := wishCatalog{lists: map[Realm][]Wish{}, amounts: map[string]int{}}
	names := map[string]bool{}
	for realm, defs := range map[Realm][]wishDefinition{RealmHeaven: file.Heaven, RealmUnderworld: file.Underworld} {
		seen := map[string]bool{}
		for _, def := range defs {
			grantsAmount, known := wishKinds[realm][def.ID]
			if !known || seen[def.ID] {
				return wishCatalog{}, fmt.Errorf("%s wish %q is unknown or duplicated", realm, def.ID)
			}
			seen[def.ID] = true
			if def.Name == "" || strings.TrimSpace(def.Name) != def.Name || names[def.Name] {
				return wishCatalog{}, fmt.Errorf("wish %s name %q is blank, padded or duplicated", def.ID, def.Name)
			}
			names[def.Name] = true
			if def.Amount < 0 || grantsAmount != (def.Amount > 0) {
				return wishCatalog{}, fmt.Errorf("wish %s has invalid amount %d", def.ID, def.Amount)
			}
			description, err := def.describe()
			if err != nil {
				return wishCatalog{}, err
			}
			catalog.lists[realm] = append(catalog.lists[realm], Wish{ID: def.ID, Name: def.Name, Realm: realm, Description: description})
			catalog.amounts[def.ID] = def.Amount
		}
		if len(seen) != len(wishKinds[realm]) {
			return wishCatalog{}, fmt.Errorf("%s has %d wishes, want %d", realm, len(seen), len(wishKinds[realm]))
		}
	}
	return catalog, nil
}

// describe fills the granted amount into the description: {amount} as plain
// digits, {amount_comma} with separators, {amount_man} in units of 10,000.
func (d wishDefinition) describe() (string, error) {
	if d.Description == "" || strings.TrimSpace(d.Description) != d.Description {
		return "", fmt.Errorf("wish %s description is blank or padded", d.ID)
	}
	text := d.Description
	if d.Amount > 0 {
		pairs := []string{
			"{amount}", strconv.Itoa(d.Amount),
			"{amount_comma}", message.NewPrinter(language.Japanese).Sprint(d.Amount),
		}
		if d.Amount%10000 == 0 {
			pairs = append(pairs, "{amount_man}", strconv.Itoa(d.Amount/10000))
		}
		text = strings.NewReplacer(pairs...).Replace(text)
		if text == d.Description {
			return "", fmt.Errorf("wish %s description does not show its amount", d.ID)
		}
	}
	if strings.ContainsAny(text, "{}") {
		return "", fmt.Errorf("wish %s description has an unusable placeholder", d.ID)
	}
	return text, nil
}

// buildHeavenWishes lists the heaven wishes offered for the character state and guild membership.
func buildHeavenWishes(char corecharacter.Character, inGuild bool) []Wish {
	var offered []Wish
	for _, wish := range wishes.lists[RealmHeaven] {
		wish.Available = true
		switch wish.ID {
		case WishStats:
			wish.Available = !char.OverLevel
		case WishGuildRank, WishGuildGorgeous:
			wish.Available = inGuild
		case WishCelestialDragon:
			wish.Available = char.JobID != "job-70" && char.OldJobID != "job-70" && char.JobID != "70" && char.OldJobID != "70"
		case WishLimitBreakLevel:
			if char.Level < 99 || char.OverLevel || char.JobMemory.IsTemporary() {
				continue
			}
		case WishRestoreLevelLimit:
			if !char.OverLevel {
				continue
			}
		case WishSecretMaid: // offered by the god's inspection, not the list
			continue
		}
		offered = append(offered, wish)
	}
	return offered
}

// SecretMaidWish returns the wish the god's inspection offers outside the list.
func SecretMaidWish() Wish {
	wish := catalogWish(wishes.lists[RealmHeaven], WishSecretMaid)
	wish.Available = true
	return wish
}

func heavenCatalogWish(char corecharacter.Character, id string) Wish {
	if id == WishSecretMaid {
		return SecretMaidWish()
	}
	return catalogWish(buildHeavenWishes(char, false), id)
}

// underworldTier returns the limit-break tier the wish raises, or nil for an unknown wish.
func underworldTier(char *corecharacter.Character, id string) *int {
	switch id {
	case WishExpandDepot:
		return &char.OverDepot
	case WishExpandMonster:
		return &char.OverMonster
	case WishExpandJobMemory:
		return &char.OverFuture
	case WishExpandFleaMarket:
		return &char.OverFlea
	case WishExpandShopStore:
		return &char.OverStore
	default:
		return nil
	}
}

// buildUnderworldWishes lists the underworld wishes with the character's tiers.
func buildUnderworldWishes(char corecharacter.Character) []Wish {
	var offered []Wish
	for _, wish := range wishes.lists[RealmUnderworld] {
		tier := *underworldTier(&char, wish.ID)
		wish.Available = tier < MaxLimitBreakTier
		wish.CurrentTier, wish.MaxTier = tier, MaxLimitBreakTier
		offered = append(offered, wish)
	}
	return offered
}
