package http

import (
	"context"

	"github.com/witchcraze/party2re/internal/pvp"
)

// PvPService defines Colosseum operations exposed over HTTP.
type PvPService interface {
	CreateRoom(ctx context.Context, leaderID string, req pvp.CreateRoomRequest) (pvp.RoomDetail, error)
	ListRooms(ctx context.Context) ([]pvp.RoomSummary, error)
	JoinRoom(ctx context.Context, characterID string, roomID string, password string) (pvp.RoomDetail, error)
	LeaveRoom(ctx context.Context, characterID string, roomID string) (pvp.LeaveResult, error)
	KickMember(ctx context.Context, roomID string, leaderID string, targetID string) (pvp.KickResult, error)
	SelectTeam(ctx context.Context, characterID string, roomID string, teamColor string) (pvp.RoomDetail, error)
	RenewRoom(ctx context.Context, roomID, characterID string, publish func(context.Context) error) error
}

// WithPvP configures the pvp service for the Handler.
func WithPvP(p PvPService) Option {
	return func(h *Handler) {
		h.pvp = p
		pvpLeaveCommand(p)(h)
		pvpKickCommand(p)(h)
		pvpCreateCommand(p)(h)
		pvpJoinCommand(p)(h)
		pvpTeamCommand(p)(h)
	}
}
