package http

import (
	"context"
	"errors"
	"net/http"
	"time"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/runhost"
)

// AdminPlayerService defines administrative player management operations.
type AdminPlayerService interface {
	ListPlayers(ctx context.Context, sort string) ([]coreplayer.Player, error)
	BanPlayer(ctx context.Context, playerID string) error
}

// PlayerService defines the player account operations exposed over HTTP.
type PlayerService interface {
	AdminPlayerService
	Register(ctx context.Context, username, password string) (coreplayer.Player, error)
	Login(ctx context.Context, username, password string, clientIP ...string) (coreplayer.Session, error)
	Logout(ctx context.Context, sessionID string) error
	Authenticate(ctx context.Context, sessionID string) (coreplayer.Player, error)
	DeleteAccount(ctx context.Context, playerID, password string) error
	CreateAPIToken(ctx context.Context, playerID, name string, expiresAt *time.Time) (coreplayer.APIToken, string, error)
	ListAPITokens(ctx context.Context, playerID string) ([]coreplayer.APIToken, error)
	RevokeAPIToken(ctx context.Context, playerID, tokenID string) error
}

type registerPlayerRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type playerResponse struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
}

func (h *Handler) handleRegisterPlayer(w http.ResponseWriter, r *http.Request) {
	var req registerPlayerRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := h.players.Register(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, coreplayer.ErrRegistrationLimitReached) {
			writeAppError(w, http.StatusConflict, "registration_limit_reached", "現在定員のため、新規登録は受け付けておりません")
			return
		}
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusCreated, playerResponse{
		ID:        p.ID,
		Username:  p.Username,
		CreatedAt: p.CreatedAt,
	})
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type sessionResponse struct {
	ID        string    `json:"id"`
	PlayerID  string    `json:"player_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	clientIP := ExtractClientIP(r, h.trustedProxies...)
	session, err := h.players.Login(r.Context(), req.Username, req.Password, clientIP)
	if err != nil {
		if errors.Is(err, coreplayer.ErrAuthentication) {
			writeError(w, http.StatusUnauthorized, err)
			return
		}
		if errors.Is(err, coreplayer.ErrPlayerBanned) {
			writeError(w, http.StatusForbidden, err)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, sessionResponse{
		ID:        session.ID,
		PlayerID:  session.PlayerID,
		ExpiresAt: session.ExpiresAt,
	})
}

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	sessionID := sessionIDFromRequest(r)
	if sessionID == "" {
		writeError(w, http.StatusUnauthorized, errors.New("missing session"))
		return
	}
	if err := h.players.Logout(r.Context(), sessionID); err != nil {
		writeError(w, http.StatusInternalServerError, redactBearerError(err, sessionID, "session revocation failed (backend message redacted)"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type deletePlayerRequest struct {
	Password string `json:"password"`
}

func (h *Handler) handleDeletePlayerMe(w http.ResponseWriter, r *http.Request) {
	player, ok := h.authenticatePlayer(w, r)
	if !ok {
		return
	}

	h.deletePlayerAccount(w, r, player.ID)
}

func (h *Handler) handleDeletePlayerByID(w http.ResponseWriter, r *http.Request) {
	player, ok := h.authenticatePlayer(w, r)
	if !ok {
		return
	}

	targetID := r.PathValue("id")
	if targetID == "" {
		writeError(w, http.StatusBadRequest, errors.New("missing player id"))
		return
	}

	if player.ID != targetID && !h.isAdminRequest(r) {
		writeError(w, http.StatusForbidden, errors.New("forbidden: cannot delete another player"))
		return
	}

	h.deletePlayerAccount(w, r, targetID)
}

func (h *Handler) deletePlayerAccount(w http.ResponseWriter, r *http.Request, targetID string) {
	var req deletePlayerRequest
	if !decodeOptionalJSON(w, r, &req) {
		return
	}

	if err := h.players.DeleteAccount(r.Context(), targetID, req.Password); err != nil {
		switch {
		case errors.Is(err, coreplayer.ErrAuthentication):
			writeError(w, http.StatusUnauthorized, errors.New("invalid password"))
		case errors.Is(err, coreplayer.ErrPlayerNotFound):
			writeError(w, http.StatusNotFound, coreplayer.ErrPlayerNotFound)
		default:
			writeDeletionError(w, err)
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":   true,
		"player_id": targetID,
	})
}

func writeDeletionError(w http.ResponseWriter, err error) {
	if errors.Is(err, runhost.ErrBusy) {
		writeAppError(w, http.StatusConflict, runBusyCode, "A character has unfinished run work.")
		return
	}
	writeError(w, http.StatusInternalServerError, err)
}
