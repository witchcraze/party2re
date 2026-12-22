package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/challenge"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/pagination"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
)

// PartyService is the Party lobby port used by the quest scene and its commands.
type PartyService interface {
	CreateParty(ctx context.Context, leaderCharID string, req party.CreatePartyRequest) (party.PartyDetail, error)
	ListParties(ctx context.Context, status string, limit, offset int) (pagination.Page[party.PartySummary], error)
	GetPartySummary(ctx context.Context, partyID string) (party.PartySummary, error)
	JoinParty(ctx context.Context, partyID, characterID, password string) (party.PartyDetail, error)
	LeaveParty(ctx context.Context, partyID, characterID string) (party.LeaveResult, error)
	KickMember(ctx context.Context, partyID, leaderCharID, targetCharID string) (party.KickResult, error)
	RenewLobby(ctx context.Context, partyID, characterID string, publish func(context.Context) error) error
	GetParty(ctx context.Context, partyID string) (party.PartyDetail, error)
}

// WithParty connects the quest scene's lobby list and the lobby commands.
func WithParty(p PartyService) Option {
	return func(h *Handler) {
		h.parties = p
		partyCreateCommand(p)(h)
		challengeCreateCommand(p)(h)
		dungeonCreateCommand(p)(h)
		partyJoinCommand(p)(h)
		partyLeaveCommand(p)(h)
		partyKickCommand(p)(h)
	}
}

// ＠パーティー form fields (quest.cgi:347–358); ＠ダンジョン has the same fields
// (quest.cgi:365–377) with the Dungeon map as stage_id.
type partyCreateParams struct {
	Name            string `json:"name"`
	StageID         string `json:"stage_id"`
	Speed           int    `json:"speed"`
	MaxMembers      int    `json:"max_members"`
	NeedJoin        string `json:"need_join"`
	Password        string `json:"password"`
	AllowSpectators *bool  `json:"allow_spectators"`
}

// ＠チャレンジ form fields (quest.cgi:418–429); the stage fixes the cap and join condition.
type challengeCreateParams struct {
	Name            string `json:"name"`
	StageID         string `json:"stage_id"`
	Speed           int    `json:"speed"`
	Password        string `json:"password"`
	AllowSpectators *bool  `json:"allow_spectators"`
}

// allowsVisitors reads a form's 見学可 checkbox, checked by default (quest.cgi:357).
func allowsVisitors(v *bool) bool { return v == nil || *v }

type partyJoinParams struct {
	PartyID  string `json:"party_id"`
	Password string `json:"password"`
}

type partyLeaveParams struct {
	PartyID string `json:"party_id"`
}

type partyKickParams struct {
	PartyID           string `json:"party_id"`
	TargetCharacterID string `json:"target_character_id"`
}

// escapeMessage is the participant departure notice from _battle.cgi:1229-1247,1335.
const escapeMessage = "戦闘から離脱しました。"

// leaveResponse reports a room departure with the legacy battle-end delivery notice, if any.
type leaveResponse struct {
	Message        string `json:"message"`
	DeliveryNotice string `json:"delivery_notice,omitempty"`
	commandEcho
}

// leaveEcho logs ＠にげる, and the leader handover, in a room that keeps members;
// without a roomName the leave set $mes (_battle.cgi:1330–1345).
func leaveEcho(roomID, roomName, newLeader string) commandEcho {
	if roomName == "" {
		return commandEcho{}
	}
	echo := commandEcho{place: placelog.Place{Kind: placelog.KindQuestRoom, ID: roomID}}
	if newLeader != "" {
		echo.reply = leaderChangeText(roomName, newLeader)
	}
	return echo
}

func leaderChangeText(room, leader string) string {
	return room + "のリーダーは" + leader + "に引き継がれました。"
}

func (h *Handler) wireRecoveredLeaveHooks() {
	if h.placeLog == nil {
		return
	}
	if hook, ok := h.pvp.(interface {
		SetRecoveredLeaveHook(func(context.Context, pvp.RecoveredLeave))
	}); ok {
		hook.SetRecoveredLeaveHook(func(ctx context.Context, left pvp.RecoveredLeave) {
			h.appendRecoveredLeave(ctx, left.RoomID, left.RoomName, left.ActorID, left.ActorName, left.ActorColor, left.NewLeader, left.OccurredAt)
		})
	}
	if hook, ok := h.pvp.(interface {
		SetRecoveredKickHook(func(context.Context, pvp.RecoveredKick))
	}); ok {
		hook.SetRecoveredKickHook(func(ctx context.Context, kicked pvp.RecoveredKick) {
			h.appendRecoveredKick(ctx, kicked.RoomID, kicked.RoomName, kicked.LeaderID, kicked.LeaderName, kicked.LeaderColor, kicked.TargetID, kicked.TargetName, kicked.OccurredAt)
		})
	}
	if hook, ok := h.gvg.(interface {
		SetRecoveredLeaveHook(func(context.Context, gvg.RecoveredLeave))
	}); ok {
		hook.SetRecoveredLeaveHook(func(ctx context.Context, left gvg.RecoveredLeave) {
			h.appendRecoveredLeave(ctx, left.RoomID, left.RoomName, left.ActorID, left.ActorName, left.ActorColor, left.NewLeader, left.OccurredAt)
		})
	}
}

func (h *Handler) appendRecoveredLeave(ctx context.Context, roomID, roomName, actorID, actorName, actorColor, newLeader string, occurredAt time.Time) {
	if h.placeLog == nil || roomID == "" {
		return
	}
	now := occurredAt.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rows := []placelog.Entry{{
		OccurredAt:         now,
		SpeakerKind:        placelog.SpeakerCharacter,
		SpeakerCharacterID: actorID,
		Name:               actorName,
		Color:              actorColor,
		Text:               legacyVerb("pvp_leave"),
	}}
	if newLeader != "" {
		rows = append(rows, placelog.Entry{
			OccurredAt:  now,
			SpeakerKind: placelog.SpeakerNPC,
			Name:        "＠",
			Color:       npcColor,
			Text:        leaderChangeText(roomName, newLeader),
		})
	}
	place := placelog.Place{Kind: placelog.KindQuestRoom, ID: roomID}
	if err := h.placeLog.Append(ctx, place, rows...); err != nil {
		slog.WarnContext(ctx, "recovered leave place log append failed", slog.String("place", place.Kind+":"+place.ID), slog.String("error", err.Error()))
	}
}

func (h *Handler) appendRecoveredKick(ctx context.Context, roomID, roomName, leaderID, leaderName, leaderColor, targetID, targetName string, occurredAt time.Time) {
	if h.placeLog == nil || roomID == "" {
		return
	}
	now := occurredAt.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if targetName != "" {
		place := placelog.Place{Kind: placelog.KindQuestRoom, ID: roomID}
		row := placelog.Entry{
			OccurredAt:         now,
			SpeakerKind:        placelog.SpeakerCharacter,
			SpeakerCharacterID: leaderID,
			Name:               leaderName,
			Color:              leaderColor,
			Text:               legacyVerb("pvp_kick") + ">" + targetName + " " + kickEcho(targetName).Message,
		}
		if err := h.placeLog.Append(ctx, place, row); err != nil {
			slog.WarnContext(ctx, "recovered kick place log append failed", slog.String("place", place.Kind+":"+place.ID), slog.String("error", err.Error()))
		}
	}
	if targetID != "" {
		h.appendKickPlaceLog(ctx, questLobbyPlace, roomName, leaderName, targetID)
	}
}

type partyEntryResult struct {
	party.PartyDetail
	commandEcho
}

func partyCreationResult(detail party.PartyDetail) partyEntryResult {
	p := detail.Party
	echo := questCreationEcho(p.Name, "＠冒険場所>"+detail.StageName, p.MaxMembers, p.Speed, p.PasswordHash != "", "合言葉")
	return partyEntryResult{detail, echo}
}

func partyCreateCommand(service PartyService) Option {
	if service == nil {
		return withEchoCommand[partyCreateParams, partyEntryResult]("party_create", nil, nil)
	}
	return withEchoCommand("party_create", func(ctx context.Context, actor string, p partyCreateParams) (partyEntryResult, error) {
		detail, err := service.CreateParty(ctx, actor, party.CreatePartyRequest{
			Name: p.Name, StageID: p.StageID, Speed: p.Speed, MaxMembers: p.MaxMembers, NeedJoin: p.NeedJoin, Password: p.Password, AllowSpectators: allowsVisitors(p.AllowSpectators),
		})
		return partyCreationResult(detail), err
	}, partyLobbyRejection)
}

func challengeCreateCommand(service PartyService) Option {
	if service == nil {
		return withEchoCommand[challengeCreateParams, partyEntryResult]("challenge_create", nil, nil)
	}
	return withEchoCommand("challenge_create", func(ctx context.Context, actor string, p challengeCreateParams) (partyEntryResult, error) {
		detail, err := service.CreateParty(ctx, actor, party.CreatePartyRequest{
			Name: p.Name, Kind: party.KindChallenge, StageID: p.StageID, Speed: p.Speed, Password: p.Password, AllowSpectators: allowsVisitors(p.AllowSpectators),
		})
		return partyCreationResult(detail), err
	}, challengeCreateRejection)
}

func dungeonCreateCommand(service PartyService) Option {
	if service == nil {
		return withEchoCommand[partyCreateParams, partyEntryResult]("dungeon_create", nil, nil)
	}
	return withEchoCommand("dungeon_create", func(ctx context.Context, actor string, p partyCreateParams) (partyEntryResult, error) {
		detail, err := service.CreateParty(ctx, actor, party.CreatePartyRequest{
			Name: p.Name, Kind: party.KindDungeon, StageID: p.StageID, Speed: p.Speed, MaxMembers: p.MaxMembers, NeedJoin: p.NeedJoin, Password: p.Password, AllowSpectators: allowsVisitors(p.AllowSpectators),
		})
		return partyCreationResult(detail), err
	}, dungeonCreateRejection)
}

// dungeonCreateRejection words the map gate as the form does (quest.cgi:536–541).
func dungeonCreateRejection(err error) (int, ErrorDetail) {
	if errors.Is(err, dungeon.ErrDungeonNotFound) || errors.Is(err, dungeon.ErrJobLevelRequired) {
		return dungeonRunRejection(err)
	}
	return partyLobbyRejection(err)
}

// challengeCreateRejection words the stocked level-up as a challenge (quest.cgi:713).
func challengeCreateRejection(err error) (int, ErrorDetail) {
	status, detail := partyLobbyRejection(err)
	if detail.Code == "PARTY_LEVEL_UP_STOCKED" {
		detail.Message = "未処理のレベルアップが残っているため挑戦できません。先にレベルアップを済ませてください。"
	}
	return status, detail
}

func partyJoinCommand(service PartyService) Option {
	if service == nil {
		return withEchoCommand[partyJoinParams, partyEntryResult]("party_join", nil, nil)
	}
	return withEchoCommand("party_join", func(ctx context.Context, actor string, p partyJoinParams) (partyEntryResult, error) {
		detail, err := service.JoinParty(ctx, p.PartyID, actor, p.Password)
		return partyEntryResult{detail, commandEcho{target: detail.Party.Name}}, err
	}, partyLobbyRejection)
}

func partyLeaveCommand(service PartyService) Option {
	if service == nil {
		return withEchoCommand[partyLeaveParams, leaveResponse]("party_leave", nil, nil)
	}
	return withEchoCommand("party_leave", func(ctx context.Context, actor string, p partyLeaveParams) (leaveResponse, error) {
		res, err := service.LeaveParty(ctx, p.PartyID, actor)
		if err != nil {
			return leaveResponse{}, err
		}
		resp := leaveResponse{Message: escapeMessage, commandEcho: leaveEcho(p.PartyID, res.PartyName, res.NewLeader)}
		if res.PartyName != "" {
			resp.partyID = p.PartyID
		}
		if d := res.Delivery; d != nil {
			resp.DeliveryNotice = deliveryNoticeText(d.ItemName, d.Paid)
		}
		return resp, nil
	}, partyLobbyRejection)
}

// Battle-end delivery notices from _battle.cgi:1367,1372.
func deliveryNoticeText(itemName string, paid bool) string {
	if itemName == "" {
		return ""
	}
	if paid {
		return "酒場から注文の" + itemName + "が到着しました。"
	}
	return "酒場から" + itemName + "が到着しましたが、所持金が足りず受け取れませんでした。"
}

func partyKickCommand(service PartyService) Option {
	if service == nil {
		return withActionCommand[partyKickParams]("party_kick", nil, nil)
	}
	return func(h *Handler) {
		withActionCommand("party_kick", func(ctx context.Context, actor string, p partyKickParams) (any, error) {
			res, err := service.KickMember(ctx, p.PartyID, actor, p.TargetCharacterID)
			if err != nil {
				return nil, err
			}
			h.appendKickPlaceLog(ctx, questLobbyPlace, res.PartyName, res.LeaderName, p.TargetCharacterID)
			out := kickEcho(res.TargetName)
			out.partyID = p.PartyID
			return out, nil
		}, partyKickRejection)(h)
	}
}

// Room kick messages shared by party, PvP and GvG handlers.
const (
	kickSelfMessage      = "自分自身を部屋から外すことはできません。"
	kickNotLeaderMessage = "メンバーを外せるのはリーダーだけです。"
	kickStartedMessage   = "進行中のため、メンバーを外せません。"
)

type kickResult struct {
	Message string `json:"message"`
	commandEcho
}

func kickOutcome(targetName string) string {
	return targetName + "を部屋から外しました。"
}

// kickEcho logs the leader's kick echo in the room.
func kickEcho(targetName string) kickResult {
	message := kickOutcome(targetName)
	return kickResult{Message: message, commandEcho: commandEcho{target: targetName, outcome: message}}
}

func partyKickRejection(err error) (int, ErrorDetail) {
	status, detail := partyLobbyRejection(err)
	switch detail.Code {
	case "PARTY_NOT_LEADER":
		detail.Message = kickNotLeaderMessage
	case "PARTY_NOT_RECRUITING":
		detail.Message = kickStartedMessage
	}
	return status, detail
}

func partyLobbyRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, party.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "PARTY_NOT_FOUND", Message: "参加先のクエストはすでに解散しています。一覧を読み直してください。"}
	case errors.Is(err, party.ErrCharacterNotInParty):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PARTY_NOT_MEMBER", Message: "Character is not in this party."}
	case errors.Is(err, party.ErrNotPartyLeader):
		return http.StatusForbidden, ErrorDetail{Code: "PARTY_NOT_LEADER", Message: "この操作を行えるのはパーティーリーダーだけです"}
	case errors.Is(err, party.ErrCannotKickSelf):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PARTY_CANNOT_KICK_SELF", Message: kickSelfMessage}
	case errors.Is(err, runhost.ErrBusy), errors.Is(err, party.ErrPartyNotRecruiting):
		return http.StatusConflict, ErrorDetail{Code: "PARTY_NOT_RECRUITING", Message: "すでに進行中のため、途中からは参加できません。"}
	case errors.Is(err, party.ErrPartyFull):
		return http.StatusConflict, ErrorDetail{Code: "PARTY_FULL", Message: "満員のため参加できません。"}
	case errors.Is(err, party.ErrInvalidPassword):
		return http.StatusForbidden, ErrorDetail{Code: "PARTY_PASSWORD_MISMATCH", Message: "合言葉が一致しないため、参加できません。入力を確認してください。"}
	case errors.Is(err, party.ErrAlreadyInParty), errors.Is(err, party.ErrMemberBusy):
		return http.StatusConflict, ErrorDetail{Code: "PARTY_ACTOR_BUSY", Message: "Character is already in a party or another activity."}
	case errors.Is(err, party.ErrCharacterUnconscious):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PARTY_UNCONSCIOUS", Message: "HPが尽きています。自宅に戻って休んでからやり直してください。"}
	case errors.Is(err, party.ErrCharacterExhausted):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PARTY_EXHAUSTED", Message: "疲労がたまっているため出発できません。自宅で休んでからやり直してください。"}
	case errors.Is(err, party.ErrNeedJoinNotMet):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PARTY_JOIN_CONDITION", Message: "このクエストの参加条件に合っていません。"}
	case errors.Is(err, party.ErrInvalidPartyName), errors.Is(err, party.ErrInvalidMaxMembers), errors.Is(err, party.ErrInvalidSpeed), errors.Is(err, party.ErrStageNotFound), errors.Is(err, runhost.ErrPasswordTooLong):
		return http.StatusBadRequest, ErrorDetail{Code: "INVALID_ACTION_PARAMS", Message: "Invalid action parameters."}
	case errors.Is(err, challenge.ErrPendingLevelUp):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PARTY_LEVEL_UP_STOCKED", Message: "未処理のレベルアップが残っているため参加できません。先にレベルアップを済ませてください。"}
	case errors.Is(err, challenge.ErrLevelTooHigh):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PARTY_LEVEL_LIMIT", Message: "挑戦できるのはレベル99以下のキャラクターまでです。"}
	case errors.Is(err, challenge.ErrNeedOverLvNotMet):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PARTY_LEVEL_LIMIT", Message: "挑戦するにはレベル100以上が必要です。"}
	case errors.Is(err, adventure.ErrStageNotAvailable), errors.Is(err, adventure.ErrJobLevelRequirementNotMet), errors.Is(err, challenge.ErrJobLevelTooLow):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PARTY_STAGE_UNAVAILABLE", Message: "この行き先は選べません"}
	case errors.Is(err, timer.ErrOnceQuotaUsed):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PARTY_DAILY_ONCE_USED", Message: onceQuotaUsedMessage}
	default:
		return 0, ErrorDetail{}
	}
}
