package http

import (
	"context"
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/pvp"
)

// PvPService defines Colosseum operations exposed over HTTP.
type PvPService interface {
	CreateRoom(ctx context.Context, leaderID string, req pvp.CreateRoomRequest) (pvp.RoomDetail, error)
	GetRoom(ctx context.Context, roomID string) (pvp.RoomDetail, error)
	ListRooms(ctx context.Context) ([]pvp.RoomSummary, error)
	JoinRoom(ctx context.Context, characterID string, roomID string, password string) (pvp.RoomDetail, error)
	LeaveRoom(ctx context.Context, characterID string, roomID string) (pvp.LeaveResult, error)
	KickMember(ctx context.Context, roomID string, leaderID string, targetID string) (pvp.KickResult, error)
	SelectTeam(ctx context.Context, characterID string, roomID string, teamColor string) (pvp.RoomDetail, error)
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

// -------------------------------------------------------------------
// Request & Response Types
// -------------------------------------------------------------------

type pvpRoomsResponse struct {
	Rooms []pvp.RoomSummary `json:"rooms"`
}

type pvpMessageResponse struct {
	Message string `json:"message"`
}

// -------------------------------------------------------------------
// Colosseum Room HTTP Handlers
// -------------------------------------------------------------------

func (h *Handler) handleListPvPRooms(w http.ResponseWriter, r *http.Request) {
	if h.pvp == nil {
		writeError(w, http.StatusNotImplemented, errors.New("pvp service not configured"))
		return
	}

	rooms, err := h.pvp.ListRooms(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if rooms == nil {
		rooms = []pvp.RoomSummary{}
	}

	writeJSON(w, http.StatusOK, pvpRoomsResponse{
		Rooms: rooms,
	})
}

func (h *Handler) handleGetPvPRoom(w http.ResponseWriter, r *http.Request) {
	if h.pvp == nil {
		writeError(w, http.StatusNotImplemented, errors.New("pvp service not configured"))
		return
	}

	roomID := r.PathValue("room_id")
	if roomID == "" {
		writeError(w, http.StatusBadRequest, errors.New("room_id is required"))
		return
	}

	room, err := h.pvp.GetRoom(r.Context(), roomID)
	if err != nil {
		if errors.Is(err, pvp.ErrRoomNotFound) {
			writeError(w, http.StatusNotFound, err)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, room)
}
