package guild

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/validation"
	"github.com/witchcraze/party2re/internal/wallpaper"
)

// newsCategory groups the guild lines in the news.
const newsCategory = "guild"

type Role string

const (
	RoleLeader Role = "leader"
	RoleMember Role = "member"
)

func (r Role) Valid() bool {
	switch r {
	case RoleLeader, RoleMember:
		return true
	default:
		return false
	}
}

const (
	CreationFee               = 5000 // Gold required to create a guild (5,000G in join_guild.cgi)
	MaxNameLength             = 16   // Maximum characters for guild name (join_guild.cgi:26 $max_guild_name = 16)
	MaxNoticeLength           = 200  // Maximum characters for guild notice (200 in guild.cgi)
	MaxRoleTitleWidth         = 12   // Maximum visual width for custom role title (6 full-width / 12 half-width characters)
	DefaultTitleLeader        = "ギルマス"
	DefaultTitlePending       = "参加申請中"
	DefaultColor              = "#FFFFFF"
	NPCColor                  = "#FF69B4"
	DefaultMark               = "mark_000"
	RemovalTitle              = "追放"                // ＠あたえる with this title rejects an applicant or expels a member (guild.cgi:ataeru)
	MarkChangeFee             = 3000                // Gold required to change guild mark (3,000G in join_guild.cgi)
	InactivityDisbandDuration = 20 * 24 * time.Hour // 20 days of inactivity before automatic disbandment (join_guild.cgi:29)
	DefaultPointDecayFactor   = 0.8                 // Daily 20% point decay factor (login.cgi:448 parity)
)

var (
	ErrInvalidGuildID            = errors.New("invalid guild ID")
	ErrInvalidGuildName          = errors.New("guild name must be between 1 and 16 characters")
	ErrNoticeTooLong             = errors.New("guild notice exceeds maximum allowed length")
	ErrInvalidNotice             = errors.New("guild notice must be nonempty and contain none of , ; \" ' & < >")
	ErrGuildNotFound             = errors.New("guild not found")
	ErrGuildNameTaken            = errors.New("guild name is already taken")
	ErrCharacterNotFound         = errors.New("character not found")
	ErrCharacterAlreadyInGuild   = errors.New("character is already a member of a guild")
	ErrCharacterNotInGuild       = errors.New("character is not a member of this guild")
	ErrInsufficientFunds         = errors.New("character does not have enough gold")
	ErrUnauthorized              = errors.New("unauthorized to perform this action in the guild")
	ErrCannotKickLeader          = errors.New("cannot kick the guild leader")
	ErrTargetNotMember           = errors.New("target character is not a member of the guild")
	ErrCannotAssignToLeader      = errors.New("cannot assign role title to the guild leader")
	ErrInvalidRoleTitle          = errors.New("invalid role title")
	ErrReservedRoleTitle         = errors.New("reserved role title cannot be used")
	ErrRoleTitleTooLong          = errors.New("role title exceeds maximum allowed length of 6 full-width or 12 half-width characters")
	ErrInvalidColorFormat        = errors.New("invalid color format, expected #RRGGBB hex code")
	ErrColorTaken                = errors.New("guild color is already taken or reserved")
	ErrApplicationAlreadyPending = errors.New("character already has a pending application")
	ErrApplicationNotFound       = errors.New("application not found")
	ErrMemberNotPending          = errors.New("target member is not pending approval")
	ErrMemberIsPending           = errors.New("member is pending approval")
	ErrEmptyCalloutMessage       = errors.New("callout message cannot be empty")
	ErrCalloutMessageTooLong     = errors.New("callout message exceeds maximum allowed length")
	ErrLetterThrottled           = errors.New("letters cannot be sent consecutively")
	ErrInvalidWallpaper          = errors.New("invalid wallpaper")
	ErrInvalidMark               = errors.New("invalid guild mark")
	ErrInvalidDecayFactor        = errors.New("decay factor must be greater than 0 and less than or equal to 1")
)

var hexColorRegex = regexp.MustCompile(`^#[0-9A-F]{6}$`)

// CalculateTitleWidth returns the visual display width of the string:
// ASCII runes (<= 127) count as 1, non-ASCII runes (e.g. full-width Japanese characters) count as 2.
func CalculateTitleWidth(s string) int {
	width := 0
	for _, r := range s {
		if r > 127 {
			width += 2
		} else {
			width += 1
		}
	}
	return width
}

// ValidateGuildName validates guild name constraints according to legacy specifications (join_guild.cgi:246-250)
// and shared validation security standards (Unicode NFC, max 16 runes, no whitespace, no prohibited symbols, no control/bidi/zalgo).
func ValidateGuildName(name string) (string, error) {
	normName, err := validation.ValidateGuildName(name)
	if err != nil {
		return "", ErrInvalidGuildName
	}
	return normName, nil
}

// ValidateRoleTitle validates custom role titles according to legacy specifications (guild.cgi:ataeru)
// and shared validation security standards (decode_pt stripping, Unicode NFC, no control chars, zero-width, bidi, or zalgo):
// - Must not be empty
// - Must not contain Unicode whitespace (validation.ContainsWhitespace)
// - Must not contain invalid characters: , ; " ' & < > @ ＠
// - Must not be reserved titles: "参加申請中" or "ギルマス"
// - Visual width must be <= 12 (6 full-width / 12 half-width characters)
// Returns the NFC-normalized title string and nil on success.
func ValidateRoleTitle(title string) (string, error) {
	title = validation.StripLegacyText(title)
	if title == "" {
		return "", ErrInvalidRoleTitle
	}
	if validation.ContainsWhitespace(title) {
		return "", ErrInvalidRoleTitle
	}
	normalized, err := validation.ValidateSingleLine(title, MaxRoleTitleWidth)
	if err != nil {
		if errors.Is(err, validation.ErrTooLong) {
			return "", ErrRoleTitleTooLong
		}
		return "", ErrInvalidRoleTitle
	}
	if strings.ContainsAny(normalized, validation.TitleChars+validation.FullwidthAt) {
		return "", ErrInvalidRoleTitle
	}
	if normalized == DefaultTitlePending || normalized == DefaultTitleLeader {
		return "", ErrReservedRoleTitle
	}
	if CalculateTitleWidth(normalized) > MaxRoleTitleWidth {
		return "", ErrRoleTitleTooLong
	}
	return normalized, nil
}

// Marks lists every selectable mark's asset ID in order: mark_000 to mark_065.
var Marks = func() []string {
	marks := make([]string, 66)
	for i := range marks {
		marks[i] = fmt.Sprintf("mark_%03d", i)
	}
	return marks
}()

// MarkName is what players call and type a mark by: its number, such as "12" for mark_012.
func MarkName(id string) string {
	return cmp.Or(strings.TrimLeft(strings.TrimPrefix(id, "mark_"), "0"), "0")
}

// ValidateMark accepts exactly the offered Marks.
func ValidateMark(mark string) error {
	if !slices.Contains(Marks, mark) {
		return ErrInvalidMark
	}
	return nil
}

// ValidateColorFormat validates that a hex color string is in #RRGGBB format and normalizes to uppercase.
func ValidateColorFormat(color string) (string, error) {
	upper := strings.ToUpper(strings.TrimSpace(color))
	if !hexColorRegex.MatchString(upper) {
		return "", ErrInvalidColorFormat
	}
	return upper, nil
}

type Guild struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	LeaderCharacterID string    `json:"leader_character_id"`
	Points            int64     `json:"points"` // Guild Points (gpoint)
	Notice            string    `json:"notice"`
	Color             string    `json:"color"`
	Bgimg             string    `json:"bgimg"`
	Mark              string    `json:"mark"`
	LastActiveAt      time.Time `json:"last_active_at"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type Member struct {
	GuildID       string    `json:"guild_id"`
	CharacterID   string    `json:"character_id"`
	CharacterName string    `json:"character_name,omitempty"`
	Role          Role      `json:"role"`
	Title         string    `json:"title"`
	IsPending     bool      `json:"is_pending"`
	JoinedAt      time.Time `json:"joined_at"`
}

// ListingMember is an active member shown on the public guild list.
type ListingMember struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

// ListingEntry is one guild on the public guild list, without internal IDs.
type ListingEntry struct {
	Name  string `json:"name"`
	Mark  string `json:"mark"`
	Color string `json:"color"`
	//lint:ignore presentation player-authored guild message (めっせーじ)
	Message string          `json:"message"`
	Points  int64           `json:"points"`
	Members []ListingMember `json:"members"`
}

// Listing is the public guild list snapshot in rank order (guild_list.cgi).
// GeneratedAt is nil until the first snapshot is published.
type Listing struct {
	GeneratedAt *time.Time     `json:"generated_at"`
	Guilds      []ListingEntry `json:"guilds"`
}

type Detail struct {
	Guild       Guild        `json:"guild"`
	Members     []Member     `json:"members"`
	Decorations []Decoration `json:"decorations"`
}

// Status is a character's guild affiliation, optional selected guild detail,
// and the guild commands offered to that character.
type Status struct {
	Guild              *Guild
	Member             *Member
	Selected           *Detail
	IsLeader           bool
	CanCreate          bool
	CanApply           bool
	CanChangeMark      bool
	CanChangeWallpaper bool
	CanLeave           bool
	CanDisband         bool
	CanUpdateColor     bool
	CanUpdateNotice    bool
	CanAssign          bool
}

// LookupWallpaperPrice returns the price of a wallpaper's asset ID.
func LookupWallpaperPrice(id string) (int, error) {
	price, ok := wallpaper.Prices[id]
	if !ok {
		return 0, ErrInvalidWallpaper
	}
	return price, nil
}
