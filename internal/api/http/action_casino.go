package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/placelog"
)

// CasinoService is the Casino surface used by its scenes and commands.
type CasinoService interface {
	GetAccount(ctx context.Context, characterID string) (casino.Account, error)
	ExchangeGoldToCoins(ctx context.Context, characterID string, coins int64) (casino.Account, corecharacter.Character, error)
	ExchangePrize(ctx context.Context, characterID string, costCoins int64, count int) (casino.PrizeExchangeResult, error)
	SpinSlot(ctx context.Context, characterID string, bet int64) (casino.SpinResult, casino.Account, error)
	casinoRoomService
}

type casinoRoomService interface {
	ListRooms(ctx context.Context) ([]casino.RoomSummary, error)
	ListRoomPage(ctx context.Context, offset, limit int) ([]casino.RoomSummary, bool, error)
	GetRoomSummary(ctx context.Context, roomID string) (*casino.RoomSummary, error)
	CreateRoom(ctx context.Context, characterID string, req casino.CreateRoomRequest) (*casino.RoomDetail, error)
	GetRoomView(ctx context.Context, roomID, playerID, characterID string) (*casino.RoomView, error)
	JoinRoom(ctx context.Context, roomID string, characterID string, password string) (*casino.RoomDetail, error)
	SpectateRoom(ctx context.Context, roomID string, characterID string, password string) (*casino.RoomDetail, error)
	LeaveRoom(ctx context.Context, roomID string, characterID string) (*casino.RoundOutcome, error)
	KickMember(ctx context.Context, roomID string, leaderID string, targetID string) (casino.KickResult, error)
	RecoverCharacterDeparture(ctx context.Context, characterID string) error
	StartGame(ctx context.Context, roomID string, leaderID string) (*casino.RoomDetail, error)
	PlayRoomAction(ctx context.Context, roomID string, characterID string, action string) (*casino.RoomDetail, error)
	RenewRoom(ctx context.Context, roomID, characterID string, publish func(context.Context) error) error
}

type casinoSlotParams struct {
	Bet int64 `json:"bet"`
}

type casinoExchangeParams struct {
	Coins int64 `json:"coins"`
}

type casinoPrizeExchangeParams struct {
	CostCoins int64 `json:"cost_coins"`
	Count     int   `json:"count"`
}

type casinoRoomCreateParams struct {
	Name            string           `json:"name"`
	GameType        casino.GameType  `json:"game_type"`
	Speed           casino.RoomSpeed `json:"speed"`
	MaxPlayers      int              `json:"max_players"`
	Rate            int64            `json:"rate"`
	Password        string           `json:"password"`
	AllowSpectators bool             `json:"allow_spectators"`
}

type casinoRoomEntryParams struct {
	RoomID   string `json:"room_id"`
	Password string `json:"password"`
}

type casinoRoomKickParams struct {
	RoomID            string `json:"room_id"`
	TargetCharacterID string `json:"target_character_id"`
}

type casinoRoomPlayParams struct {
	RoomID string `json:"room_id"`
	Action string `json:"action"`
}

// Room commands return only the room; members' cards and marks are observed
// through the masked activity scene.
type casinoRoomResult struct {
	RoomID  string `json:"room_id"`
	Message string `json:"message,omitempty"`
	commandEcho
}

// casinoUnloggedResult is a room command that writes no row but keeps its wait:
// an empty commandEcho would release it, while nigeru's reload sets it even
// when $mes is private (_casino.cgi:209–228, lib/system.cgi:438–440).
type casinoUnloggedResult struct {
	RoomID string `json:"room_id"`
}

type casinoSlotResult struct {
	casino.SpinResult
	Coins   int64  `json:"coins"`
	Message string `json:"message"`
}

type casinoExchangeResult struct {
	Coins     int64  `json:"coins"`
	Gold      int    `json:"gold"`
	NPCSpeech string `json:"npc_speech"`
	commandEcho
}

type casinoPrizeExchangeResult struct {
	casino.PrizeExchangeResult
	NPCSpeech string `json:"npc_speech"`
	commandEcho
}

// WithCasino configures the casino scenes and commands.
func WithCasino(service CasinoService) Option {
	return func(h *Handler) {
		h.casino = service
		if service == nil {
			withActionCommand[casinoSlotParams]("casino_slot", nil, nil)(h)
			withEchoCommand[casinoExchangeParams, casinoExchangeResult]("casino_exchange", nil, nil)(h)
			withEchoCommand[casinoPrizeExchangeParams, casinoPrizeExchangeResult]("casino_prize_exchange", nil, nil)(h)
			withEchoCommand[casinoRoomCreateParams, casinoRoomResult]("casino_room_create", nil, nil)(h)
			withEchoCommand[casinoRoomEntryParams, casinoRoomResult]("casino_room_join", nil, nil)(h)
			withActionCommand[casinoRoomEntryParams]("casino_room_spectate", nil, nil)(h)
			withActionCommand[casinoRoomPlayParams]("casino_room_action", nil, nil)(h)
			withActionCommand[casinoRoomKickParams]("casino_room_kick", nil, nil)(h)
			withActionCommand[CasinoRoomParams]("casino_room_leave", nil, nil)(h)
			withActionCommand[CasinoRoomParams]("casino_room_start", nil, nil)(h)
			return
		}
		withActionCommand("casino_slot", func(ctx context.Context, actor string, p casinoSlotParams) (any, error) {
			spin, account, err := service.SpinSlot(ctx, actor, p.Bet)
			if err != nil {
				return nil, err
			}
			return casinoSlotResult{SpinResult: spin, Coins: account.Coins, Message: casinoSlotMessage(spin)}, nil
		}, casinoActionRejection)(h)
		withEchoCommand("casino_exchange", func(ctx context.Context, actor string, p casinoExchangeParams) (casinoExchangeResult, error) {
			account, char, err := service.ExchangeGoldToCoins(ctx, actor, p.Coins)
			if err != nil {
				return casinoExchangeResult{}, err
			}
			speech := fmt.Sprintf("はい、コイン%d枚です。お確かめくださいね☆", p.Coins)
			return casinoExchangeResult{account.Coins, char.Money, speech, commandEcho{target: fmt.Sprint(p.Coins), reply: speech}}, nil
		}, casinoActionRejection)(h)
		withEchoCommand("casino_prize_exchange", func(ctx context.Context, actor string, p casinoPrizeExchangeParams) (casinoPrizeExchangeResult, error) {
			// Read the name first: a failed read after the exchange would hide a committed outcome.
			char, err := h.characters.Get(ctx, actor)
			if err != nil {
				return casinoPrizeExchangeResult{}, err
			}
			res, err := service.ExchangePrize(ctx, actor, p.CostCoins, p.Count)
			if err != nil {
				return casinoPrizeExchangeResult{}, err
			}
			// The prize list fills ＠こうかん>N枚; ×count is typed only for more than one (casino.cgi:598-601,636).
			target := fmt.Sprintf("%d枚", res.Prize.CostCoins)
			if res.Count > 1 {
				target += fmt.Sprintf("×%d", res.Count)
			}
			speech := fmt.Sprintf("%sを%d個、%sさんの預かり所へ届けました。お代のコイン%d枚、確かにいただきましたよ☆", res.Prize.ItemName, res.Count, char.Name, res.TotalCostCoins)
			return casinoPrizeExchangeResult{res, speech, commandEcho{target: target, reply: speech}}, nil
		}, casinoActionRejection)(h)
		// Entering a room leaves the lobby's member list (casino.cgi:376,469,513).
		enter := func(ctx context.Context, actor string, room *casino.RoomDetail, err error) (casino.Room, error) {
			if err != nil {
				return casino.Room{}, err
			}
			h.leavePlace(ctx, actor)
			return room.Room, nil
		}
		withEchoCommand("casino_room_create", func(ctx context.Context, actor string, p casinoRoomCreateParams) (casinoRoomResult, error) {
			room, err := service.CreateRoom(ctx, actor, casino.CreateRoomRequest{
				Name: p.Name, GameType: p.GameType, Speed: p.Speed, MaxPlayers: p.MaxPlayers, Rate: p.Rate, Password: p.Password, AllowSpectators: p.AllowSpectators,
			})
			r, err := enter(ctx, actor, room, err)
			return casinoRoomResult{RoomID: r.ID, commandEcho: casinoCreationEcho(r)}, err
		}, casinoActionRejection)(h)
		// ＠さんか drops the typed ＠あいことば before the row is written (casino.cgi:397).
		withEchoCommand("casino_room_join", func(ctx context.Context, actor string, p casinoRoomEntryParams) (casinoRoomResult, error) {
			room, err := service.JoinRoom(ctx, p.RoomID, actor, p.Password)
			r, err := enter(ctx, actor, room, err)
			return casinoRoomResult{RoomID: r.ID, commandEcho: commandEcho{target: r.Name}}, err
		}, casinoActionRejection)(h)
		// ＠けんがく answers with a private $mes, so it writes no row (casino.cgi:511).
		withActionCommand("casino_room_spectate", func(ctx context.Context, actor string, p casinoRoomEntryParams) (any, error) {
			room, err := service.SpectateRoom(ctx, p.RoomID, actor, p.Password)
			r, err := enter(ctx, actor, room, err)
			if err != nil {
				return nil, err
			}
			return casinoRoomResult{RoomID: r.ID, Message: r.Name + "の見学を始めます。"}, nil
		}, casinoActionRejection)(h)
		withActionCommand("casino_room_start", func(ctx context.Context, actor string, p CasinoRoomParams) (any, error) {
			if _, err := service.StartGame(ctx, p.RoomID, actor); err != nil {
				return nil, err
			}
			return casinoRoomResult{RoomID: p.RoomID, commandEcho: commandEcho{speaker: casinoRoomSpeaker, reply: "ゲームが始まりました。"}}, nil
		}, casinoActionRejection)(h)
		withActionCommand("casino_room_action", func(ctx context.Context, actor string, p casinoRoomPlayParams) (any, error) {
			room, err := service.PlayRoomAction(ctx, p.RoomID, actor, p.Action)
			if err != nil {
				return nil, err
			}
			return casinoRoomResult{RoomID: p.RoomID, commandEcho: casinoPlayEcho(room.Room, p.Action, room.Outcome)}, nil
		}, casinoActionRejection)(h)
		withActionCommand("casino_room_kick", func(ctx context.Context, actor string, p casinoRoomKickParams) (any, error) {
			res, err := service.KickMember(ctx, p.RoomID, actor, p.TargetCharacterID)
			if err != nil {
				return nil, err
			}
			h.appendKickPlaceLog(ctx, placelog.Place{Kind: placelog.KindFacility, ID: "casino"}, res.RoomName, res.LeaderName, p.TargetCharacterID)
			if res == (casino.KickResult{}) {
				return casinoUnloggedResult{RoomID: p.RoomID}, nil
			}
			return casinoRoomResult{RoomID: p.RoomID, commandEcho: commandEcho{speaker: casinoRoomSpeaker, target: res.TargetName, outcome: "部屋から外しました。"}}, nil
		}, casinoActionRejection)(h)
		withActionCommand("casino_room_leave", func(ctx context.Context, actor string, p CasinoRoomParams) (any, error) {
			outcome, err := service.LeaveRoom(ctx, p.RoomID, actor)
			if err != nil {
				return nil, err
			}
			if outcome == nil {
				return casinoUnloggedResult{RoomID: p.RoomID}, nil
			}
			// Recovery offers the exit from an activity conflict, whose scene is not the room.
			place := placelog.Place{Kind: placeKindCasinoRoom, ID: p.RoomID}
			return casinoRoomResult{RoomID: p.RoomID, commandEcho: commandEcho{place: place, speaker: casinoRoomSpeaker, reply: casinoOutcomeText(*outcome)}}, nil
		}, casinoActionRejection)(h)
	}
}

var (
	casinoGameNames  = map[casino.GameType]string{casino.GameTypeDoppel: "ドッペル", casino.GameTypeHighLow: "ハイロウ", casino.GameTypeIndian: "インディアン"}
	casinoSpeedNames = map[casino.RoomSpeed]string{casino.SpeedFast: "さくさく", casino.SpeedNormal: "まったり", casino.SpeedSlow: "じっくり"}
)

// casinoCreationEcho is the row _create_room assigns to $com: the password
// shows only as 必要 (casino.cgi:362-370).
func casinoCreationEcho(r casino.Room) commandEcho {
	bet := fmt.Sprintf("レート%d", r.Rate)
	if r.GameType == casino.GameTypeDoppel {
		bet = fmt.Sprintf("賭けコイン%d枚", r.Rate)
	}
	target := fmt.Sprintf("%s＠%s＠参加人数>%d人＠%s", r.Name, bet, r.MaxPlayers, casinoSpeedNames[r.Speed])
	if r.HasPassword {
		target += "＠合言葉>必要"
	}
	return commandEcho{verb: casinoGameNames[r.GameType], target: target}
}

var casinoSlotMarks = map[casino.SlotSymbol]string{
	casino.SymbolCherry: "∞", casino.SymbolNote: "♪", casino.SymbolDagger: "†", casino.SymbolStar: "★", casino.SymbolSeven: "７",
}

// casinoSlotMessage is the ＠＄Nすろっと reply (casino.cgi slot).
func casinoSlotMessage(spin casino.SpinResult) string {
	lines := []string{fmt.Sprintf("コイン%d枚を賭けました。", spin.BetCoins), "【" + casinoSlotMarks[spin.Reels[0]] + "】【" + casinoSlotMarks[spin.Reels[1]] + "】【" + casinoSlotMarks[spin.Reels[2]] + "】"}
	switch {
	case !spin.IsWin:
		lines = append(lines, "外れました。賭けたコインは戻りません。")
	case spin.Reels[0] == spin.Reels[2] && spin.Reels[1] == spin.Reels[2]:
		lines = append(lines, fmt.Sprintf("当たり！ %sが三つ並びました。払い戻しはコイン%d枚です。", casinoSlotMarks[spin.Reels[0]], spin.PayoutCoins-spin.BonusCoins))
	default:
		lines = append(lines, fmt.Sprintf("当たり！ 左から%sが二つ並びました。払い戻しはコイン%d枚です。", casinoSlotMarks[spin.Reels[0]], spin.PayoutCoins-spin.BonusCoins))
	}
	if spin.BonusCoins > 0 {
		lines = append(lines, "祈りの効果で、払い戻しが少し増えました。")
	}
	return strings.Join(lines, "\n")
}

func casinoActionRejection(err error) (int, ErrorDetail) {
	type rejection struct {
		status        int
		code, message string
	}
	for target, r := range map[error]rejection{
		corecharacter.ErrNotFound:          {http.StatusNotFound, "CHARACTER_NOT_FOUND", "character not found"},
		casino.ErrRoomNotFound:             {http.StatusNotFound, "CASINO_ROOM_NOT_FOUND", "casino room not found"},
		casino.ErrMemberNotFound:           {http.StatusNotFound, "CASINO_MEMBER_NOT_FOUND", "character is not a member of this room"},
		casino.ErrInvalidPassword:          {http.StatusForbidden, "CASINO_INVALID_PASSWORD", "password is invalid"},
		casino.ErrSpectatorsNotAllowed:     {http.StatusForbidden, "CASINO_SPECTATORS_NOT_ALLOWED", "spectators are not allowed in this room"},
		casino.ErrNotLeader:                {http.StatusForbidden, "CASINO_NOT_LEADER", "only room leader can perform this action"},
		casino.ErrCannotKickSelf:           {http.StatusForbidden, "CASINO_CANNOT_KICK_SELF", "leader cannot kick self"},
		casino.ErrSpectatorCannot:          {http.StatusForbidden, "CASINO_SPECTATOR", "spectators cannot play actions"},
		casino.ErrAlreadyActed:             {http.StatusConflict, "CASINO_ALREADY_ACTED", "character has already acted in the current round"},
		casino.ErrGameInProgress:           {http.StatusConflict, "CASINO_GAME_IN_PROGRESS", "cannot perform action while game is in progress"},
		casino.ErrGameNotInRound:           {http.StatusConflict, "CASINO_GAME_NOT_IN_ROUND", "game is not currently in progress"},
		casino.ErrRoomNameTaken:            {http.StatusConflict, "CASINO_ROOM_NAME_TAKEN", "room name already exists"},
		casino.ErrRoomFull:                 {http.StatusConflict, "CASINO_ROOM_FULL", "casino room is full"},
		casino.ErrAlreadyInRoom:            {http.StatusConflict, "CASINO_ALREADY_IN_ROOM", "character is already in this room"},
		casino.ErrNotEnoughPlayers:         {http.StatusConflict, "CASINO_NOT_ENOUGH_PLAYERS", "at least 2 participants required to start game"},
		casino.ErrCharacterExhausted:       {http.StatusConflict, "CASINO_EXHAUSTED", "character is exhausted (tired >= 100) and cannot play"},
		casino.ErrInsufficientCoins:        {http.StatusUnprocessableEntity, "CASINO_INSUFFICIENT_COINS", "insufficient casino coins"},
		casino.ErrInsufficientCoinsForRate: {http.StatusUnprocessableEntity, "CASINO_INSUFFICIENT_COINS", "insufficient coins for rate: creator needs rate * 5 coins"},
		casino.ErrInsufficientGold:         {http.StatusUnprocessableEntity, "CASINO_INSUFFICIENT_GOLD", "insufficient character gold for coin exchange"},
		casino.ErrJobNotEligibleForSlot200: {http.StatusUnprocessableEntity, "CASINO_SLOT_JOB_REQUIRED", "job 46 (gambler) is required for 200 slot"},
		casino.ErrInvalidAmount:            {http.StatusBadRequest, "CASINO_INVALID_INPUT", "amount must be positive"},
		casino.ErrCoinOverflow:             {http.StatusBadRequest, "CASINO_INVALID_INPUT", "gold calculation overflow"},
		casino.ErrInvalidBetRate:           {http.StatusBadRequest, "CASINO_INVALID_INPUT", "invalid slot bet rate (allowed: 1, 10, 50, 100, 200)"},
		casino.ErrPrizeNotFound:            {http.StatusBadRequest, "CASINO_INVALID_INPUT", "casino prize not found"},
		casino.ErrInvalidCount:             {http.StatusBadRequest, "CASINO_INVALID_INPUT", "exchange count must be positive"},
		casino.ErrInvalidRoomName:          {http.StatusBadRequest, "CASINO_INVALID_NAME", "room name must be 1 to 50 characters without whitespace or prohibited characters"},
		casino.ErrInvalidGameType:          {http.StatusBadRequest, "CASINO_INVALID_INPUT", "invalid casino game type"},
		casino.ErrInvalidSpeed:             {http.StatusBadRequest, "CASINO_INVALID_INPUT", "invalid speed: must be 12, 18, or 28"},
		casino.ErrInvalidMaxPlayers:        {http.StatusBadRequest, "CASINO_INVALID_INPUT", "invalid max players: must be between 2 and 8"},
		casino.ErrInvalidRate:              {http.StatusBadRequest, "CASINO_INVALID_RATE", fmt.Sprintf("choose a listed rate, or stake at least %d coins on doppel", casino.MinDoppelBet)},
		casino.ErrInvalidAction:            {http.StatusBadRequest, "CASINO_INVALID_INPUT", "invalid casino action: must be call, showdown, or fold"},
		casino.ErrInvalidHighLowAction:     {http.StatusBadRequest, "CASINO_INVALID_INPUT", "invalid high & low action: must be call, high, low (3+ players), or fold"},
		casino.ErrLowNotAllowedTwo:         {http.StatusBadRequest, "CASINO_INVALID_INPUT", "low action is only available with more than 2 participants"},
		casino.ErrHighLowCallUnavailable:   {http.StatusBadRequest, "CASINO_INVALID_INPUT", "call is only available below the max bet with enough coins"},
		casino.ErrInvalidDoppelMark:        {http.StatusBadRequest, "CASINO_INVALID_INPUT", "invalid doppel mark: must be a mark symbol"},
		casino.ErrInvalidDoppelMarkIndex:   {http.StatusBadRequest, "CASINO_INVALID_INPUT", "invalid doppel mark index for party size"},
		coreplayer.ErrPasswordTooLong:      {http.StatusBadRequest, "CASINO_INVALID_INPUT", "password exceeds maximum length"},
	} {
		if errors.Is(err, target) {
			return r.status, ErrorDetail{Code: r.code, Message: r.message}
		}
	}
	return 0, ErrorDetail{}
}
