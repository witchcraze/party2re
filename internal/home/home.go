package home

import (
	"errors"
	"strings"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/validation"
)

var (
	ErrInvalidSender        = errors.New("sender character ID cannot be empty")
	ErrInvalidRecipient     = errors.New("recipient character ID cannot be empty")
	ErrEmptyContent         = errors.New("letter content cannot be empty")
	ErrContentTooLong       = errors.New("letter content exceeds the maximum length")
	ErrLetterThrottled      = errors.New("letters cannot be sent consecutively; please wait and try again")
	ErrEmptyPhrase          = errors.New("phrase cannot be empty")
	ErrPhraseTooLong        = errors.New("phrase exceeds maximum length of 120 characters")
	ErrLetterNotFound       = errors.New("letter not found")
	ErrPhraseNotFound       = errors.New("companion phrase not found")
	ErrForbidden            = errors.New("forbidden: letter or home belongs to another character")
	ErrCharacterNotFound    = errors.New("character not found")
	ErrAlreadyOwnsHouse     = errors.New("character already owns a house")
	ErrTownMaxHousesReached = errors.New("town has reached maximum house capacity")
	ErrInvalidTownID        = errors.New("invalid town ID")
	ErrInvalidHouseStyle    = errors.New("invalid house style for town")
	ErrInsufficientFunds    = errors.New("insufficient funds to build house")
	ErrMissingDependency    = errors.New("home service dependency is missing")
	ErrItemNotFound         = errors.New("item not found")
	ErrCannotUseHere        = errors.New("cannot use item here")
	ErrNoPetsAtHome         = errors.New("no pets at home")
	ErrUnsafePhrase         = errors.New("stored companion phrase failed safety checks")
)

// ItemRefusal is a legacy ＠つかう refusal; it matches ErrCannotUseHere.
// CombatOnly is the held combat-only case, which legacy words differently.
type ItemRefusal struct {
	ItemName   string
	CombatOnly bool
}

func (e ItemRefusal) Error() string { return "cannot use item here: " + e.ItemName }

// Is lets errors.Is match ErrCannotUseHere.
func (e ItemRefusal) Is(target error) bool { return target == ErrCannotUseHere }

// HomePet represents a resident monster pet staying at character home.
type HomePet struct {
	ID         string `json:"id"`
	CustomName string `json:"custom_name"`
	MonsterID  string `json:"monster_id,omitempty"`
}

// DisplayName returns the display name of the resident pet.
func (p HomePet) DisplayName() string {
	if strings.TrimSpace(p.CustomName) != "" {
		return strings.TrimSpace(p.CustomName)
	}
	if strings.TrimSpace(p.MonsterID) != "" {
		return strings.TrimSpace(p.MonsterID)
	}
	return DefaultCompanionName
}

// Appearance is the asset ID of the pet's picture. A visitor from heaven is kept
// by its picture instead of a species.
func (p HomePet) Appearance() string {
	if strings.HasPrefix(p.MonsterID, "monster-") {
		return corebattle.MonsterAppearance(p.MonsterID)
	}
	return p.MonsterID
}

// CompanionTalkResult represents the chosen phrase and speaker pet name.
// TaughtPhrase is a taught phrase and the resident who repeats it.
type TaughtPhrase struct {
	CompanionPhrase
	Resident string `json:"-"`
}

// ShareCardData is the Home-owned content published on the Home share card (my2.cgi).
type ShareCardData struct {
	ResidentNames []string
	Phrase        string
}

type CompanionTalkResult struct {
	PetName string `json:"pet_name"`
	Phrase  string `json:"phrase,omitempty"`
}

const (
	DefaultCompanionName = "ペット"
	MaxPhraseLength      = 120
	// DefaultCompanionPhraseLimit is the number of phrases kept per character.
	DefaultCompanionPhraseLimit = 30
	// DefaultLetterMaxLength is the maximum letter body length, counted after legacy HTML escaping.
	DefaultLetterMaxLength = 500
	// DefaultLetterLogLimit is the number of letters kept in each inbox and outbox.
	DefaultLetterLogLimit = 30
	// DefaultLetterWait is the wait before a sender can follow their own latest inbox letter.
	DefaultLetterWait = 30 * time.Second
)

// IsLetterThrottled reports whether a sender must wait, given the latest letter in the recipient's inbox.
// Times compare in whole Unix seconds, so a letter is allowed exactly wait later.
func IsLetterThrottled(senderID, latestSenderID string, latestAt, now time.Time, wait time.Duration) bool {
	return latestSenderID == senderID && latestAt.Unix()+int64(wait/time.Second) > now.Unix()
}

// CharacterHome represents private home estate settings for a character.
type CharacterHome struct {
	CharacterID string     `json:"character_id"`
	TownID      string     `json:"town_id"`
	HouseStyle  string     `json:"house_style"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	BgImg       string     `json:"bgimg,omitempty"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// IsActive returns whether the house is currently active and unexpired.
func (h CharacterHome) IsActive(now time.Time) bool {
	return h.TownID != "" && h.ExpiresAt != nil && h.ExpiresAt.After(now)
}

// LetterBox identifies which mailbox a letter operation targets.
type LetterBox string

const (
	LetterBoxInbox  LetterBox = "inbox"
	LetterBoxOutbox LetterBox = "outbox"
)

// Letter represents a player-to-player message.
type Letter struct {
	ID                   string     `json:"id"`
	SenderCharacterID    string     `json:"sender_character_id"`
	SenderName           string     `json:"sender_name"`
	RecipientCharacterID string     `json:"recipient_character_id"`
	RecipientName        string     `json:"recipient_name"`
	Content              string     `json:"content"`
	Color                string     `json:"color"`
	IsRead               bool       `json:"is_read"`
	ReadAt               *time.Time `json:"read_at,omitempty"`
	IsDeletedBySender    bool       `json:"is_deleted_by_sender"`
	IsDeletedByRecipient bool       `json:"is_deleted_by_recipient"`
	CreatedAt            time.Time  `json:"created_at"`
}

// CompanionPhrase represents a taught greeting phrase for the home companion.
type CompanionPhrase struct {
	ID          string    `json:"id"`
	CharacterID string    `json:"character_id"`
	Phrase      string    `json:"phrase"`
	CreatedAt   time.Time `json:"created_at"`
}

// DeliveryNotice represents an asynchronous item or gold delivery record.
type DeliveryNotice struct {
	ID          string `json:"id"`
	CharacterID string `json:"character_id"`
	NoticeType  string `json:"notice_type"`
	//lint:ignore presentation persisted delivery notice body supplied by the producer
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

// HomeOwner is the public identity whitelist; never expose the raw Character.
type HomeOwner struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// OwnedHomeDetails is what only the owner sees in their own home: taught
// phrases, uncleared delivery notices and the items ＠つかう can choose.
type OwnedHomeDetails struct {
	UnreadLetterCount int               `json:"unread_letter_count"`
	Phrases           []CompanionPhrase `json:"phrases"`
	Notices           []DeliveryNotice  `json:"notices"`
	Items             []HomeUsableItem  `json:"items"`
}

// HomeView separates public facts from authenticated owner-only enrichment.
type HomeView struct {
	Owner        HomeOwner         `json:"owner"`
	Home         CharacterHome     `json:"home"`
	Private      *OwnedHomeDetails `json:"private,omitempty"`
	IsOwner      bool              `json:"is_owner"`
	ResidentPets []HomePet         `json:"resident_pets,omitempty"`
}

// TownHouse is an active house standing in a town. CharacterID is also the
// owner's Home scene subject.
type TownHouse struct {
	CharacterID string    `json:"character_id"`
	OwnerName   string    `json:"owner_name"`
	TownID      string    `json:"town_id"`
	HouseStyle  string    `json:"house_style"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// HomeUsableItem represents an item inspected or usable from home (equipment or depot).
type HomeUsableItem struct {
	InstanceID   string    `json:"instance_id"`
	DefinitionID string    `json:"definition_id"`
	Name         string    `json:"name"`
	Kind         int       `json:"kind"` // 1: weapon, 2: armor/shield/acc, 3: consumable
	Slot         item.Slot `json:"slot,omitempty"`
	Attack       int       `json:"attack,omitempty"`
	Defense      int       `json:"defense,omitempty"`
	Weight       int       `json:"weight,omitempty"`
	Price        int       `json:"price"`
	Quantity     int       `json:"quantity"`
	Source       string    `json:"source"` // "inventory", "depot"
}

// UseHomeItemResult represents the outcome of using or inspecting an item from home.
type UseHomeItemResult struct {
	Action   string `json:"action"` // "inspect", "consumed" or "no_effect"
	ItemName string `json:"item_name"`
	Kind     int    `json:"kind"`
	Consumed bool   `json:"consumed"`
	// Deferred marks a Depot category-4 callback, which legacy runs after the
	// Depot rewrite instead of as an announced use (lib/home.cgi:329–333,350).
	Deferred   bool                     `json:"deferred"`
	Inspection *HomeItemInspection      `json:"inspection,omitempty"`
	Outcome    *HomeItemOutcome         `json:"outcome,omitempty"`
	Character  *corecharacter.Character `json:"character,omitempty"`
}

// HomeItemInspection is the weapon or armor line ＠つかう shows instead of using it.
type HomeItemInspection struct {
	Power  int `json:"power"`
	Weight int `json:"weight"`
	Price  int `json:"price"`
}

// HomeItemEffect names what one Home item callback did.
type HomeItemEffect string

const (
	HomeItemEffectNone              HomeItemEffect = "none" // items 113/114
	HomeItemEffectNoEffect          HomeItemEffect = "no_effect"
	HomeItemEffectStatGain          HomeItemEffect = "stat_gain" // Stat, Amount
	HomeItemEffectLevelUpReserved   HomeItemEffect = "level_up_reserved"
	HomeItemEffectTiredReset        HomeItemEffect = "tired_reset"
	HomeItemEffectGodVisit          HomeItemEffect = "god_visit" // GodVisit
	HomeItemEffectOrbOffered        HomeItemEffect = "orb_offered"
	HomeItemEffectOrbAlreadyOffered HomeItemEffect = "orb_already_offered"
	HomeItemEffectSmallMedal        HomeItemEffect = "small_medal"
	HomeItemEffectSealRemoved       HomeItemEffect = "seal_removed" // Amount crystals
	HomeItemEffectFutureMemory      HomeItemEffect = "future_memory_saved"
	HomeItemEffectFutureMemoryFull  HomeItemEffect = "future_memory_full"
	HomeItemEffectVeteranReward     HomeItemEffect = "veteran_reward" // Amount gold
	HomeItemEffectPersonality       HomeItemEffect = "personality_changed"
	HomeItemEffectCostume           HomeItemEffect = "costume_worn"
	HomeItemEffectTransformScroll   HomeItemEffect = "transform_scroll_read"
	HomeItemEffectMonsterForm       HomeItemEffect = "monster_form_taken"
	HomeItemEffectWallpaper         HomeItemEffect = "wallpaper_changed"
	HomeItemEffectRecipeLearned     HomeItemEffect = "recipe_learned" // Recipe
	HomeItemEffectRecipeExhausted   HomeItemEffect = "recipe_exhausted"
	HomeItemEffectRewardItems       HomeItemEffect = "reward_items"      // Items
	HomeItemEffectSealedBoxOpened   HomeItemEffect = "sealed_box_opened" // Items
	HomeItemEffectNoSealedBox       HomeItemEffect = "no_sealed_box"
)

// Stat keys reported by HomeItemEffectStatGain.
const (
	HomeStatMaxHP   = "max_hp"
	HomeStatMaxMP   = "max_mp"
	HomeStatAttack  = "attack"
	HomeStatDefense = "defense"
	HomeStatAgility = "agility"
	HomeStatSP      = "sp"
)

// HomeItemOutcome is the structured result of one Home item callback.
type HomeItemOutcome struct {
	Effect      HomeItemEffect `json:"effect"`
	Stat        string         `json:"stat,omitempty"`
	Amount      int            `json:"amount"`
	Items       []string       `json:"items,omitempty"` // reward names in delivery order
	Recipe      *LearnedRecipe `json:"recipe,omitempty"`
	GodVisit    string         `json:"god_visit,omitempty"`
	Personality string         `json:"personality,omitempty"`
}

// ValidateLetter validates sender, recipient, and message content for a letter, returning the normalized content.
func ValidateLetter(senderID, recipientID, content string, maxLength int) (string, error) {
	senderID = strings.TrimSpace(senderID)
	if senderID == "" {
		return "", ErrInvalidSender
	}
	recipientID = strings.TrimSpace(recipientID)
	if recipientID == "" {
		return "", ErrInvalidRecipient
	}

	normalized, err := validation.ValidateLegacyComment(content, maxLength)
	if err != nil {
		if errors.Is(err, validation.ErrEmpty) {
			return "", ErrEmptyContent
		}
		if errors.Is(err, validation.ErrTooLong) {
			return "", ErrContentTooLong
		}
		return "", err
	}

	return normalized, nil
}

// ValidatePhrase validates companion phrase text, returning the normalized phrase.
func ValidatePhrase(phrase string) (string, error) {
	normalized, err := validation.ValidateLegacyComment(phrase, MaxPhraseLength)
	if err != nil {
		if errors.Is(err, validation.ErrEmpty) {
			return "", ErrEmptyPhrase
		}
		if errors.Is(err, validation.ErrTooLong) {
			return "", ErrPhraseTooLong
		}
		return "", err
	}
	return normalized, nil
}
