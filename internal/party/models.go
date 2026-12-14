package party

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/validation"
)

const (
	MaxPartyMembers = 4
	MinPartyMembers = 1

	// KickActionWait is the legacy 60-second action wait imposed on a kicked
	// lobby member (_skill.cgi:815).
	KickActionWait = 60 * time.Second

	StatusRecruiting = "recruiting"
	StatusInProgress = "in_progress"
)

// KickResult carries the lobby and leader names needed for the quest notice.
type KickResult struct {
	PartyName  string
	LeaderName string
	TargetName string
}

// DeliveryOutcome records the structured result of settling a standing Tavern delivery on exit.
type DeliveryOutcome struct {
	ItemName string `json:"item_name"`
	Paid     bool   `json:"paid"`
}

// LeaveResult records the structured outcome of leaving a Party waiting lobby.
type LeaveResult struct {
	Delivery  *DeliveryOutcome `json:"delivery,omitempty"`
	PartyName string           // Set when the lobby keeps members.
	NewLeader string           // Set when the leave handed the lead over.
}

var (
	ErrNotFound             = errors.New("party not found")
	ErrAlreadyInParty       = errors.New("character is already in an active party")
	ErrPartyFull            = errors.New("party is already full")
	ErrPartyNotRecruiting   = errors.New("party is not currently recruiting")
	ErrInvalidPassword      = errors.New("invalid party password")
	ErrNotPartyLeader       = errors.New("only the party leader can perform this action")
	ErrCannotKickSelf       = errors.New("party leader cannot kick themselves")
	ErrCharacterNotInParty  = errors.New("character is not a member of this party")
	ErrInvalidPartyName     = errors.New("party name must be 1 to 50 characters without whitespace or prohibited characters")
	ErrInvalidMaxMembers    = errors.New("max members must be between 1 and 4")
	ErrInvalidSpeed         = errors.New("party speed must be 3, 18 or 25")
	ErrCharacterUnconscious = errors.New("character is unconscious (HP <= 0) and cannot adventure")
	ErrCharacterExhausted   = errors.New("character is exhausted (tired >= 100) and must rest")
	ErrNeedJoinNotMet       = errors.New("character does not meet party join condition")
	ErrStageNotFound        = errors.New("adventure stage not found")
	ErrForbidden            = errors.New("forbidden: character does not belong to player")
	ErrUnsupportedMode      = errors.New("adventure mode is unsupported")
	ErrInvalidMode          = errors.New("invalid adventure mode")
)

type Party struct {
	ID                string    `json:"id"`
	LeaderCharacterID string    `json:"leader_character_id"`
	Name              string    `json:"name"`
	PasswordHash      string    `json:"-"`
	Kind              string    `json:"kind,omitempty"`
	StageID           string    `json:"stage_id"`
	Season            string    `json:"season,omitempty"`
	Mode              string    `json:"mode,omitempty"`
	Speed             int       `json:"speed"`
	MaxMembers        int       `json:"max_members"`
	NeedJoin          string    `json:"need_join,omitempty"`
	AllowSpectators   bool      `json:"allow_spectators"`
	Status            string    `json:"status"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
	sleepUntil        int64
	challengeRecord   *int
}

type Member struct {
	PartyID       string                `json:"party_id"`
	CharacterID   string                `json:"character_id"`
	CharacterName string                `json:"character_name"`
	JobID         string                `json:"job_id"`
	Level         int                   `json:"level"`
	HP            int                   `json:"hp"`
	MaxHP         int                   `json:"max_hp"`
	IsLeader      bool                  `json:"is_leader"`
	JoinedAt      time.Time             `json:"joined_at"`
	BattleActor   *battle.LifetimeActor `json:"-"`
}

type PartyDetail struct {
	Party     Party    `json:"party"`
	Members   []Member `json:"members"`
	StageName string   `json:"-"` // Set on creation for the quest announcement.
}

type PartySummary struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	LeaderCharacterID string    `json:"leader_character_id"`
	LeaderName        string    `json:"leader_name"`
	MemberNames       []string  `json:"member_names"`
	Kind              string    `json:"kind,omitempty"`
	StageID           string    `json:"stage_id"`
	StageName         string    `json:"stage_name"`
	Speed             int       `json:"speed"`
	CurrentMembers    int       `json:"current_members"`
	MaxMembers        int       `json:"max_members"`
	HasPassword       bool      `json:"has_password"`
	AllowSpectators   bool      `json:"allow_spectators"`
	NeedJoin          string    `json:"need_join,omitempty"`
	Status            string    `json:"status"`
	CreatedAt         time.Time `json:"created_at"`
}

type CreatePartyRequest struct {
	Name       string `json:"name"`
	Kind       string `json:"kind,omitempty"`
	StageID    string `json:"stage_id"`
	Mode       string `json:"mode,omitempty"`
	Password   string `json:"password,omitempty"`
	Speed      int    `json:"speed,omitempty"`
	MaxMembers int    `json:"max_members,omitempty"`
	NeedJoin   string `json:"need_join,omitempty"`
	// AllowSpectators is the room's 見学可 (quest.cgi:357).
	AllowSpectators bool `json:"allow_spectators"`
}

func newSummary(p Party, joinOrder []Member) PartySummary {
	names := make([]string, 0, len(joinOrder))
	var leaderName string
	for _, m := range joinOrder {
		if m.CharacterID == p.LeaderCharacterID {
			leaderName = m.CharacterName
			continue
		}
		names = append(names, m.CharacterName)
	}
	if leaderName != "" {
		names = append([]string{leaderName}, names...)
	}
	return PartySummary{
		ID:                p.ID,
		Name:              p.Name,
		LeaderCharacterID: p.LeaderCharacterID,
		LeaderName:        leaderName,
		MemberNames:       names,
		Kind:              p.Kind,
		StageID:           p.StageID,
		Speed:             p.Speed,
		CurrentMembers:    len(joinOrder),
		MaxMembers:        p.MaxMembers,
		HasPassword:       p.PasswordHash != "",
		AllowSpectators:   p.AllowSpectators,
		NeedJoin:          p.NeedJoin,
		Status:            p.Status,
		CreatedAt:         p.CreatedAt,
	}
}

// ValidatePartyName verifies party name constraints (quest.cgi:551–561).
func ValidatePartyName(name string) error {
	if _, err := validation.ValidateQuestName(name); err != nil {
		return ErrInvalidPartyName
	}
	return nil
}

// ValidatePartyMode validates the requested party expedition mode.
// Only "normal" (and empty string defaulting to "normal") is currently supported.
// Unimplemented modes ("calm", "try", "hard") return ErrUnsupportedMode, while
// unrecognized mode strings return ErrInvalidMode.
func ValidatePartyMode(mode string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(mode))
	switch trimmed {
	case "", "normal":
		return "normal", nil
	case "calm", "try", "hard":
		return "", fmt.Errorf("%w: %s", ErrUnsupportedMode, trimmed)
	default:
		return "", fmt.Errorf("%w: %s", ErrInvalidMode, trimmed)
	}
}

// ValidateNeedJoin validates participation condition constraints (quest.cgi).
// Formats: "joblv_{val}_{u|o}", "hp_{val}_{u|o}".
func ValidateNeedJoin(needJoin string, char corecharacter.Character) error {
	if err := corecharacter.ValidateNeedJoin(strings.TrimSpace(needJoin), char); err != nil {
		return fmt.Errorf("%w: %v", ErrNeedJoinNotMet, err)
	}
	return nil
}

// Repository defines persistence operations for parties and members.
type Repository interface {
	PartyAdventureLockRepository

	SaveParty(ctx context.Context, p Party, members ...Member) error
	GetParty(ctx context.Context, id string) (Party, error)
	GetPartyForUpdate(ctx context.Context, id string) (Party, error)
	ListParties(ctx context.Context, status string, limit, offset int) ([]PartySummary, int, error)
	UpdateParty(ctx context.Context, p Party) error
	DeleteParty(ctx context.Context, id string) error

	AddMember(ctx context.Context, m Member) error
	GetMembers(ctx context.Context, partyID string) ([]Member, error)
	GetMember(ctx context.Context, partyID, characterID string) (Member, error)
	GetActivePartyByCharacter(ctx context.Context, characterID string) (Party, Member, error)
	RemoveMember(ctx context.Context, partyID, characterID string) error
}

// CharacterRepository defines character persistence required by Party service.
type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
	Update(ctx context.Context, value corecharacter.Character) error
}

// LobbyStage holds the stage facts used by waiting lobbies.
type LobbyStage struct {
	ID           string
	Name         string
	DailyOnce    bool
	SelectSeason func(rng func(n int) int) string // nil for stages without variants
}

// StageProvider resolves Adventure lobby stages and checks creator access.
type StageProvider interface {
	FindLobbyStage(id string) (LobbyStage, error)
	CanAccessStage(c corecharacter.Character, stageID string) error
}

// NewsPublisher broadcasts announcements.
type NewsPublisher interface {
	PublishNews(ctx context.Context, category, title, content, author string, publishedAt time.Time) error
}

type NewsPublisherFunc func(ctx context.Context, category, title, content, author string, publishedAt time.Time) error

func (f NewsPublisherFunc) PublishNews(ctx context.Context, category, title, content, author string, publishedAt time.Time) error {
	return f(ctx, category, title, content, author, publishedAt)
}

// TransactionProvider executes atomic transactional operations.
type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(txCtx context.Context) error) error
}
