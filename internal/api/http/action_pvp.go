package http

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
)

// MatchRunService is a PvP or GvG first かいし: the lobby's handoff to the run host.
type MatchRunService interface {
	QuestRunLister
	EnterParty(ctx context.Context, player, actor, roomID string) (runhost.Receipt, error)
	ReplayParty(ctx context.Context, player, actor, roomID string) (*runhost.Receipt, error)
}

// WithPvPRuns connects pvp_start; later rounds use the run commands.
func WithPvPRuns(runs MatchRunService) Option {
	return func(h *Handler) {
		h.pvpRuns = runs
		registerRunCommand(h, "pvp_start", func(ctx context.Context, player, actor string, p pvpLeaveParams) (any, error) {
			receipt, err := runs.EnterParty(ctx, player, actor, p.RoomID)
			return toRunReceipt(receipt), err
		}, partyStartReplay(runs, "room_id"))
	}
}

// pvpRunRejection maps かいし and handoff rejections to the legacy messages
// (vs_player.cgi:75–103, 160).
func pvpRunRejection(err error) (int, ErrorDetail) {
	unprocessable := func(code, message string) (int, ErrorDetail) {
		return http.StatusUnprocessableEntity, ErrorDetail{Code: code, Message: message}
	}
	var unset pvp.UnsetColorsError
	var limit pvp.RoundLimitError
	switch {
	case errors.As(err, &unset):
		return unprocessable("PVP_TEAMS_NOT_CONFIGURED", "Team not chosen yet: "+strings.Join(unset.Names, ", ")+".")
	case errors.As(err, &limit):
		return unprocessable("PVP_ROUND_LIMIT", strconv.Itoa(limit.Round)+" rounds passed without a winner. Use Flee to leave the room.")
	case errors.Is(err, pvp.ErrNeedAtLeastTwoTeams):
		return unprocessable("PVP_NO_OPPONENT", "There is no opposing party.")
	case errors.Is(err, pvp.ErrNotRoomLeader):
		return http.StatusForbidden, ErrorDetail{Code: "PVP_NOT_LEADER", Message: "Only the room leader can start the battle."}
	case errors.Is(err, pvp.ErrMatchFinished):
		return unprocessable("PVP_MATCH_FINISHED", "The arena battle has ended. Use Flee to leave the room.")
	case errors.Is(err, pvp.ErrNotDecided):
		return unprocessable("PVP_NOT_DECIDED", "The arena battle has not been decided yet.")
	case errors.Is(err, pvp.ErrMatchAlreadyStarted):
		return unprocessable("PVP_MATCH_ALREADY_STARTED", "The arena battle has already started.")
	case errors.Is(err, pvp.ErrRoomInactive):
		return http.StatusConflict, ErrorDetail{Code: "PVP_ROOM_INACTIVE", Message: "PvP room expired due to inactivity."}
	}
	return pvpLeaveRejection(err)
}

type pvpLeaveParams struct {
	RoomID string `json:"room_id"`
}

type pvpKickParams struct {
	RoomID            string `json:"room_id"`
	TargetCharacterID string `json:"target_character_id"`
}

func pvpLeaveCommand(service PvPService) Option {
	return withEchoCommand("pvp_leave", func(ctx context.Context, actor string, p pvpLeaveParams) (leaveResponse, error) {
		res, err := service.LeaveRoom(ctx, actor, p.RoomID)
		if err != nil {
			return leaveResponse{}, err
		}
		resp := leaveResponse{Message: escapeMessage, commandEcho: leaveEcho(p.RoomID, res.RoomName, res.NewLeader)}
		if res.RefundedBet > 0 {
			// Pre-start refund notice from _battle.cgi:1230-1234.
			resp.Message += "\n賭け金" + strconv.Itoa(res.RefundedBet) + " Gを返却しました。"
		}
		if d := res.Delivery; d != nil {
			resp.DeliveryNotice = deliveryNoticeText(d.ItemName, d.Paid)
		}
		return resp, nil
	}, pvpLeaveRejection)
}

func pvpKickCommand(service PvPService) Option {
	return withActionCommand("pvp_kick", func(ctx context.Context, actor string, p pvpKickParams) (any, error) {
		res, err := service.KickMember(ctx, p.RoomID, actor, p.TargetCharacterID)
		return newKickResult(res.TargetName), err
	}, pvpKickRejection)
}

func pvpLeaveRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, pvp.ErrRoomNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "PVP_ROOM_NOT_FOUND", Message: "PvP room not found."}
	case errors.Is(err, pvp.ErrCharacterNotInRoom):
		return http.StatusForbidden, ErrorDetail{Code: "PVP_NOT_IN_ROOM", Message: "Character is not in this PvP room."}
	case errors.Is(err, pvp.ErrTransitionConflict):
		return http.StatusConflict, ErrorDetail{Code: "PVP_TRANSITION_CONFLICT", Message: "PvP room changed; refresh before retrying."}
	default:
		return 0, ErrorDetail{}
	}
}

func pvpKickRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, pvp.ErrRoomNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "PVP_ROOM_NOT_FOUND", Message: "PvP room not found."}
	case errors.Is(err, pvp.ErrNotRoomLeader):
		return http.StatusForbidden, ErrorDetail{Code: "PVP_NOT_LEADER", Message: kickNotLeaderMessage}
	case errors.Is(err, pvp.ErrCannotKickSelf):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PVP_CANNOT_KICK_SELF", Message: kickSelfMessage}
	case errors.Is(err, pvp.ErrCharacterNotInRoom):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PVP_NOT_IN_ROOM", Message: "Character is not in this PvP room."}
	case errors.Is(err, pvp.ErrMatchAlreadyStarted):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "PVP_MATCH_ALREADY_STARTED", Message: kickStartedMessage}
	case errors.Is(err, pvp.ErrRoomInactive):
		return http.StatusConflict, ErrorDetail{Code: "PVP_ROOM_INACTIVE", Message: "PvP room expired due to inactivity."}
	case errors.Is(err, pvp.ErrTransitionConflict):
		return http.StatusConflict, ErrorDetail{Code: "PVP_TRANSITION_CONFLICT", Message: "PvP room changed; refresh before retrying."}
	default:
		return 0, ErrorDetail{}
	}
}

// ＠とうぎじょう form fields (quest.cgi:432–448).
type pvpCreateParams struct {
	Name            string `json:"name"`
	Password        string `json:"password"`
	Speed           int    `json:"speed"`
	Stage           int    `json:"stage"`
	MaxMembers      int    `json:"max_members"`
	TargetWins      int    `json:"target_wins"`
	Bet             int    `json:"bet"`
	NeedJoin        string `json:"need_join"`
	AllowSpectators *bool  `json:"allow_spectators"`
}

type pvpJoinParams struct {
	RoomID   string `json:"room_id"`
	Password string `json:"password"`
}

type pvpTeamParams struct {
	RoomID    string `json:"room_id"`
	TeamColor string `json:"team_color"`
}

type matchMemberResult struct {
	RoomID        string    `json:"room_id"`
	CharacterID   string    `json:"character_id"`
	CharacterName string    `json:"character_name"`
	JobID         string    `json:"job_id"`
	Level         int       `json:"level"`
	IsLeader      bool      `json:"is_leader"`
	JoinedAt      time.Time `json:"joined_at"`
}

type pvpMemberResult struct {
	matchMemberResult
	TeamColor  string `json:"team_color"`
	ReadyState bool   `json:"ready_state"`
}

type pvpRoomView struct {
	Room    pvp.ColosseumRoom `json:"room"`
	Members []pvpMemberResult `json:"members"`
}

type pvpRoomResult struct {
	pvpRoomView
	commandEcho
}

func newPvPRoomView(detail pvp.RoomDetail) pvpRoomView {
	result := pvpRoomView{Room: detail.Room}
	if detail.Members != nil {
		result.Members = make([]pvpMemberResult, 0, len(detail.Members))
	}
	for _, m := range detail.Members {
		result.Members = append(result.Members, pvpMemberResult{
			matchMemberResult: matchMemberResult{RoomID: m.RoomID, CharacterID: m.CharacterID, CharacterName: m.CharacterName,
				JobID: m.JobID, Level: m.Level, IsLeader: m.IsLeader, JoinedAt: m.JoinedAt},
			TeamColor: m.TeamColor, ReadyState: m.ReadyState,
		})
	}
	return result
}

func pvpCreateCommand(service PvPService) Option {
	return func(h *Handler) {
		withEchoCommand("pvp_create", func(ctx context.Context, actor string, p pvpCreateParams) (pvpRoomResult, error) {
			detail, err := service.CreateRoom(ctx, actor, pvp.CreateRoomRequest{
				Name: p.Name, Password: p.Password, Speed: p.Speed, Stage: p.Stage, MaxMembers: p.MaxMembers, TargetWins: p.TargetWins, Bet: p.Bet, NeedJoin: p.NeedJoin, AllowSpectators: allowsVisitors(p.AllowSpectators),
			})
			if err != nil {
				return pvpRoomResult{}, err
			}
			r := detail.Room
			place := "＠対戦場所>" + h.matchStageName(r.Stage) + "＠賭け金>" + strconv.Itoa(r.Bet) + " G"
			return pvpRoomResult{newPvPRoomView(detail), questCreationEcho(r.Name, place, r.MaxMembers, r.Speed, r.PasswordHash != "", "あいことば")}, nil
		}, func(err error) (int, ErrorDetail) {
			// Creation words the funds check without a room name (quest.cgi:488).
			if errors.Is(err, pvp.ErrInsufficientBetFunds) {
				return http.StatusUnprocessableEntity, ErrorDetail{Code: "PVP_INSUFFICIENT_BET", Message: "You do not have enough gold for the bet."}
			}
			return pvpEntryRejection(err)
		})(h)
	}
}

func pvpJoinCommand(service PvPService) Option {
	return withActionCommand("pvp_join", func(ctx context.Context, actor string, p pvpJoinParams) (any, error) {
		detail, err := service.JoinRoom(ctx, actor, p.RoomID, p.Password)
		if err != nil {
			return nil, err
		}
		view := newPvPRoomView(detail)
		if detail.JoinBetPaid == 0 {
			return view, nil
		}
		echo := commandEcho{target: detail.Room.Name, outcome: "賭け金の" + strconv.Itoa(detail.JoinBetPaid) + " Gを納めました。"}
		return pvpRoomResult{view, echo}, nil
	}, pvpEntryRejection)
}

func pvpTeamCommand(service PvPService) Option {
	return withActionCommand("pvp_team", func(ctx context.Context, actor string, p pvpTeamParams) (any, error) {
		detail, err := service.SelectTeam(ctx, actor, p.RoomID, p.TeamColor)
		if err != nil {
			return nil, err
		}
		// ＠ぱーてぃー>name logs the team choice (vs_player.cgi:57–61).
		name := pvp.TeamColorName(p.TeamColor)
		return pvpRoomResult{newPvPRoomView(detail), commandEcho{target: name, outcome: name + "パーティーに加わりました。"}}, nil
	}, func(err error) (int, ErrorDetail) {
		switch {
		case errors.Is(err, pvp.ErrInvalidTeamColor):
			return http.StatusBadRequest, ErrorDetail{Code: "INVALID_ACTION_PARAMS", Message: "Invalid action parameters."}
		case errors.Is(err, pvp.ErrMatchAlreadyStarted):
			// vs_player.cgi:52
			return http.StatusUnprocessableEntity, ErrorDetail{Code: "PVP_MATCH_ALREADY_STARTED", Message: "Cannot change teams after the arena battle has started."}
		case errors.Is(err, pvp.ErrRoomInactive):
			return http.StatusConflict, ErrorDetail{Code: "PVP_ROOM_INACTIVE", Message: "PvP room expired due to inactivity."}
		}
		return pvpLeaveRejection(err)
	})
}

// pvpEntryRejection maps create and join rejections
// (quest.cgi:474–566,928–1015).
func pvpEntryRejection(err error) (int, ErrorDetail) {
	unprocessable := func(code, message string) (int, ErrorDetail) {
		return http.StatusUnprocessableEntity, ErrorDetail{Code: code, Message: message}
	}
	switch {
	case errors.Is(err, pvp.ErrRoomNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "PVP_ROOM_NOT_FOUND", Message: "That arena room has already disbanded. Reload the list."}
	case errors.Is(err, pvp.ErrInvalidPassword):
		return http.StatusForbidden, ErrorDetail{Code: "PVP_PASSWORD_MISMATCH", Message: "The room password is incorrect."}
	case errors.Is(err, pvp.ErrRoomNotRecruiting), errors.Is(err, pvp.ErrMatchAlreadyStarted):
		return http.StatusConflict, ErrorDetail{Code: "PVP_NOT_RECRUITING", Message: "You cannot join an arena battle already in progress."}
	case errors.Is(err, pvp.ErrRoomFull):
		return http.StatusConflict, ErrorDetail{Code: "PVP_ROOM_FULL", Message: "The arena room is full."}
	case errors.Is(err, pvp.ErrRoomInactive):
		return http.StatusConflict, ErrorDetail{Code: "PVP_ROOM_INACTIVE", Message: "PvP room expired due to inactivity."}
	case errors.Is(err, pvp.ErrAlreadyInRoom):
		return http.StatusConflict, ErrorDetail{Code: "PVP_ACTOR_BUSY", Message: "Character is already in a room or another activity."}
	case errors.Is(err, pvp.ErrTransitionConflict):
		return http.StatusConflict, ErrorDetail{Code: "PVP_TRANSITION_CONFLICT", Message: "PvP room changed; refresh before retrying."}
	case errors.Is(err, runhost.ErrNameTaken):
		return questNameTakenRejection()
	case errors.Is(err, pvp.ErrInsufficientBetFunds):
		return unprocessable("PVP_INSUFFICIENT_BET", "You do not have enough gold for this arena's bet.")
	case errors.Is(err, pvp.ErrCharacterUnconscious):
		return unprocessable("PVP_UNCONSCIOUS", "Your HP is depleted. Rest at Home and try again.")
	case errors.Is(err, pvp.ErrCharacterExhausted):
		return unprocessable("PVP_EXHAUSTED", "You are too exhausted to set out. Rest at Home and try again.")
	case errors.Is(err, pvp.ErrCharacterSleeping):
		return unprocessable("PVP_ACTOR_SLEEPING", "Character is sleeping.")
	case errors.Is(err, pvp.ErrNeedJoinNotMet):
		return unprocessable("PVP_JOIN_CONDITION", "You do not meet the join condition.")
	case errors.Is(err, pvp.ErrInvalidBet):
		return unprocessable("PVP_INVALID_BET", "Bet must be at least "+strconv.Itoa(pvp.MinBet)+" G.")
	case errors.Is(err, pvp.ErrInvalidMaxMembers):
		return unprocessable("PVP_INVALID_MEMBERS", "Invalid number of participants.")
	case errors.Is(err, pvp.ErrInvalidTargetWins):
		return unprocessable("PVP_INVALID_TARGET_WINS", "Invalid target win count.")
	case errors.Is(err, pvp.ErrInvalidStage):
		return unprocessable("PVP_INVALID_STAGE", "Invalid arena.")
	case errors.Is(err, pvp.ErrInvalidSpeed), errors.Is(err, pvp.ErrInvalidRoomName), errors.Is(err, coreplayer.ErrPasswordTooLong):
		return http.StatusBadRequest, ErrorDetail{Code: "INVALID_ACTION_PARAMS", Message: "Invalid action parameters."}
	default:
		return 0, ErrorDetail{}
	}
}
