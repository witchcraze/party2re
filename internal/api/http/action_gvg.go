package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/runhost"
)

// WithGvGRuns connects gvg_start, the first かいし; later rounds use the run commands.
func WithGvGRuns(runs MatchRunService) Option {
	return func(h *Handler) {
		h.gvgRuns = runs
		registerRunCommand(h, "gvg_start", func(ctx context.Context, player, actor string, p gvgLeaveParams) (any, error) {
			receipt, err := runs.EnterParty(ctx, player, actor, p.RoomID)
			return toRunReceipt(receipt), err
		}, partyStartReplay(runs, "room_id"))
	}
}

// gvgRunRejection maps かいし and handoff rejections to the legacy messages
// (vs_guild.cgi:44–69,131).
func gvgRunRejection(err error) (int, ErrorDetail) {
	unprocessable := func(code, message string) (int, ErrorDetail) {
		return http.StatusUnprocessableEntity, ErrorDetail{Code: code, Message: message}
	}
	var limit gvg.RoundLimitError
	switch {
	case errors.As(err, &limit):
		return unprocessable("GVG_ROUND_LIMIT", strconv.Itoa(limit.Round)+" rounds passed without a winner. Use Flee to leave the room.")
	case errors.Is(err, gvg.ErrNeedAtLeastTwoGuilds):
		return unprocessable("GVG_NO_OPPONENT", "There is no opposing guild.")
	case errors.Is(err, gvg.ErrNotRoomLeader):
		return http.StatusForbidden, ErrorDetail{Code: "GVG_NOT_LEADER", Message: "Only the room leader can start the battle."}
	case errors.Is(err, gvg.ErrMatchFinished):
		return unprocessable("GVG_MATCH_FINISHED", "The guild battle has ended. Use Flee to leave the room.")
	case errors.Is(err, gvg.ErrNotDecided):
		return unprocessable("GVG_NOT_DECIDED", "The guild battle has not been decided yet.")
	case errors.Is(err, gvg.ErrMatchAlreadyStarted):
		return unprocessable("GVG_MATCH_ALREADY_STARTED", "The guild battle has already started.")
	}
	return gvgLeaveRejection(err)
}

type gvgLeaveParams struct {
	RoomID string `json:"room_id"`
}

func gvgLeaveCommand(service GvGService) Option {
	return withEchoCommand("gvg_leave", func(ctx context.Context, actor string, p gvgLeaveParams) (leaveResponse, error) {
		res, err := service.LeaveRoom(ctx, actor, p.RoomID)
		if err != nil {
			return leaveResponse{}, err
		}
		resp := leaveResponse{Message: escapeMessage, commandEcho: leaveEcho(strings.TrimSpace(p.RoomID), res.RoomName, res.NewLeader)}
		if d := res.Delivery; d != nil {
			resp.DeliveryNotice = deliveryNoticeText(d.ItemName, d.Paid)
		}
		return resp, nil
	}, gvgLeaveRejection)
}

type gvgKickParams struct {
	RoomID            string `json:"room_id"`
	TargetCharacterID string `json:"target_character_id"`
}

func gvgKickCommand(service GvGService) Option {
	const action = "gvg_kick"
	return func(h *Handler) {
		withActionCommand(action, func(ctx context.Context, actor string, p gvgKickParams) (any, error) {
			res, err := service.KickMember(ctx, p.RoomID, actor, p.TargetCharacterID)
			return newKickResult(res.TargetName), err
		}, gvgKickRejection)(h)

		command := h.actionCommands[action]
		command.replay = func(ctx context.Context, _, actor string, raw json.RawMessage) (any, error) {
			var p gvgKickParams
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, err
			}
			res, err := service.ReplayKick(ctx, p.RoomID, actor, p.TargetCharacterID)
			if err != nil || res == nil {
				return nil, err
			}
			return newKickResult(res.TargetName), nil
		}
		h.actionCommands[action] = command
	}
}

func gvgKickRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, gvg.ErrNotRoomLeader):
		return http.StatusForbidden, ErrorDetail{Code: "GVG_NOT_LEADER", Message: kickNotLeaderMessage}
	case errors.Is(err, gvg.ErrCannotKickSelf):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "GVG_CANNOT_KICK_SELF", Message: kickSelfMessage}
	case errors.Is(err, gvg.ErrMatchAlreadyStarted):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "GVG_MATCH_ALREADY_STARTED", Message: kickStartedMessage}
	case errors.Is(err, gvg.ErrCharacterNotInRoom):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "GVG_NOT_IN_ROOM", Message: "Character is not in this GvG room."}
	}
	return gvgLeaveRejection(err)
}

func gvgLeaveRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, gvg.ErrRoomNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "GVG_ROOM_NOT_FOUND", Message: "GvG room not found."}
	case errors.Is(err, gvg.ErrCharacterNotInRoom):
		return http.StatusForbidden, ErrorDetail{Code: "GVG_NOT_IN_ROOM", Message: "Character is not in this GvG room."}
	default:
		return 0, ErrorDetail{}
	}
}

// ＠ギルドバトル form fields (quest.cgi:451–467).
type gvgCreateParams struct {
	Name            string `json:"name"`
	Password        string `json:"password"`
	Speed           int    `json:"speed"`
	Stage           int    `json:"stage"`
	MaxMembers      int    `json:"max_members"`
	TargetWins      int    `json:"target_wins"`
	NeedJoin        string `json:"need_join"`
	AllowSpectators *bool  `json:"allow_spectators"`
}

type gvgJoinParams struct {
	RoomID   string `json:"room_id"`
	Password string `json:"password"`
}

type gvgMemberResult struct {
	matchMemberResult
	JoinID     string `json:"join_id,omitempty"`
	GuildID    string `json:"guild_id"`
	GuildName  string `json:"guild_name"`
	GuildColor string `json:"guild_color"`
}

type gvgRoomResult struct {
	Room    gvg.GvGRoom       `json:"room"`
	Members []gvgMemberResult `json:"members"`
	commandEcho
}

func newGvGRoomResult(detail gvg.RoomDetail, echo commandEcho) gvgRoomResult {
	result := gvgRoomResult{Room: detail.Room, commandEcho: echo}
	if detail.Members != nil {
		result.Members = make([]gvgMemberResult, 0, len(detail.Members))
	}
	for _, m := range detail.Members {
		result.Members = append(result.Members, gvgMemberResult{
			matchMemberResult: matchMemberResult{RoomID: m.RoomID, CharacterID: m.CharacterID, CharacterName: m.CharacterName,
				JobID: m.JobID, Level: m.Level, IsLeader: m.IsLeader, JoinedAt: m.JoinedAt},
			JoinID: m.JoinID, GuildID: m.GuildID, GuildName: m.GuildName, GuildColor: m.GuildColor,
		})
	}
	return result
}

func gvgCreateCommand(service GvGService) Option {
	return func(h *Handler) {
		withEchoCommand("gvg_create", func(ctx context.Context, actor string, p gvgCreateParams) (gvgRoomResult, error) {
			detail, err := service.CreateRoom(ctx, actor, gvg.CreateRoomRequest{
				Name: p.Name, Password: p.Password, Speed: p.Speed, Stage: p.Stage, MaxMembers: p.MaxMembers, TargetWins: p.TargetWins, NeedJoin: p.NeedJoin, AllowSpectators: allowsVisitors(p.AllowSpectators),
			})
			if err != nil {
				return gvgRoomResult{}, err
			}
			r := detail.Room
			place := "＠対戦場所>" + h.matchStageName(r.Stage)
			return newGvGRoomResult(detail, questCreationEcho(r.Name, place, r.MaxMembers, r.Speed, r.PasswordHash != "", "あいことば")), nil
		}, gvgEntryRejection)(h)
	}
}

func gvgJoinCommand(service GvGService) Option {
	return withEchoCommand("gvg_join", func(ctx context.Context, actor string, p gvgJoinParams) (gvgRoomResult, error) {
		detail, err := service.JoinRoom(ctx, actor, p.RoomID, p.Password)
		if err != nil {
			return gvgRoomResult{}, err
		}
		return newGvGRoomResult(detail, commandEcho{target: detail.Room.Name}), nil
	}, gvgEntryRejection)
}

// gvgEntryRejection words create and join rejections as check_create_quest,
// add_member and _check_guild_battle do (quest.cgi:474–566,928–1101).
func gvgEntryRejection(err error) (int, ErrorDetail) {
	unprocessable := func(code, message string) (int, ErrorDetail) {
		return http.StatusUnprocessableEntity, ErrorDetail{Code: code, Message: message}
	}
	switch {
	case errors.Is(err, gvg.ErrRoomNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "GVG_ROOM_NOT_FOUND", Message: "That guild battle room has already disbanded. Reload the list."}
	case errors.Is(err, gvg.ErrInvalidPassword):
		return http.StatusForbidden, ErrorDetail{Code: "GVG_PASSWORD_MISMATCH", Message: "The room password is incorrect."}
	case errors.Is(err, gvg.ErrRoomNotRecruiting), errors.Is(err, gvg.ErrMatchAlreadyStarted):
		return http.StatusConflict, ErrorDetail{Code: "GVG_NOT_RECRUITING", Message: "You cannot join a guild battle already in progress."}
	case errors.Is(err, gvg.ErrRoomFull):
		return http.StatusConflict, ErrorDetail{Code: "GVG_ROOM_FULL", Message: "The guild battle room is full."}
	case errors.Is(err, gvg.ErrAlreadyInRoom):
		return http.StatusConflict, ErrorDetail{Code: "GVG_ACTOR_BUSY", Message: "Character is already in a room or another activity."}
	case errors.Is(err, runhost.ErrNameTaken):
		return questNameTakenRejection()
	case errors.Is(err, gvg.ErrGuildMemberLimitExceeded):
		return http.StatusConflict, ErrorDetail{Code: "GVG_GUILD_LIMIT", Message: "At most 4 members from the same guild can join."}
	case errors.Is(err, gvg.ErrActorNotInGuild):
		return unprocessable("GVG_NOT_IN_GUILD", "You must belong to a guild to enter a guild battle.")
	case errors.Is(err, gvg.ErrFriendlyGuildCannotBattle):
		return unprocessable("GVG_FRIENDLY_GUILD", "Friendly guilds cannot enter guild battles.")
	case errors.Is(err, gvg.ErrCharacterUnconscious):
		return unprocessable("GVG_UNCONSCIOUS", "Your HP is depleted. Rest at Home and try again.")
	case errors.Is(err, gvg.ErrCharacterExhausted):
		return unprocessable("GVG_EXHAUSTED", "You are too exhausted to set out. Rest at Home and try again.")
	case errors.Is(err, gvg.ErrNeedJoinNotMet):
		return unprocessable("GVG_JOIN_CONDITION", "You do not meet the join condition.")
	case errors.Is(err, gvg.ErrInvalidMaxMembers):
		return unprocessable("GVG_INVALID_MEMBERS", "Invalid number of participants.")
	case errors.Is(err, gvg.ErrInvalidTargetWins):
		return unprocessable("GVG_INVALID_TARGET_WINS", "Invalid target win count.")
	case errors.Is(err, gvg.ErrInvalidStage):
		return unprocessable("GVG_INVALID_STAGE", "Invalid guild battle arena.")
	case errors.Is(err, gvg.ErrInvalidSpeed), errors.Is(err, gvg.ErrInvalidRoomName), errors.Is(err, coreplayer.ErrPasswordTooLong):
		return http.StatusBadRequest, ErrorDetail{Code: "INVALID_ACTION_PARAMS", Message: "Invalid action parameters."}
	default:
		return 0, ErrorDetail{}
	}
}
