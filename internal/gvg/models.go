package gvg

import (
	"errors"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

const (
	DefaultColor       = "#FFFFFF"
	InitialPrizeGP     = 2
	JoinPrizeGP        = 1
	LeavePrizeGP       = 2
	RoundWinGP         = 3
	MatchParticipantGP = 4
	MinMembers         = 2
	MaxMembers         = 8
	maxColorMembers    = 4
	MinTargetWins      = 1
	MaxTargetWins      = 3
	DefaultSpeed       = 18
	// DefaultLobbyTTL is the safety expiry, measured from the last activity, if the idle sweep cannot run.
	DefaultLobbyTTL  = 2 * time.Hour
	KickActionWait   = 60 * time.Second
	StatusRecruiting = "recruiting"
	StatusDisbanded  = "disbanded"
)

var (
	ErrRoomNotFound              = errors.New("gvg room not found")
	ErrRoomFull                  = errors.New("gvg room is already full")
	ErrRoomNotRecruiting         = errors.New("gvg room is not currently recruiting")
	ErrAlreadyInRoom             = errors.New("character is already in an active gvg room")
	ErrCharacterNotInRoom        = errors.New("character is not in this gvg room")
	ErrNotRoomLeader             = errors.New("only room leader can perform this action")
	ErrCannotKickSelf            = errors.New("leader cannot kick self")
	ErrInvalidMaxMembers         = errors.New("max members must be between 2 and 8")
	ErrInvalidTargetWins         = errors.New("target wins must be between 1 and 3")
	ErrInvalidSpeed              = errors.New("speed must be 3, 18 or 25")
	ErrInvalidStage              = errors.New("stage is out of range or above the creator's job level + 2")
	ErrInvalidPassword           = errors.New("invalid gvg room password")
	ErrNeedJoinNotMet            = errors.New("character does not meet room join condition")
	ErrCharacterUnconscious      = errors.New("character is unconscious (HP <= 0)")
	ErrCharacterExhausted        = errors.New("character is exhausted (tired >= 100)")
	ErrActorNotInGuild           = errors.New("character is not in a guild")
	ErrFriendlyGuildCannotBattle = errors.New("friendly guild cannot participate in gvg")
	ErrNeedAtLeastTwoGuilds      = errors.New("gvg requires at least two guilds")
	ErrGuildMemberLimitExceeded  = errors.New("guild member limit exceeded in gvg room")
	ErrMatchAlreadyStarted       = errors.New("match has already started")
	ErrInvalidDependencies       = errors.New("gvg dependencies cannot be nil")
	ErrInvalidRoomName           = errors.New("room name must be 1 to 50 characters without whitespace or prohibited characters")
	ErrCharacterNotFound         = errors.New("character not found")
	ErrAcquireRoomLockTimeout    = errors.New("failed to acquire gvg room lock: timeout")
)

// GvGRoom represents a real-time multiplayer guild battle room (quest.cgi:type=5, vs_guild.cgi).
type GvGRoom struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	LeaderCharacterID string `json:"leader_character_id"`
	LeaderName        string `json:"leader_name"`
	Speed             int    `json:"speed"`
	Stage             int    `json:"stage"`
	MaxMembers        int    `json:"max_members"`
	TargetWins        int    `json:"target_wins"`
	PrizePool         int    `json:"prize_pool"` // GP accumulated in room
	PasswordHash      string `json:"-"`
	// AllowSpectators is the room's 見学可 (quest.cgi:463).
	AllowSpectators bool `json:"allow_spectators"`
	// GuildColors carries each team's reward recipient into the match.
	GuildColors map[string]MatchGuild `json:"-"`
	NeedJoin    string                `json:"need_join,omitempty"`
	Status      string                `json:"status"`
	Round       int                   `json:"round"`
	CreatedAt   time.Time             `json:"created_at"`
	// UpdatedAt is the room log's last write; joining writes the quest list's log instead (quest.cgi:86–91,1047–1077).
	UpdatedAt    time.Time `json:"updated_at"`
	kick         *kickPublication
	pendingKicks []kickPublication
	// sleepUntil freezes a timed-out room for the sweep that is removing it.
	sleepUntil  time.Time
	sleepUntils map[string]time.Time
}

func (r GvGRoom) sleepUntilFor(characterID string) time.Time {
	if until, ok := r.sleepUntils[characterID]; ok {
		return until
	}
	return r.sleepUntil
}

// GvGMember represents a participant in a guild battle room.
type GvGMember struct {
	RoomID         string    `json:"room_id"`
	CharacterID    string    `json:"character_id"`
	JoinID         string    `json:"join_id,omitempty"`
	CharacterName  string    `json:"character_name"`
	JobID          string    `json:"job_id"`
	Level          int       `json:"level"`
	HP             int       `json:"hp"`
	MaxHP          int       `json:"max_hp"`
	MP             *int      `json:"mp,omitempty"`
	MaxMP          *int      `json:"max_mp,omitempty"`
	GuildID        string    `json:"guild_id"`
	GuildName      string    `json:"guild_name"`
	GuildColor     string    `json:"guild_color"`
	IsLeader       bool      `json:"is_leader"`
	JoinedAt       time.Time `json:"joined_at"`
	characterColor string
	battleActor    *corebattle.LifetimeActor
}

// RoomDetail contains composite room data and members.
type RoomDetail struct {
	Room    GvGRoom     `json:"room"`
	Members []GvGMember `json:"members"`
}

// DeliveryOutcome records the structured result of settling a standing Tavern delivery on exit.
type DeliveryOutcome struct {
	ItemName string
	Paid     bool
}

// LeaveResult records the structured outcome of leaving a room.
type LeaveResult struct {
	Delivery  *DeliveryOutcome
	RoomName  string // Set when this call published the leave and the room keeps members.
	NewLeader string // Set when that leave handed the lead over.
}

// RecoveredLeave carries the facts of a waiting-room leave whose Valkey
// publication was completed by recovery rather than the original call.
type RecoveredLeave struct {
	RoomID     string
	RoomName   string
	ActorID    string
	ActorName  string
	ActorColor string
	NewLeader  string
	OccurredAt time.Time
}

// KickResult carries the room, leader and kicked-member display names for the kick notices.
type KickResult struct {
	RoomName        string
	LeaderName      string
	LeaderColor     string `json:",omitempty"`
	TargetName      string
	AlreadyReported bool `json:"-"`
	PublicLogged    bool `json:"-"`
}

// RoomSummary provides concise listing information.
type RoomSummary struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	LeaderCharacterID string `json:"leader_character_id"`
	LeaderName        string `json:"leader_name"`
	// MemberNames lists the leader first, then members in join order (quest.cgi:98–106).
	MemberNames     []string  `json:"member_names"`
	Speed           int       `json:"speed"`
	Stage           int       `json:"stage"`
	CurrentMembers  int       `json:"current_members"`
	MaxMembers      int       `json:"max_members"`
	PrizePool       int       `json:"prize_pool"`
	TargetWins      int       `json:"target_wins"`
	HasPassword     bool      `json:"has_password"`
	AllowSpectators bool      `json:"allow_spectators"`
	NeedJoin        string    `json:"need_join,omitempty"`
	Status          string    `json:"status"`
	Round           int       `json:"round"`
	CreatedAt       time.Time `json:"created_at"`
}

// CreateRoomRequest specifies room initialization arguments.
type CreateRoomRequest struct {
	Name            string `json:"name"`
	Password        string `json:"password,omitempty"`
	Speed           int    `json:"speed,omitempty"`
	Stage           int    `json:"stage,omitempty"`
	MaxMembers      int    `json:"max_members,omitempty"`
	TargetWins      int    `json:"target_wins,omitempty"`
	NeedJoin        string `json:"need_join,omitempty"`
	AllowSpectators bool   `json:"allow_spectators"`
}

func newRoomSummary(d RoomDetail) RoomSummary {
	names := []string{d.Room.LeaderName}
	for _, m := range d.Members {
		if m.CharacterID != d.Room.LeaderCharacterID {
			names = append(names, m.CharacterName)
		}
	}
	return RoomSummary{
		ID:                d.Room.ID,
		Name:              d.Room.Name,
		LeaderCharacterID: d.Room.LeaderCharacterID,
		LeaderName:        d.Room.LeaderName,
		MemberNames:       names,
		Speed:             d.Room.Speed,
		Stage:             d.Room.Stage,
		CurrentMembers:    len(d.Members),
		MaxMembers:        d.Room.MaxMembers,
		PrizePool:         d.Room.PrizePool,
		TargetWins:        d.Room.TargetWins,
		HasPassword:       d.Room.PasswordHash != "",
		AllowSpectators:   d.Room.AllowSpectators,
		NeedJoin:          d.Room.NeedJoin,
		Status:            d.Room.Status,
		Round:             d.Room.Round,
		CreatedAt:         d.Room.CreatedAt,
	}
}
