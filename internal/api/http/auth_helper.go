package http

import (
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
		writeAppError(w, http.StatusForbidden, "ADMIN_DISABLED", "Admin operations are disabled.")
		return false
	}

	providedKey := adminAPIKeyFromRequest(r)
	if providedKey == "" {
		writeAppError(w, http.StatusUnauthorized, "ADMIN_AUTH_REQUIRED", "Missing admin authorization credentials.")
		return false
	}

	if subtle.ConstantTimeCompare([]byte(providedKey), []byte(h.adminAPIKey)) != 1 {
		writeAppError(w, http.StatusForbidden, "ADMIN_AUTH_INVALID", "Invalid admin credentials.")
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
		writeAppError(w, http.StatusUnauthorized, "MISSING_SESSION", "Missing session.")
		return coreplayer.Player{}, false
	}
	player, err := h.players.Authenticate(r.Context(), sessionID)
	switch {
	case err == nil:
		return player, true
	case errors.Is(err, coreplayer.ErrAuthentication):
		writeAppError(w, http.StatusUnauthorized, "INVALID_SESSION", "Invalid session.")
	case errors.Is(err, coreplayer.ErrPlayerBanned):
		writeAppError(w, http.StatusForbidden, "PLAYER_BANNED", "Player account is banned.")
	default:
		writeServerError(w, http.StatusInternalServerError, redactBearerError(err, sessionID, "authentication lookup failed (backend message redacted)"))
	}
	return coreplayer.Player{}, false
}

const sessionRequiredMessage = "Sign in to do this. An API token cannot be used for this action."

// requireSession refuses API tokens on routes that manage credentials, after authenticatePlayer accepted the
// caller, so revoking the token given to an agent ends all of that agent's access.
func requireSession(w http.ResponseWriter, r *http.Request) bool {
	if strings.HasPrefix(sessionIDFromRequest(r), coreplayer.APITokenPrefix) {
		writeAppError(w, http.StatusForbidden, "SESSION_REQUIRED", sessionRequiredMessage)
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
		writeAppError(w, http.StatusBadRequest, "CHARACTER_ID_REQUIRED", "Character ID is required.")
		return corecharacter.Character{}, false
	}

	char, err := h.characters.Get(r.Context(), characterID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			writeAppError(w, http.StatusNotFound, "CHARACTER_NOT_FOUND", "Character not found.")
			return corecharacter.Character{}, false
		}
		writeServerError(w, http.StatusInternalServerError, err)
		return corecharacter.Character{}, false
	}
	if char.PlayerID != playerID {
		writeAppError(w, http.StatusForbidden, "CHARACTER_FORBIDDEN", "Character belongs to another player.")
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
