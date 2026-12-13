package http

import (
	"context"

	"github.com/witchcraze/party2re/internal/gvg"
)

// GvGService defines Guild Battle operations exposed over HTTP.
type GvGService interface {
	CreateRoom(ctx context.Context, creatorCharID string, req gvg.CreateRoomRequest) (gvg.RoomDetail, error)
	ListRooms(ctx context.Context) ([]gvg.RoomSummary, error)
	JoinRoom(ctx context.Context, charID string, roomID string, password string) (gvg.RoomDetail, error)
	LeaveRoom(ctx context.Context, charID string, roomID string) (gvg.LeaveResult, error)
	KickMember(ctx context.Context, roomID, leaderID, targetID string) (gvg.KickResult, error)
	ReplayKick(ctx context.Context, roomID, leaderID, targetID string) (*gvg.KickResult, error)
	RenewRoom(ctx context.Context, roomID, characterID string, publish func(context.Context) error) error
}

// WithGvG configures the gvg service for the Handler.
func WithGvG(g GvGService) Option {
	return func(h *Handler) {
		h.gvg = g
		gvgLeaveCommand(g)(h)
		gvgKickCommand(g)(h)
		gvgCreateCommand(g)(h)
		gvgJoinCommand(g)(h)
	}
}
