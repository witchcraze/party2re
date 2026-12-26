package http

import (
	"errors"
	"net/http"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/rescue"
)

type adminPlayerResponse struct {
	ID          string     `json:"id"`
	Username    string     `json:"username"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	LastSavedAt *time.Time `json:"last_saved_at"`
	LastIP      string     `json:"last_ip"`
	BannedAt    *time.Time `json:"banned_at,omitempty"`
	IsBanned    bool       `json:"is_banned"`
}

type adminPlayersListResponse struct {
	Players []adminPlayerResponse `json:"players"`
	Total   int                   `json:"total"`
}

type adminBanPlayerResponse struct {
	Message  string `json:"message"`
	PlayerID string `json:"player_id"`
}

type adminUnstuckCharacterResponse struct {
	Message     string `json:"message"`
	CharacterID string `json:"character_id"`
}

func (h *Handler) handleAdminListPlayers(w http.ResponseWriter, r *http.Request) {
	if !h.authenticateAdmin(w, r) {
		return
	}

	sort := r.URL.Query().Get("sort")
	players, err := h.players.ListPlayers(r.Context(), sort)
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}

	res := adminPlayersListResponse{
		Players: make([]adminPlayerResponse, 0, len(players)),
		Total:   len(players),
	}
	for _, p := range players {
		res.Players = append(res.Players, adminPlayerResponse{
			ID:          p.ID,
			Username:    p.Username,
			CreatedAt:   p.CreatedAt,
			UpdatedAt:   p.UpdatedAt,
			LastSavedAt: p.LastSavedAt,
			LastIP:      p.LastIP,
			BannedAt:    p.BannedAt,
			IsBanned:    p.IsBanned(),
		})
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleAdminBanPlayer(w http.ResponseWriter, r *http.Request) {
	if !h.authenticateAdmin(w, r) {
		return
	}

	playerID := strings.TrimSpace(r.PathValue("id"))
	if playerID == "" {
		writeAppError(w, http.StatusBadRequest, "PLAYER_ID_REQUIRED", "Player ID is required.")
		return
	}

	if err := h.players.BanPlayer(r.Context(), playerID); err != nil {
		if errors.Is(err, coreplayer.ErrInvalidPlayer) || errors.Is(err, coreplayer.ErrPlayerNotFound) {
			writeAppError(w, http.StatusNotFound, "PLAYER_NOT_FOUND", "Player not found.")
			return
		}
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, adminBanPlayerResponse{
		Message:  "player banned successfully",
		PlayerID: playerID,
	})
}

func (h *Handler) handleAdminUnstuckCharacter(w http.ResponseWriter, r *http.Request) {
	if !h.authenticateAdmin(w, r) {
		return
	}

	characterID := strings.TrimSpace(r.PathValue("id"))
	if characterID == "" {
		writeAppError(w, http.StatusBadRequest, "CHARACTER_ID_REQUIRED", "Character ID is required.")
		return
	}

	if err := h.rescues.Unstuck(r.Context(), characterID); err != nil {
		if errors.Is(err, rescue.ErrInvalidCharacterID) {
			writeAppError(w, http.StatusBadRequest, "INVALID_CHARACTER_ID", "Invalid character ID.")
			return
		}
		if errors.Is(err, rescue.ErrActivityRemaining) {
			writeAppError(w, http.StatusConflict, "CHARACTER_ACTIVITY_REMAINING", "Character still has unrecovered feature activity.")
			return
		}
		if errors.Is(err, corecharacter.ErrNotFound) {
			writeAppError(w, http.StatusNotFound, "CHARACTER_NOT_FOUND", "Character not found.")
			return
		}
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, adminUnstuckCharacterResponse{
		Message:     "character unstuck successfully",
		CharacterID: characterID,
	})
}
