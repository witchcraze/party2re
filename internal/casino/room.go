package casino

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/validation"
)

type GameType string

const (
	GameTypeIndian  GameType = "indian"
	GameTypeHighLow GameType = "highlow"
	GameTypeDoppel  GameType = "doppel"
)

func (g GameType) Valid() bool {
	switch g {
	case GameTypeIndian, GameTypeHighLow, GameTypeDoppel:
		return true
	default:
		return false
	}
}

type RoomStatus string

const (
	RoomStatusWaiting    RoomStatus = "waiting"
	RoomStatusInProgress RoomStatus = "in_progress"
	RoomStatusDisbanded  RoomStatus = "disbanded"
)

type RoomSpeed int

const (
	SpeedFast   RoomSpeed = 12 // さくさく
	SpeedNormal RoomSpeed = 18 // まったり
	SpeedSlow   RoomSpeed = 28 // じっくり
)

var ValidSpeeds = map[RoomSpeed]bool{
	SpeedFast:   true,
	SpeedNormal: true,
	SpeedSlow:   true,
}

var ValidRates = map[int64]bool{
	1: true, 5: true, 10: true, 20: true, 50: true, 100: true, 500: true, 1000: true, 5000: true,
}

var AuthenticCardNames = [13]string{
	"Ａ", "２", "３", "４", "５", "６", "７", "８", "９", "10", "Ｊ", "Ｑ", "Ｋ",
}

const (
	MinPartyCount = 2
	MaxPartyCount = 8
	MinDoppelBet  = 10
)

var (
	ErrRoomNotFound             = errors.New("casino room not found")
	ErrRoomNameTaken            = errors.New("room name already exists")
	ErrInvalidRoomName          = errors.New("invalid room name: must be 1-50 chars without illegal characters")
	ErrInvalidGameType          = errors.New("invalid casino game type")
	ErrInvalidSpeed             = errors.New("invalid speed: must be 12, 18, or 28")
	ErrInvalidMaxPlayers        = errors.New("invalid max players: must be between 2 and 8")
	ErrInvalidRate              = errors.New("invalid rate: must be 1, 5, 10, 20, 50, 100, 500, 1000, or 5000")
	ErrInsufficientCoinsForRate = errors.New("insufficient coins for rate: creator needs rate * 5 coins")
	ErrCharacterExhausted       = errors.New("character is exhausted (tired >= 100) and cannot play")
	ErrRoomFull                 = errors.New("casino room is full")
	ErrAlreadyInRoom            = errors.New("character is already in this room")
	ErrInvalidPassword          = errors.New("invalid room password")
	ErrSpectatorsNotAllowed     = errors.New("spectators are not allowed in this room")
	ErrNotLeader                = errors.New("only room leader can perform this action")
	ErrCannotKickSelf           = errors.New("leader cannot kick self")
	ErrGameInProgress           = errors.New("cannot perform action while game is in progress")
	ErrMemberNotFound           = errors.New("character is not a member of this room")
	ErrNotEnoughPlayers         = errors.New("at least 2 participants required to start game")
	ErrSecondarySync            = errors.New("secondary synchronization failed")
)

// SecondarySyncError indicates that an authoritative room payload write succeeded,
// but a subsequent secondary synchronization (active room index or member key mapping) failed.
type SecondarySyncError struct {
	Err error
}

func (e *SecondarySyncError) Error() string {
	return fmt.Sprintf("secondary sync failed: %v", e.Err)
}

func (e *SecondarySyncError) Unwrap() error {
	return e.Err
}

func (e *SecondarySyncError) Is(target error) bool {
	return target == ErrSecondarySync
}

func validateRoomName(name string) (string, error) {
	normalized, err := validation.ValidateQuestName(name)
	if err != nil {
		return "", ErrInvalidRoomName
	}
	return normalized, nil
}

type Room struct {
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	GameType            GameType   `json:"game_type"`
	LeaderCharacterID   string     `json:"leader_character_id"`
	Speed               RoomSpeed  `json:"speed"`
	MaxPlayers          int        `json:"max_players"`
	Rate                int64      `json:"rate"`
	PasswordHash        string     `json:"-"`
	HasPassword         bool       `json:"has_password"`
	AllowSpectators     bool       `json:"allow_spectators"`
	Status              RoomStatus `json:"status"`
	Round               int        `json:"round"`
	CurrentBet          int64      `json:"current_bet"`
	MaxBet              int64      `json:"max_bet"`
	Pot                 int64      `json:"pot"`
	StartingPlayerCount int        `json:"starting_player_count,omitempty"`
	WinnerCharacterIDs  []string   `json:"winner_character_ids,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
	DepartureVersion    int        `json:"-"`
}

// MemberAction is what a participant declared this round: an Action, a
// HighLowAction, a DoppelMark or one of the states below.
type MemberAction string

const (
	MemberUndecided MemberAction = ""
	MemberWaiting   MemberAction = "waiting" // 待機中: sits out until the next start
	MemberHidden    MemberAction = "hidden"  // ？？？: a declaration masked from the viewer; never stored
)

type RoomMember struct {
	RoomID        string       `json:"room_id"`
	CharacterID   string       `json:"character_id"`
	CharacterName string       `json:"character_name,omitempty"`
	IsSpectator   bool         `json:"is_spectator"`
	Action        MemberAction `json:"action"`
	Card          int          `json:"card"` // -1 or 0..12
	CardDisplay   string       `json:"card_display,omitempty"`
	JoinedAt      time.Time    `json:"joined_at"`
	UpdatedAt     time.Time    `json:"updated_at"`
	LastActionAt  time.Time    `json:"last_action_at,omitzero"`
}

type RoomDetail struct {
	Room    Room         `json:"room"`
	Members []RoomMember `json:"members"`
	// Outcome is what the game action that returned this detail did; it is never stored.
	Outcome RoundOutcome `json:"-"`
}

// KickResult carries the display names for the lobby and room notices. It is
// zero when the kick had already been committed.
type KickResult struct {
	RoomName   string
	LeaderName string
	TargetName string
}

type CreateRoomRequest struct {
	Name            string    `json:"name"`
	GameType        GameType  `json:"game_type"`
	Speed           RoomSpeed `json:"speed"`
	MaxPlayers      int       `json:"max_players"`
	Rate            int64     `json:"rate"`
	Password        string    `json:"password,omitempty"`
	AllowSpectators bool      `json:"allow_spectators"`
}

type RoomLifecycleRepository interface {
	CreateRoom(ctx context.Context, room Room, leaderMember RoomMember) error
	GetRoom(ctx context.Context, roomID string) (*Room, error)
	GetRoomByName(ctx context.Context, name string) (*Room, error)
	GetRoomForUpdate(ctx context.Context, roomID string) (*Room, error)
	ListActiveRooms(ctx context.Context) ([]RoomDetail, error)
	UpdateRoom(ctx context.Context, room Room) error
	// UpdateRoomDetail publishes the complete staged action in one authoritative write.
	// ErrSecondarySync means the payload applied; SQL must still commit.
	UpdateRoomDetail(ctx context.Context, detail RoomDetail) error
	DeleteRoom(ctx context.Context, roomID string) error
}

type RoomIdleRepository interface {
	ListIdleRoomIDs(ctx context.Context, cutoff time.Time, limit int) ([]string, error)
	GetRoomForPurge(ctx context.Context, roomID string) (*RoomDetail, error)
	DeferIdleRoom(ctx context.Context, roomID string, cutoff time.Time) error
}

type RoomMemberRepository interface {
	GetCharacterRoom(ctx context.Context, characterID string) (string, error)
	AddMember(ctx context.Context, member RoomMember) error
	GetMember(ctx context.Context, roomID string, characterID string) (*RoomMember, error)
	GetMemberForUpdate(ctx context.Context, roomID string, characterID string) (*RoomMember, error)
	ListMembers(ctx context.Context, roomID string) ([]RoomMember, error)
	ListMembersForUpdate(ctx context.Context, roomID string) ([]RoomMember, error)
	UpdateMember(ctx context.Context, member RoomMember) error
	RemoveMember(ctx context.Context, roomID string, characterID string) error
}

type RoomRepository interface {
	RoomLifecycleRepository
	RoomIdleRepository
	RoomMemberRepository
	RoomLockRepository
	DeparturePublisher
}

func hashPassword(pass string) (string, error) {
	if pass == "" {
		return "", nil
	}
	return coreplayer.HashPassword(pass)
}

func verifyPassword(pass, hash string) bool {
	if hash == "" || pass == "" {
		return false
	}
	ok, err := coreplayer.VerifyPassword(pass, hash)
	return err == nil && ok
}

// CreateRoom creates a new casino multiplayer room and adds creator as leader (party2/lib/casino.cgi:335-377).
func (s *Service) CreateRoom(ctx context.Context, characterID string, req CreateRoomRequest) (*RoomDetail, error) {
	if characterID == "" {
		return nil, ErrInvalidCharacterID
	}
	name, err := validateRoomName(req.Name)
	if err != nil {
		return nil, err
	}
	if !req.GameType.Valid() {
		return nil, ErrInvalidGameType
	}
	if !ValidSpeeds[req.Speed] {
		return nil, ErrInvalidSpeed
	}
	if req.MaxPlayers < MinPartyCount || req.MaxPlayers > MaxPartyCount {
		return nil, ErrInvalidMaxPlayers
	}
	if s.roomRepo == nil {
		return nil, errors.New("room repository is required")
	}

	if req.GameType == GameTypeDoppel {
		if req.Rate < MinDoppelBet {
			return nil, ErrInvalidRate
		}
	} else {
		if !ValidRates[req.Rate] {
			return nil, ErrInvalidRate
		}
	}

	passwordHash, err := hashPassword(req.Password)
	if err != nil {
		return nil, err
	}

	var detail *RoomDetail
	if err := s.RecoverCharacterDeparture(ctx, characterID); err != nil {
		return nil, err
	}
	err = s.runInTx(ctx, func(txCtx context.Context) error {
		existing, err := s.roomRepo.GetRoomByName(txCtx, name)
		if err != nil && !errors.Is(err, ErrRoomNotFound) {
			return err
		}
		if existing != nil && existing.Status != RoomStatusDisbanded {
			return ErrRoomNameTaken
		}

		acc, err := s.repo.GetAccount(txCtx, characterID)
		if err != nil {
			return err
		}
		requiredCoins := req.Rate * 5
		if req.GameType == GameTypeDoppel {
			requiredCoins = req.Rate
		}
		if acc.Coins < requiredCoins {
			return ErrInsufficientCoinsForRate
		}

		now := time.Now().UTC()
		roomID := id.New()
		r := Room{
			ID:                roomID,
			Name:              name,
			GameType:          req.GameType,
			LeaderCharacterID: characterID,
			Speed:             req.Speed,
			MaxPlayers:        req.MaxPlayers,
			Rate:              req.Rate,
			PasswordHash:      passwordHash,
			HasPassword:       req.Password != "",
			AllowSpectators:   req.AllowSpectators,
			Status:            RoomStatusWaiting,
			Round:             0,
			CurrentBet:        req.Rate,
			MaxBet:            req.Rate * 5,
			Pot:               0,
			CreatedAt:         now,
			UpdatedAt:         now,
		}

		leader := RoomMember{
			RoomID:      roomID,
			CharacterID: characterID,
			IsSpectator: false,
			Action:      MemberWaiting,
			Card:        -1,
			JoinedAt:    now,
			UpdatedAt:   now,
		}

		if err := s.checkAdmissionDeparture(txCtx, characterID); err != nil {
			return err
		}
		if err := s.roomRepo.CreateRoom(txCtx, r, leader); err != nil {
			return err
		}

		detail = &RoomDetail{
			Room:    r,
			Members: []RoomMember{leader},
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return detail, nil
}

const IdleRoomTimeout = 1800 * time.Second // 30 minutes (party2/lib/casino.cgi:38)

// ListRooms returns public summaries of active rooms without changing them.
func (s *Service) ListRooms(ctx context.Context) ([]RoomSummary, error) {
	if s.roomRepo == nil {
		return nil, errors.New("room repository is required")
	}
	rooms, err := s.roomRepo.ListActiveRooms(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]RoomSummary, 0, len(rooms))
	for _, detail := range rooms {
		if detail.Room.Status == RoomStatusDisbanded {
			continue
		}
		result = append(result, summarizeRoom(detail))
	}
	slices.SortFunc(result, func(a, b RoomSummary) int { return strings.Compare(a.ID, b.ID) })
	return result[:min(100, len(result))], nil
}

// StartGame starts the round for the room's configured GameType (party2/lib/_casino.cgi:24-32).
func (s *Service) StartGame(ctx context.Context, roomID string, leaderID string) (*RoomDetail, error) {
	return s.withRoomGame(ctx, roomID, leaderID, func(ctx context.Context, gameType GameType) (*RoomDetail, error) {
		switch gameType {
		case GameTypeIndian:
			return s.StartIndianPoker(ctx, roomID, leaderID)
		case GameTypeHighLow:
			return s.StartHighLow(ctx, roomID, leaderID)
		case GameTypeDoppel:
			return s.StartDoppel(ctx, roomID, leaderID)
		default:
			return nil, ErrInvalidGameType
		}
	})
}

// PlayRoomAction routes a player's action according to the room's GameType.
// action is an Indian or High & Low action, or a Doppel mark.
func (s *Service) PlayRoomAction(ctx context.Context, roomID string, characterID string, action string) (*RoomDetail, error) {
	return s.withRoomGame(ctx, roomID, characterID, func(ctx context.Context, gameType GameType) (*RoomDetail, error) {
		switch gameType {
		case GameTypeIndian:
			return s.PlayIndianPokerAction(ctx, roomID, characterID, Action(action))
		case GameTypeHighLow:
			return s.PlayHighLowAction(ctx, roomID, characterID, HighLowAction(action))
		case GameTypeDoppel:
			markIdx, err := ParseDoppelMark(action)
			if err != nil {
				return nil, err
			}
			return s.PlayDoppelAction(ctx, roomID, characterID, markIdx)
		default:
			return nil, ErrInvalidGameType
		}
	})
}

func (s *Service) withRoomGame(ctx context.Context, roomID, characterID string, dispatch func(context.Context, GameType) (*RoomDetail, error)) (*RoomDetail, error) {
	if s.roomRepo == nil {
		return nil, errors.New("room repository is required")
	}
	var detail *RoomDetail
	err := s.withRoomMutationLock(ctx, roomID, characterID, func(lockedCtx context.Context) error {
		room, err := s.roomRepo.GetRoom(lockedCtx, roomID)
		if err != nil {
			return err
		}
		// The selected handler can reuse this room lock and its completed departure recovery.
		dispatchCtx := context.WithValue(lockedCtx, roomMutationContextKey{}, roomMutationScope{roomID, characterID})
		detail, err = dispatch(dispatchCtx, room.GameType)
		return err
	})
	if err != nil {
		return nil, err
	}
	return detail, nil
}
