package http

import (
	"context"
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/placelog"
)

type gvgLeaveParams struct {
	RoomID string `json:"room_id"`
}

func gvgLeaveCommand(service GvGService) Option {
	if service == nil {
		return withActionCommand[gvgLeaveParams]("gvg_leave", nil, nil)
	}
	return withActionCommand("gvg_leave", func(ctx context.Context, actor string, p gvgLeaveParams) (any, error) {
		res, err := service.LeaveRoom(ctx, actor, p.RoomID)
		if err != nil {
			return nil, err
		}
		resp := leaveResponse{Message: escapeMessage}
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
	if service == nil {
		return withActionCommand[gvgKickParams]("gvg_kick", nil, nil)
	}
	return func(h *Handler) {
		withActionCommand("gvg_kick", func(ctx context.Context, actor string, p gvgKickParams) (any, error) {
			res, err := service.KickMember(ctx, p.RoomID, actor, p.TargetCharacterID)
			if err != nil {
				return nil, err
			}
			h.appendKickPlaceLog(ctx, placelog.Place{Kind: placelog.KindFacility, ID: "quest"}, res.RoomName, res.LeaderName, p.TargetCharacterID)
			return pvpMessageResponse{Message: kickMessage(res.TargetName)}, nil
		}, gvgKickRejection)(h)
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
