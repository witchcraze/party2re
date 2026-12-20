package http

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"crypto/subtle"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/logging"
)

// authenticateAdmin extracts administrator credentials from the request and validates them.
// Supported credential headers:
// 1. "X-Admin-Key: <key>"
// 2. "Authorization: Bearer <key>"
// Returns true if authenticated, or writes 401/403 and returns false.
func (h *Handler) authenticateAdmin(w http.ResponseWriter, r *http.Request) bool {
	if strings.TrimSpace(h.adminAPIKey) == "" {
		writeError(w, http.StatusForbidden, errors.New("forbidden: admin operations disabled (no admin key configured)"))
		return false
	}

	providedKey := adminAPIKeyFromRequest(r)
	if providedKey == "" {
		writeError(w, http.StatusUnauthorized, errors.New("missing admin authorization credentials"))
		return false
	}

	if subtle.ConstantTimeCompare([]byte(providedKey), []byte(h.adminAPIKey)) != 1 {
		writeError(w, http.StatusForbidden, errors.New("forbidden: invalid admin credentials"))
		return false
	}

	return true
}

func adminAPIKeyFromRequest(r *http.Request) string {
	if key := r.Header.Get("X-Admin-Key"); key != "" {
		return strings.TrimSpace(key)
	}
	return sessionIDFromRequest(r)
}

// authenticatePlayer validates the bearer credential or writes an error response.
func (h *Handler) authenticatePlayer(w http.ResponseWriter, r *http.Request) (coreplayer.Player, bool) {
	sessionID := sessionIDFromRequest(r)
	if sessionID == "" {
		writeError(w, http.StatusUnauthorized, errors.New("missing session"))
		return coreplayer.Player{}, false
	}
	player, err := h.players.Authenticate(r.Context(), sessionID)
	switch {
	case err == nil:
		return player, true
	case errors.Is(err, coreplayer.ErrAuthentication):
		writeError(w, http.StatusUnauthorized, errors.New("invalid session"))
	case errors.Is(err, coreplayer.ErrPlayerBanned):
		writeError(w, http.StatusForbidden, coreplayer.ErrPlayerBanned)
	default:
		writeError(w, http.StatusInternalServerError, redactBearerError(err, sessionID, "authentication lookup failed (backend message redacted)"))
	}
	return coreplayer.Player{}, false
}

const sessionRequiredMessage = "この操作にはログインが必要です。APIトークンでは実行できません"

// requireSession refuses API tokens on routes that manage credentials, after authenticatePlayer accepted the
// caller, so revoking the token given to an agent ends all of that agent's access.
func requireSession(w http.ResponseWriter, r *http.Request) bool {
	if strings.HasPrefix(sessionIDFromRequest(r), coreplayer.APITokenPrefix) {
		writeAppError(w, http.StatusForbidden, "session_required", sessionRequiredMessage)
		return false
	}
	return true
}

func redactBearerError(err error, credential, redactedCause string) error {
	if err == nil || credential == "" {
		return err
	}
	if strings.Contains(err.Error(), credential) {
		return logging.WithRedactedCause(err, redactedCause)
	}
	return err
}

// authorizeCharacter fetches the character by ID and ensures it belongs to the authenticated player.
// If validation fails, it writes the appropriate HTTP error (400, 404, 500, or 403) and returns false.
func (h *Handler) authorizeCharacter(w http.ResponseWriter, r *http.Request, playerID, characterID string) (corecharacter.Character, bool) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		writeError(w, http.StatusBadRequest, errors.New("missing character_id parameter"))
		return corecharacter.Character{}, false
	}

	char, err := h.characters.Get(r.Context(), characterID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			writeError(w, http.StatusNotFound, err)
			return corecharacter.Character{}, false
		}
		writeError(w, http.StatusInternalServerError, err)
		return corecharacter.Character{}, false
	}
	if char.PlayerID != playerID {
		writeError(w, http.StatusForbidden, errors.New("forbidden: character belongs to another player"))
		return corecharacter.Character{}, false
	}
	return char, true
}

// withAuthenticatedCharacter validates player authentication and character ownership before invoking the callback.
func (h *Handler) withAuthenticatedCharacter(
	w http.ResponseWriter,
	r *http.Request,
	characterID string,
	fn func(player coreplayer.Player, char corecharacter.Character),
) {
	player, ok := h.authenticatePlayer(w, r)
	if !ok {
		return
	}
	char, ok := h.authorizeCharacter(w, r, player.ID, characterID)
	if !ok {
		return
	}
	fn(player, char)
}

// sleepingCharacterMessage returns the refusal of a character that sleeps or has not woken yet.
func (h *Handler) sleepingCharacterMessage(ctx context.Context, charID string) (string, error) {
	if h.homes == nil {
		return "", nil
	}
	status, err := h.homes.GetSleepStatus(ctx, charID)
	if err != nil {
		return "", err
	}
	if status.Sleeping {
		return sleepingMessage(status.RemainingSeconds), nil
	}
	if status.CanWake {
		return "お休み中「Zzz...」 目を覚ましてください", nil
	}
	return "", nil
}

// WithAdminAPIKey configures the secret API key required for administrative endpoints (e.g. POST /news, POST /rankings/refresh).
func WithAdminAPIKey(key string) Option {
	return func(h *Handler) {
		h.adminAPIKey = strings.TrimSpace(key)
	}
}

// sessionIDFromRequest extracts a trimmed Bearer token from the Authorization header.
// Expected format: "Bearer <token>"
func sessionIDFromRequest(r *http.Request) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(token)
}
