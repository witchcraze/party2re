package http

import (
	"context"
	"errors"
	"net/http"
	"strings"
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
	Register(ctx context.Context, username, password string, options corecharacter.CreationOptions, clientIP ...string) (coreplayer.Player, error)
	Login(ctx context.Context, username, password string, clientIP ...string) (coreplayer.Session, error)
	Logout(ctx context.Context, sessionID string) error
	Authenticate(ctx context.Context, sessionID string) (coreplayer.Player, error)
	DeleteAccount(ctx context.Context, playerID, password string) error
	ChangePassword(ctx context.Context, playerID, keepSessionID, current, next string) error
	IssueAPIToken(ctx context.Context, playerID string, expiresAt *time.Time) (coreplayer.APIToken, string, error)
	GetAPIToken(ctx context.Context, playerID string) (coreplayer.APIToken, error)
	RevokeAPIToken(ctx context.Context, playerID string) error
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

func registrationGender(input string) corecharacter.Gender {
	switch strings.ToLower(strings.TrimSpace(input)) {
	case "m", "male", "男":
		return corecharacter.GenderMale
	case "f", "female", "女":
		return corecharacter.GenderFemale
	default:
		return ""
	}
}

func (h *Handler) handleRegisterPlayer(w http.ResponseWriter, r *http.Request) {
	var req registerPlayerRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	clientIP := ExtractClientIP(r, h.trustedProxies...)
	p, err := h.players.Register(r.Context(), req.Username, req.Password, corecharacter.CreationOptions{
		JobID: req.JobID, Gender: registrationGender(req.Gender), ReferrerCharacterID: req.ReferrerCharacterID,
	}, clientIP)
	if err != nil {
		switch {
		case errors.Is(err, coreplayer.ErrRegistrationLimitReached):
			writeAppError(w, http.StatusConflict, "REGISTRATION_LIMIT_REACHED", "Registration is closed because the game is full.")
		case errors.Is(err, character.ErrNameAlreadyTaken):
			writeAppError(w, http.StatusConflict, "NAME_TAKEN", "That name is already registered.")
		case errors.Is(err, corecharacter.ErrInvalidName):
			writeAppError(w, http.StatusUnprocessableEntity, "INVALID_NAME", "Name must be 1 to 8 characters without whitespace or prohibited characters.")
		case errors.Is(err, coreplayer.ErrInvalidPassword):
			writeAppError(w, http.StatusUnprocessableEntity, "INVALID_PASSWORD", "Password must be at least 15 characters and cannot match the player name.")
		case errors.Is(err, coreplayer.ErrPasswordTooLong):
			writeAppError(w, http.StatusUnprocessableEntity, "PASSWORD_TOO_LONG", "Password is too long.")
		case errors.Is(err, corecharacter.ErrInvalidGender):
			writeAppError(w, http.StatusUnprocessableEntity, "INVALID_GENDER", "Invalid gender.")
		case errors.Is(err, corecharacter.ErrInvalidStarterJob):
			writeAppError(w, http.StatusUnprocessableEntity, "INVALID_STARTER_JOB", "Invalid starter job.")
		default:
			writeServerError(w, http.StatusInternalServerError, err)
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
			writeAppError(w, http.StatusUnauthorized, "AUTHENTICATION_FAILED", "Authentication failed.")
			return
		}
		if errors.Is(err, coreplayer.ErrPlayerBanned) {
			writeAppError(w, http.StatusForbidden, "PLAYER_BANNED", "Player account is banned.")
			return
		}
		writeServerError(w, http.StatusInternalServerError, err)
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
		writeAppError(w, http.StatusUnauthorized, "MISSING_SESSION", "Missing session.")
		return
	}
	if err := h.players.Logout(r.Context(), sessionID); err != nil {
		if errors.Is(err, coreplayer.ErrInvalidSession) {
			writeAppError(w, http.StatusUnauthorized, "INVALID_SESSION", "Session is invalid.")
			return
		}
		writeServerError(w, http.StatusInternalServerError, redactBearerError(err, sessionID, "session revocation failed (backend message redacted)"))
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

	h.deleteOwnAccount(w, r, player.ID)
}

func (h *Handler) handleDeletePlayerByID(w http.ResponseWriter, r *http.Request) {
	player, ok := h.authenticatePlayer(w, r)
	if !ok {
		return
	}

	targetID := r.PathValue("id")
	if targetID == "" {
		writeAppError(w, http.StatusBadRequest, "PLAYER_ID_REQUIRED", "Player ID is required.")
		return
	}

	if player.ID != targetID {
		writeAppError(w, http.StatusForbidden, "PLAYER_FORBIDDEN", "Cannot delete another player.")
		return
	}

	h.deleteOwnAccount(w, r, targetID)
}

func (h *Handler) deleteOwnAccount(w http.ResponseWriter, r *http.Request, targetID string) {
	var req deletePlayerRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Password == "" {
		writeAppError(w, http.StatusUnauthorized, "WRONG_PASSWORD", "Password is incorrect.")
		return
	}
	h.writeDeleteAccountResult(w, targetID, h.players.DeleteAccount(r.Context(), targetID, req.Password))
}

func (h *Handler) writeDeleteAccountResult(w http.ResponseWriter, targetID string, err error) {
	if err != nil {
		switch {
		case errors.Is(err, coreplayer.ErrAuthentication):
			writeAppError(w, http.StatusUnauthorized, "WRONG_PASSWORD", "Password is incorrect.")
		case errors.Is(err, coreplayer.ErrPlayerNotFound):
			writeAppError(w, http.StatusNotFound, "PLAYER_NOT_FOUND", "Player not found.")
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
	writeServerError(w, http.StatusInternalServerError, err)
}
