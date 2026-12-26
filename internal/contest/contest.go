package contest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/validation"
)

var (
	ErrPhotoNotFound              = errors.New("photo not found")
	ErrMaxPhotosReached           = errors.New("photo capacity reached (maximum 20 photos allowed)")
	ErrInvalidTitle               = errors.New("invalid photo or contest title")
	ErrTitleEmpty                 = fmt.Errorf("%w: title is empty", ErrInvalidTitle)
	ErrTitleTooLong               = errors.New("title exceeds maximum length of 40 characters")
	ErrTitleHasFullwidthAt        = fmt.Errorf("%w: title contains fullwidth @", ErrInvalidTitle)
	ErrTitleHasForbiddenChars     = fmt.Errorf("%w: title contains forbidden characters", ErrInvalidTitle)
	ErrTitleHasWhitespace         = fmt.Errorf("%w: title contains whitespace", ErrInvalidTitle)
	ErrScreenshotCooldown         = errors.New("screenshot cooldown has not elapsed")
	ErrConsecutiveEntryDisallowed = errors.New("cannot enter consecutively while having an active entry in the current contest")
	ErrAlreadyEntered             = errors.New("character already has an entry in this contest round")
	ErrDuplicateTitle             = errors.New("an entry with the same title already exists in this contest round")
	ErrAlreadyVoted               = errors.New("character has already voted in this contest round")
	ErrContestNotActive           = errors.New("contest is not currently active for voting")
	ErrContestNotFound            = errors.New("contest round not found")
	ErrEntryNotFound              = errors.New("contest entry not found")
	ErrForbidden                  = errors.New("forbidden: resource belongs to another character")
	ErrCharacterNotFound          = errors.New("character not found")
	ErrContestNotReadyToSettle    = errors.New("contest round is still active and has not reached its end time")
	ErrCommentTooLong             = errors.New("comment exceeds maximum length of 500 characters")
	ErrScheduleFailed             = errors.New("contest settlement schedule failed")
	ErrRoundTransitionConflict    = errors.New("contest round transition conflict")
)

const (
	MaxPhotosPerCharacter    = 20
	MaxScreenshotLogLines    = 3
	MaxScreenshotFeedEntries = 999
	MinEntriesForContest     = 5
	ContestCycleDays         = 10
	MaxTitleLength           = 40

	StatusPreparing = "preparing"
	StatusActive    = "active"
	StatusSettled   = "settled"

	ContestSettlementActorID = "contest:settlement"
)

// ScreenshotMember is a public member snapshot inside a captured screenshot.
// Character IDs stay server-side.
type ScreenshotMember struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Color      string `json:"color"`
	IconURL    string `json:"icon_url"`
	AuraEffect int    `json:"aura_effect"`
}

// ScreenshotLogEntry is a public log row inside a captured screenshot.
// Whispers and character IDs are never captured.
type ScreenshotLogEntry struct {
	OccurredAt  time.Time `json:"occurred_at"`
	SpeakerKind string    `json:"speaker_kind"`
	Name        string    `json:"name"`
	Color       string    `json:"color"`
	Text        string    `json:"text"`
}

// ScreenshotCapture holds the server-captured state of a place (legacy sukusho).
type ScreenshotCapture struct {
	Title   string               `json:"title"`
	Members []ScreenshotMember   `json:"members"`
	Logs    []ScreenshotLogEntry `json:"logs"`
	// ReadyAt, when non-zero, rejects capture until the server clock reaches it
	// (run member すくしょ action interval, _battle.cgi:641).
	ReadyAt time.Time `json:"-"`
}

// Photo represents a saved server-captured screenshot for a character.
type Photo struct {
	ID          string            `json:"id"`
	CharacterID string            `json:"character_id"`
	Capture     ScreenshotCapture `json:"capture"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

// ScreenshotFeedEntry is one entry in the public recent-screenshot feed (screen_shot.cgi).
// Character IDs are never stored or exposed here.
type ScreenshotFeedEntry struct {
	ID        string            `json:"id"`
	Capture   ScreenshotCapture `json:"capture"`
	CreatedAt time.Time         `json:"created_at"`
}

// AlreadyEnteredError reports the character's existing entry in the preparing round.
type AlreadyEnteredError struct{ Title string }

func (e AlreadyEnteredError) Error() string { return ErrAlreadyEntered.Error() + ": " + e.Title }
func (e AlreadyEnteredError) Unwrap() error { return ErrAlreadyEntered }

// ContestRound represents a single photo contest season / round.
type ContestRound struct {
	Round     int       `json:"round"`
	Status    string    `json:"status"` // "preparing", "active", "settled"
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ContestEntry represents a photo submitted into a contest round.
type ContestEntry struct {
	ID            string            `json:"id"`
	Round         int               `json:"round"`
	CharacterID   string            `json:"character_id"`
	CharacterName string            `json:"character_name"`
	GuildID       string            `json:"-"` // guild captured at entry; GP at settlement go to this ID
	GuildName     string            `json:"guild_name,omitempty"`
	Title         string            `json:"title"`
	PhotoID       string            `json:"photo_id"`
	Capture       ScreenshotCapture `json:"capture"`
	Votes         int               `json:"votes"`
	Ranking       int               `json:"ranking"`
	Comments      []string          `json:"comments,omitempty"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

// OpenEntry is an entry while its round is open for voting. Its author and votes
// stay hidden until settlement (contest.cgi:97-135, lib/photo.cgi:204-207).
type OpenEntry struct {
	ID      string            `json:"id"`
	Title   string            `json:"title"`
	Capture ScreenshotCapture `json:"capture"`
}

// ContestVote records a character's vote for an entry in a contest round.
type ContestVote struct {
	ID                 string    `json:"id"`
	Round              int       `json:"round"`
	EntryID            string    `json:"entry_id"`
	VoterCharacterID   string    `json:"voter_character_id"`
	VoterCharacterName string    `json:"voter_character_name"`
	Comment            string    `json:"comment,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
}

// ContestLegend represents a 1st-place winning entry permanently archived in the Hall of Fame.
type ContestLegend struct {
	Round         int               `json:"round"`
	EntryID       string            `json:"entry_id"`
	Title         string            `json:"title"`
	CharacterID   string            `json:"character_id"`
	CharacterName string            `json:"character_name"`
	GuildName     string            `json:"guild_name,omitempty"`
	Votes         int               `json:"votes"`
	Capture       ScreenshotCapture `json:"capture"`
	SettledAt     time.Time         `json:"settled_at"`
}

// ContestOverview summarizes the state of the active, preparing, and past contest rounds.
type ContestOverview struct {
	ActiveRound    *ContestRound `json:"active_round,omitempty"`
	PreparingRound *ContestRound `json:"preparing_round,omitempty"`
	ActiveEntries  []OpenEntry   `json:"active_entries,omitempty"`
	EntryCount     int           `json:"entry_count"`
	MinEntries     int           `json:"min_entries"`
	IsPostponed    bool          `json:"is_postponed"`
}

// SettlementResult summarizes the result of concluding a contest round.
type SettlementResult struct {
	Round             int            `json:"round"`
	Rankings          []ContestEntry `json:"rankings,omitempty"`
	WinnerLegend      *ContestLegend `json:"winner_legend,omitempty"`
	PrizesDistributed bool           `json:"prizes_distributed"`
	Postponed         bool           `json:"postponed"`
	ExtendedUntil     time.Time      `json:"extended_until,omitempty"`
	NextRound         int            `json:"next_round,omitempty"`
	NextRoundEndTime  time.Time      `json:"next_round_end_time,omitempty"`
	VotersRewarded    int            `json:"voters_rewarded"`
	// EntryCount is the number of entries in the round that was settled,
	// postponed or, when no prizes were distributed, started (NextRound).
	EntryCount int `json:"entry_count"`
}

// ValidateTitle checks photo contest entry title constraints (party2/lib/photo.cgi:122-127,
// with shared legacy text stripping, Unicode whitespace, and safety checks).
// Legacy's last matching check wins, so emptiness outranks length, which outranks
// fullwidth @, forbidden characters, whitespace, and text-safety checks.
func ValidateTitle(title string) error {
	title = validation.StripLegacyText(title)
	switch {
	case title == "":
		return ErrTitleEmpty
	case utf8.RuneCountInString(title) > MaxTitleLength:
		return ErrTitleTooLong
	case strings.Contains(title, validation.FullwidthAt):
		return ErrTitleHasFullwidthAt
	case strings.ContainsAny(title, validation.TitleChars):
		return ErrTitleHasForbiddenChars
	case validation.ContainsWhitespace(title):
		return ErrTitleHasWhitespace
	case validation.CheckText(title) != nil:
		return ErrInvalidTitle
	default:
		return nil
	}
}

// ValidateComment checks comment length and text-safety constraints.
func ValidateComment(comment string) error {
	stripped := validation.StripLegacyText(comment)
	if err := validation.CheckText(stripped); err != nil {
		return err
	}
	_, err := validation.ValidateLegacyComment(stripped, 500)
	if errors.Is(err, validation.ErrEmpty) {
		return nil
	}
	if errors.Is(err, validation.ErrTooLong) {
		return ErrCommentTooLong
	}
	return err
}

// CharacterRepository defines character data operations for Contest service.
type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
}

// GuildRef identifies the guild a character belonged to at a point in time.
type GuildRef struct {
	ID   string
	Name string
}

// GuildService defines guild operations used to snapshot a character's guild at
// entry time and to award guild points to that snapshotted guild at settlement.
type GuildService interface {
	// GuildOf returns the character's current guild; ok is false when the character has none.
	GuildOf(ctx context.Context, characterID string) (ref GuildRef, ok bool, err error)
	// AddPoints awards points to the guild with the given ID. It must be a no-op
	// when that guild no longer exists.
	AddPoints(ctx context.Context, guildID string, points int64) error
}

// PhotoRepository defines photo storage operations for the photo contest venue.
type PhotoRepository interface {
	SavePhoto(ctx context.Context, photo Photo) error
	FindPhotoByID(ctx context.Context, id string) (Photo, error)
	FindPhotoByIDForUpdate(ctx context.Context, id string) (Photo, error)
	ListPhotosByCharacterID(ctx context.Context, characterID string) ([]Photo, error)
	CountPhotosByCharacterID(ctx context.Context, characterID string) (int, error)
	DeletePhoto(ctx context.Context, id string) error
}

// ContestRoundRepository defines round and season lifecycle persistence for photo contest.
type ContestRoundRepository interface {
	GetRoundByNumber(ctx context.Context, round int) (ContestRound, error)
	GetRoundByNumberForUpdate(ctx context.Context, round int) (ContestRound, error)
	GetActiveRound(ctx context.Context) (ContestRound, error)
	GetActiveRoundForUpdate(ctx context.Context) (ContestRound, error)
	GetPreparingRound(ctx context.Context) (ContestRound, error)
	GetPreparingRoundForUpdate(ctx context.Context) (ContestRound, error)
	GetLatestSettledRound(ctx context.Context) (ContestRound, error)
	SaveRound(ctx context.Context, round ContestRound) error
	TransitionRound(ctx context.Context, round ContestRound, expectedStatus string) error
}

// ContestEntryRepository defines photo contest entry submission and query operations.
type ContestEntryRepository interface {
	SaveEntry(ctx context.Context, entry ContestEntry) error
	FindEntryByID(ctx context.Context, id string) (ContestEntry, error)
	FindEntryByIDForUpdate(ctx context.Context, id string) (ContestEntry, error)
	FindEntryByRoundAndCharacter(ctx context.Context, round int, characterID string) (ContestEntry, error)
	FindEntryByRoundAndTitle(ctx context.Context, round int, title string) (ContestEntry, error)
	ListEntriesByRound(ctx context.Context, round int) ([]ContestEntry, error)
	CountEntriesByRound(ctx context.Context, round int) (int, error)
}

// ContestVoteRepository defines voting and ballot persistence for active contest entries.
type ContestVoteRepository interface {
	SaveVote(ctx context.Context, vote ContestVote) error
	HasVotedInRound(ctx context.Context, round int, voterCharacterID string) (bool, error)
	ListVotesByRound(ctx context.Context, round int) ([]ContestVote, error)
	ListVotesByEntryID(ctx context.Context, entryID string) ([]ContestVote, error)
	IncrementEntryVotes(ctx context.Context, entryID string) error
}

// ContestLegendRepository defines Hall of Fame archives for historic contest champions.
type ContestLegendRepository interface {
	SaveLegend(ctx context.Context, legend ContestLegend) error
	ListLegends(ctx context.Context, limit, offset int) ([]ContestLegend, int, error)
}

// ScreenshotFeedRepository defines public screenshot feed persistence.
type ScreenshotFeedRepository interface {
	LockScreenshotFeedForUpdate(ctx context.Context) error
	AppendScreenshotFeed(ctx context.Context, entry ScreenshotFeedEntry, maxEntries int) error
	ListScreenshotFeed(ctx context.Context, limit, offset int) ([]ScreenshotFeedEntry, int, error)
}

// ContestRepository is a composite interface providing full database storage operations
// for photo contest by embedding focused sub-interfaces (Photo, ScreenshotFeed, Round, Entry, Vote, Legend).
type ContestRepository interface {
	PhotoRepository
	ScreenshotFeedRepository
	ContestRoundRepository
	ContestEntryRepository
	ContestVoteRepository
	ContestLegendRepository
}

// TransactionProvider executes functions inside an atomic database transaction.
type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(txCtx context.Context) error) error
}
