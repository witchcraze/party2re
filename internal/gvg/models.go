package gvg

import (
	"errors"
	"strings"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/validation"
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
	MaxGuildMembers    = 4
	MinTargetWins      = 1
	MaxTargetWins      = 3
	MaxRounds          = 10
	DefaultSpeed       = 18
	DefaultLobbyTTL    = 30 * time.Minute
	KickActionWait     = 60 * time.Second
	StatusRecruiting   = "recruiting"
	StatusInProgress   = "in_progress"
	StatusCompleted    = "completed"
	StatusDisbanded    = "disbanded"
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
	ErrInvalidPassword           = errors.New("invalid gvg room password")
	ErrNeedJoinNotMet            = errors.New("character does not meet room join condition")
	ErrCharacterUnconscious      = errors.New("character is unconscious (HP <= 0)")
	ErrCharacterExhausted        = errors.New("character is exhausted (tired >= 100)")
	ErrActorNotInGuild           = errors.New("character is not in a guild")
	ErrFriendlyGuildCannotBattle = errors.New("仲良しギルドはギルド戦をすることはできません")
	ErrNeedAtLeastTwoGuilds      = errors.New("対戦するギルドがいません")
	ErrNotEnoughParticipants     = errors.New("at least 2 participants are required to start")
	ErrGuildMemberLimitExceeded  = errors.New("同じギルドメンバー５人以上は参加することができません")
	ErrMatchAlreadyStarted       = errors.New("match has already started")
	ErrMatchNotInProgress        = errors.New("match is not in progress")
	ErrInvalidExpectedRound      = errors.New("expected_round must be an integer between 1 and 10")
	ErrRoundMismatch             = errors.New("gvg expected round conflicts with the latest round")
	ErrMatchCompleted            = errors.New("match is already completed")
	ErrInvalidDependencies       = errors.New("gvg dependencies cannot be nil")
	ErrInvalidRoomName           = errors.New("room name must be 1 to 50 characters without whitespace or prohibited characters")
	ErrCharacterNotFound         = errors.New("character not found")
	ErrGuildNotFound             = errors.New("guild not found")
	ErrInvalidGuildID            = errors.New("invalid guild ID")
	ErrAcquireRoomLockTimeout    = errors.New("failed to acquire gvg room lock: timeout")
)

// GvGStanding represents the persistent standings and trophy decorations of a guild.
type GvGStanding struct {
	GuildID          string    `json:"guild_id"`
	GuildName        string    `json:"guild_name,omitempty"`
	Wins             int       `json:"wins"`
	Losses           int       `json:"losses"`
	Draws            int       `json:"draws"`
	VictoryPoints    int64     `json:"victory_points"` // Cumulative GvG rewards, separate from the guild balance
	BronzeMedals     int       `json:"bronze_medals"`
	SilverMedals     int       `json:"silver_medals"`
	GoldMedals       int       `json:"gold_medals"`
	Orders           int       `json:"orders"`
	Trophies         int       `json:"trophies"`
	ChampionshipCups int       `json:"championship_cups"`
	ChampionCups     int       `json:"champion_cups"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// PromoteMedals checks if medals reach 5 and promotes to next medal tier recursively across all 7 tiers.
func (s *GvGStanding) PromoteMedals() {
	for s.BronzeMedals >= 5 {
		s.BronzeMedals -= 5
		s.SilverMedals++
	}
	for s.SilverMedals >= 5 {
		s.SilverMedals -= 5
		s.GoldMedals++
	}
	for s.GoldMedals >= 5 {
		s.GoldMedals -= 5
		s.Orders++
	}
	for s.Orders >= 5 {
		s.Orders -= 5
		s.Trophies++
	}
	for s.Trophies >= 5 {
		s.Trophies -= 5
		s.ChampionshipCups++
	}
	for s.ChampionshipCups >= 5 {
		s.ChampionshipCups -= 5
		s.ChampionCups++
	}
}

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
	// GuildColors is guild.cgi: each create and join records its color's guild, and leaving keeps it.
	GuildColors   map[string]MatchGuild `json:"-"`
	NeedJoin      string                `json:"need_join,omitempty"`
	Status        string                `json:"status"`
	Round         int                   `json:"round"`
	GuildScores   map[string]int        `json:"guild_scores"` // Keyed by guild ID
	WinnerGuildID string                `json:"winner_guild_id,omitempty"`
	CreatedAt     time.Time             `json:"created_at"`
	UpdatedAt     time.Time             `json:"updated_at"`
}

// GvGMember represents a participant in a guild battle room.
type GvGMember struct {
	RoomID        string                    `json:"room_id"`
	CharacterID   string                    `json:"character_id"`
	JoinID        string                    `json:"join_id,omitempty"`
	CharacterName string                    `json:"character_name"`
	JobID         string                    `json:"job_id"`
	Level         int                       `json:"level"`
	HP            int                       `json:"hp"`
	MaxHP         int                       `json:"max_hp"`
	MP            *int                      `json:"mp,omitempty"`
	MaxMP         *int                      `json:"max_mp,omitempty"`
	ConsumedItems []corebattle.ConsumedItem `json:"consumed_items,omitempty"`
	GuildID       string                    `json:"guild_id"`
	GuildName     string                    `json:"guild_name"`
	GuildColor    string                    `json:"guild_color"`
	IsLeader      bool                      `json:"is_leader"`
	JoinedAt      time.Time                 `json:"joined_at"`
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
	Delivery *DeliveryOutcome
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
	MemberNames    []string  `json:"member_names"`
	Speed          int       `json:"speed"`
	Stage          int       `json:"stage"`
	CurrentMembers int       `json:"current_members"`
	MaxMembers     int       `json:"max_members"`
	PrizePool      int       `json:"prize_pool"`
	TargetWins     int       `json:"target_wins"`
	HasPassword    bool      `json:"has_password"`
	NeedJoin       string    `json:"need_join,omitempty"`
	Status         string    `json:"status"`
	Round          int       `json:"round"`
	CreatedAt      time.Time `json:"created_at"`
}

// RoundResolution represents the outcome of a GvG battle round.
type RoundResolution struct {
	Round                  int                  `json:"round"`
	Outcome                string               `json:"outcome"` // "round_win", "draw", "match_won", "match_draw"
	WinnerGuildID          string               `json:"winner_guild_id,omitempty"`
	WinnerGuildName        string               `json:"winner_guild_name,omitempty"`
	WinnerGuildColor       string               `json:"winner_guild_color,omitempty"`
	GuildScores            map[string]int       `json:"guild_scores"`
	MatchCompleted         bool                 `json:"match_completed"`
	OverallWinnerGuildID   string               `json:"overall_winner_guild_id,omitempty"`
	OverallWinnerGuildName string               `json:"overall_winner_guild_name,omitempty"`
	PrizeGP                int                  `json:"prize_gp,omitempty"`
	Turns                  int                  `json:"turns"`
	BattleLog              []corebattle.TurnLog `json:"battle_log,omitempty"`
}

// CreateRoomRequest specifies room initialization arguments.
type CreateRoomRequest struct {
	Name       string `json:"name"`
	Password   string `json:"password,omitempty"`
	Speed      int    `json:"speed,omitempty"`
	Stage      int    `json:"stage,omitempty"`
	MaxMembers int    `json:"max_members,omitempty"`
	TargetWins int    `json:"target_wins,omitempty"`
	NeedJoin   string `json:"need_join,omitempty"`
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
		NeedJoin:          d.Room.NeedJoin,
		Status:            d.Room.Status,
		Round:             d.Room.Round,
		CreatedAt:         d.Room.CreatedAt,
	}
}

func hashPassword(pw string) (string, error) {
	pw = strings.TrimSpace(validation.StripLegacyText(pw))
	if pw == "" {
		return "", nil
	}
	return coreplayer.HashPassword(pw)
}

func passwordMatches(hash, input string) bool {
	if hash == "" {
		return true
	}
	input = strings.TrimSpace(validation.StripLegacyText(input))
	if input == "" {
		return false
	}
	ok, err := coreplayer.VerifyPassword(input, hash)
	return err == nil && ok
}
