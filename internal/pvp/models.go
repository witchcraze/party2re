package pvp

import (
	"errors"
	"strings"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// Legacy team colors (%colors in party2/lib/vs_player.cgi).
const (
	ColorRed    = "#FF3333" // レッド
	ColorPink   = "#FF33CC" // ピンク
	ColorOrange = "#FF9933" // オレンジ
	ColorYellow = "#FFFF33" // イエロー
	ColorGreen  = "#33FF33" // グリーン
	ColorAqua   = "#33CCFF" // アクア
	ColorBlue   = "#6666FF" // ブルー
	ColorPurple = "#CC66FF" // パープル
	ColorGray   = "#CCCCCC" // グレイ
)

// ValidTeamColors maps hexadecimal team colors to their authentic Japanese names.
var ValidTeamColors = map[string]string{
	ColorRed:    "レッド",
	ColorPink:   "ピンク",
	ColorOrange: "オレンジ",
	ColorYellow: "イエロー",
	ColorGreen:  "グリーン",
	ColorAqua:   "アクア",
	ColorBlue:   "ブルー",
	ColorPurple: "パープル",
	ColorGray:   "グレイ",
}

// IsValidTeamColor checks if a color is one of the 9 authentic team colors.
func IsValidTeamColor(color string) bool {
	_, ok := ValidTeamColors[strings.ToUpper(color)]
	return ok
}

// TeamColorName returns the Japanese name for a team color.
func TeamColorName(color string) string {
	if name, ok := ValidTeamColors[strings.ToUpper(color)]; ok {
		return name
	}
	return color
}

// Colosseum Room Status constants.
const (
	StatusRecruiting = "recruiting"
	StatusDisbanded  = "disbanded"

	DefaultSpeed            = 18
	MinMembers              = 2
	MaxMembers              = 8
	MinBet                  = 10
	MinTargetWins           = 1
	MaxTargetWins           = 3
	DefaultLobbyTTL         = 30 * time.Minute
	InactivityTimeout       = 1800 * time.Second
	InactivitySleepDuration = 3600 * time.Second
	KickActionWait          = 60 * time.Second
)

// Domain Errors.
var (
	ErrRoomNotFound           = errors.New("colosseum room not found")
	ErrRoomFull               = errors.New("colosseum room is already full")
	ErrRoomNotRecruiting      = errors.New("colosseum room is not currently recruiting")
	ErrAlreadyInRoom          = errors.New("character is already in an active colosseum room")
	ErrCharacterNotInRoom     = errors.New("character is not in this colosseum room")
	ErrNotRoomLeader          = errors.New("only room leader can perform this action")
	ErrCannotKickSelf         = errors.New("leader cannot kick self")
	ErrInsufficientBetFunds   = errors.New("insufficient money to pay colosseum bet")
	ErrInvalidBet             = errors.New("bet must be at least 10 gold")
	ErrInvalidMaxMembers      = errors.New("max members must be between 2 and 8")
	ErrInvalidTargetWins      = errors.New("target wins must be between 1 and 3")
	ErrInvalidSpeed           = errors.New("speed must be 3, 18 or 25")
	ErrInvalidStage           = errors.New("stage is out of range or above the creator's job level + 2")
	ErrInvalidPassword        = errors.New("invalid colosseum room password")
	ErrNeedJoinNotMet         = errors.New("character does not meet room join condition")
	ErrCharacterUnconscious   = errors.New("character is unconscious (HP <= 0)")
	ErrCharacterExhausted     = errors.New("character is exhausted (tired >= 100)")
	ErrInvalidTeamColor       = errors.New("invalid team color, must be one of the 9 colosseum colors")
	ErrTeamsNotConfigured     = errors.New("all participants must select a team color before starting")
	ErrNeedAtLeastTwoTeams    = errors.New("at least 2 distinct team colors are required to start")
	ErrMatchAlreadyStarted    = errors.New("match has already started")
	ErrMatchCompleted         = errors.New("match is already completed")
	ErrInvalidDependencies    = errors.New("pvp dependencies cannot be nil")
	ErrInvalidRoomName        = errors.New("room name must be 1 to 50 characters without whitespace or prohibited characters")
	ErrAcquireRoomLockTimeout = errors.New("failed to acquire pvp room lock: timeout")
	ErrCharacterSleeping      = errors.New("character is currently sleeping")
	ErrRoomInactive           = errors.New("colosseum room expired due to inactivity")
)

// ColosseumRoom represents a real-time multiplayer 8-player colosseum room (quest.cgi:type=4, vs_player.cgi).
type ColosseumRoom struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	LeaderCharacterID string `json:"leader_character_id"`
	LeaderName        string `json:"leader_name"`
	Speed             int    `json:"speed"`
	Stage             int    `json:"stage"`
	MaxMembers        int    `json:"max_members"`
	TargetWins        int    `json:"target_wins"`
	Bet               int    `json:"bet"`
	PrizePool         int    `json:"prize_pool"`
	PasswordHash      string `json:"-"`
	// AllowSpectators is the room's 見学可 (quest.cgi:445).
	AllowSpectators  bool      `json:"allow_spectators"`
	NeedJoin         string    `json:"need_join,omitempty"`
	Status           string    `json:"status"`
	Round            int       `json:"round"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	LastActivityAt   time.Time `json:"-"`
	FinancialVersion int       `json:"-"`
}

// RoomMember represents a participant in a colosseum room.
type RoomMember struct {
	RoomID        string    `json:"room_id"`
	CharacterID   string    `json:"character_id"`
	CharacterName string    `json:"character_name"`
	JobID         string    `json:"job_id"`
	Level         int       `json:"level"`
	HP            int       `json:"hp"`
	MaxHP         int       `json:"max_hp"`
	MP            *int      `json:"mp,omitempty"`
	MaxMP         *int      `json:"max_mp,omitempty"`
	TeamColor     string    `json:"team_color"`
	IsLeader      bool      `json:"is_leader"`
	ReadyState    bool      `json:"ready_state"`
	JoinedAt      time.Time `json:"joined_at"`
	battleActor   *corebattle.LifetimeActor
}

// RoomDetail contains composite room data and members.
type RoomDetail struct {
	Room        ColosseumRoom `json:"room"`
	Members     []RoomMember  `json:"members"`
	JoinBetPaid int           `json:"-"` // Set when this call charged a new member.
}

// DeliveryOutcome records the structured result of settling a standing Tavern delivery on exit.
type DeliveryOutcome struct {
	ItemName string
	Paid     bool
}

// LeaveResult records the structured outcome of leaving a room.
type LeaveResult struct {
	RefundedBet int
	Delivery    *DeliveryOutcome
	RoomName    string // Set when this call left the room to other members.
	NewLeader   string // Set when the leave handed the lead over.
}

// RecoveredLeave carries the facts of a waiting-room leave whose Valkey
// publication was completed by recovery rather than the original call.
type RecoveredLeave struct {
	RoomID     string    `json:"room_id"`
	RoomName   string    `json:"room_name"`
	ActorID    string    `json:"actor_id"`
	ActorName  string    `json:"actor_name"`
	ActorColor string    `json:"actor_color,omitempty"`
	NewLeader  string    `json:"new_leader,omitempty"`
	OccurredAt time.Time `json:"occurred_at,omitempty"`
}

// RecoveredKick carries the facts of a waiting-room kick whose Valkey or wait
// publication was completed by recovery rather than the leader's own call.
type RecoveredKick struct {
	RoomID      string    `json:"room_id"`
	RoomName    string    `json:"room_name"`
	LeaderID    string    `json:"leader_id"`
	LeaderName  string    `json:"leader_name"`
	LeaderColor string    `json:"leader_color,omitempty"`
	TargetID    string    `json:"target_id"`
	TargetName  string    `json:"target_name"`
	OccurredAt  time.Time `json:"occurred_at,omitempty"`
}

// KickResult carries the room, leader and kicked-member display names for the kick notices.
type KickResult struct {
	RoomName   string
	LeaderName string
	TargetName string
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
	Bet             int       `json:"bet"`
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
	Bet             int    `json:"bet"`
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
		Bet:               d.Room.Bet,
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
