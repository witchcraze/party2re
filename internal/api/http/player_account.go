package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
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
	Register(ctx context.Context, username, password string, options corecharacter.CreationOptions) (coreplayer.Player, error)
	Login(ctx context.Context, username, password string, clientIP ...string) (coreplayer.Session, error)
	Logout(ctx context.Context, sessionID string) error
	Authenticate(ctx context.Context, sessionID string) (coreplayer.Player, error)
	DeleteAccount(ctx context.Context, playerID, password string) error
	ChangePassword(ctx context.Context, playerID, keepSessionID, current, next string) error
	CreateAPIToken(ctx context.Context, playerID, name string, expiresAt *time.Time) (coreplayer.APIToken, string, error)
	ListAPITokens(ctx context.Context, playerID string) ([]coreplayer.APIToken, error)
	RevokeAPIToken(ctx context.Context, playerID, tokenID string) error
}

type registerPlayerRequest struct {
	JobID               string `json:"job_id"`
	Gender              string `json:"gender"`
	ReferrerCharacterID string `json:"referrer_character_id"`
	Username            string `json:"username"`
	Password            string `json:"password"`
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
	p, err := h.players.Register(r.Context(), req.Username, req.Password, corecharacter.CreationOptions{
		JobID: req.JobID, Gender: req.Gender, ReferrerCharacterID: req.ReferrerCharacterID,
	})
	if err != nil {
		switch {
		case errors.Is(err, coreplayer.ErrRegistrationLimitReached):
			writeAppError(w, http.StatusConflict, "registration_limit_reached", "現在定員のため、新規登録は受け付けておりません")
		case errors.Is(err, character.ErrNameAlreadyTaken):
			writeAppError(w, http.StatusConflict, "name_taken", "その名前はすでに登録されています")
		case errors.Is(err, corecharacter.ErrInvalidName), errors.Is(err, corecharacter.ErrInvalidGender), errors.Is(err, corecharacter.ErrInvalidStarterJob),
			errors.Is(err, coreplayer.ErrInvalidPassword), errors.Is(err, coreplayer.ErrPasswordTooLong):
			writeError(w, http.StatusUnprocessableEntity, err)
		default:
			writeError(w, http.StatusInternalServerError, err)
		}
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
	characterID := h.loggingOutCharacter(r.Context(), sessionID)
	if err := h.players.Logout(r.Context(), sessionID); err != nil {
		if errors.Is(err, coreplayer.ErrInvalidSession) {
			writeError(w, http.StatusUnauthorized, coreplayer.ErrInvalidSession)
			return
		}
		writeError(w, http.StatusInternalServerError, redactBearerError(err, sessionID, "session revocation failed (backend message redacted)"))
		return
	}
	if characterID != "" {
		h.leavePlace(r.Context(), characterID) // ＠ろぐあうと leaves the place (lib/system.cgi:944-946)
	}
	w.WriteHeader(http.StatusNoContent)
}

// loggingOutCharacter resolves the session's character before its revocation.
// Logout never waits for it: without a character the member entry expires on its own.
func (h *Handler) loggingOutCharacter(ctx context.Context, sessionID string) string {
	if h.placeMembers == nil {
		return ""
	}
	player, err := h.players.Authenticate(ctx, sessionID)
	if errors.Is(err, coreplayer.ErrAuthentication) || errors.Is(err, coreplayer.ErrPlayerBanned) {
		return "" // the revocation answers for the session
	}
	if err != nil {
		slog.WarnContext(ctx, "logout player not resolved", slog.String("error", redactBearerError(err, sessionID, "authentication lookup failed (backend message redacted)").Error()))
		return ""
	}
	char, err := h.characters.GetForPlayer(ctx, player.ID)
	if err != nil {
		slog.WarnContext(ctx, "logout character not resolved", slog.String("player_id", player.ID), slog.String("error", err.Error()))
		return ""
	}
	return char.ID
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
