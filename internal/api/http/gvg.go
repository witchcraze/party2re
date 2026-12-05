package http

import (
	"context"
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/gvg"
)

// GvGService defines Guild Battle operations exposed over HTTP.
type GvGService interface {
	CreateRoom(ctx context.Context, creatorCharID string, req gvg.CreateRoomRequest) (gvg.RoomDetail, error)
	GetRoom(ctx context.Context, roomID string) (gvg.RoomDetail, error)
	ListRooms(ctx context.Context) ([]gvg.RoomSummary, error)
	JoinRoom(ctx context.Context, charID string, roomID string, password string) (gvg.RoomDetail, error)
	LeaveRoom(ctx context.Context, charID string, roomID string) (gvg.LeaveResult, error)
	KickMember(ctx context.Context, roomID, leaderID, targetID string) (gvg.KickResult, error)
	GetStanding(ctx context.Context, guildID string) (gvg.GvGStanding, error)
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

// -------------------------------------------------------------------
// Request & Response Types
// -------------------------------------------------------------------

type gvgRoomsResponse struct {
	Rooms []gvg.RoomSummary `json:"rooms"`
}

// -------------------------------------------------------------------
// GvG Room HTTP Handlers
// -------------------------------------------------------------------

func (h *Handler) handleListGvGRooms(w http.ResponseWriter, r *http.Request) {
	if h.gvg == nil {
		writeError(w, http.StatusNotImplemented, errors.New("gvg service not configured"))
		return
	}

	rooms, err := h.gvg.ListRooms(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if rooms == nil {
		rooms = []gvg.RoomSummary{}
	}

	writeJSON(w, http.StatusOK, gvgRoomsResponse{Rooms: rooms})
}

func (h *Handler) handleGetGvGRoom(w http.ResponseWriter, r *http.Request) {
	if h.gvg == nil {
		writeError(w, http.StatusNotImplemented, errors.New("gvg service not configured"))
		return
	}

	roomID := r.PathValue("room_id")
	if roomID == "" {
		writeError(w, http.StatusBadRequest, errors.New("room_id is required"))
		return
	}

	room, err := h.gvg.GetRoom(r.Context(), roomID)
	if err != nil {
		if errors.Is(err, gvg.ErrRoomNotFound) {
			writeError(w, http.StatusNotFound, err)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, room)
}

func (h *Handler) handleGetGvGStanding(w http.ResponseWriter, r *http.Request) {
	if h.gvg == nil {
		writeError(w, http.StatusNotImplemented, errors.New("gvg service not configured"))
		return
	}

	guildID := r.PathValue("guild_id")
	if guildID == "" {
		writeError(w, http.StatusBadRequest, errors.New("guild_id is required"))
		return
	}

	standing, err := h.gvg.GetStanding(r.Context(), guildID)
	if err != nil {
		if errors.Is(err, gvg.ErrGuildNotFound) {
			writeError(w, http.StatusNotFound, err)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, standing)
}
