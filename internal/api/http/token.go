package http

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

type APITokenDTO struct {
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
}

// APITokenResponse holds null when the player has no token.
type APITokenResponse struct {
	Token *APITokenDTO `json:"token"`
}

type homeTokenIssueRequest struct {
	ExpiresAt *time.Time `json:"expires_at"`
}

// HomeTokenIssueResult is the only place the secret appears; it carries no place-log echo.
type HomeTokenIssueResult struct {
	Secret    string     `json:"secret"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

var errSessionRequired = errors.New("a login session is required")

func (h *Handler) handleGetAPIToken(w http.ResponseWriter, r *http.Request) {
	player, ok := h.authenticatePlayer(w, r)
	if !ok {
		return
	}
	token, err := h.players.GetAPIToken(r.Context(), player.ID)
	if errors.Is(err, coreplayer.ErrAPITokenNotFound) {
		writeJSON(w, http.StatusOK, APITokenResponse{})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, APITokenResponse{Token: &APITokenDTO{CreatedAt: token.CreatedAt, LastUsedAt: token.LastUsedAt, ExpiresAt: token.ExpiresAt}})
}

// handleRevokeAPIToken stays outside the Gateway: an agent could keep the character away from home, asleep or in a run.
func (h *Handler) handleRevokeAPIToken(w http.ResponseWriter, r *http.Request) {
	player, ok := h.authenticatePlayer(w, r)
	if !ok || !requireSession(w, r) {
		return
	}
	if err := h.players.RevokeAPIToken(r.Context(), player.ID); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// withHomeTokenIssue registers the approved addition to the original's own-home commands.
func withHomeTokenIssue(h *Handler) {
	const id = "home_token_issue"
	withActionCommand(id, func(ctx context.Context, actor string, p homeTokenIssueRequest) (any, error) {
		if credential, _ := ctx.Value(callerSessionKey{}).(string); credential == "" || strings.HasPrefix(credential, coreplayer.APITokenPrefix) {
			return nil, errSessionRequired
		}
		char, err := h.characters.Get(ctx, actor)
		if err != nil {
			return nil, err
		}
		token, secret, err := h.players.IssueAPIToken(ctx, char.PlayerID, p.ExpiresAt)
		if err != nil {
			return nil, err
		}
		return HomeTokenIssueResult{Secret: secret, CreatedAt: token.CreatedAt, ExpiresAt: token.ExpiresAt}, nil
	}, homeTokenRejection)(h)
	command := h.actionCommands[id]
	command.callerSession = true
	h.actionCommands[id] = command
}

func homeTokenRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, errSessionRequired):
		return http.StatusForbidden, ErrorDetail{Code: "SESSION_REQUIRED", Message: sessionRequiredMessage}
	case errors.Is(err, coreplayer.ErrInvalidAPITokenExpiration):
		return http.StatusBadRequest, ErrorDetail{Code: "TOKEN_EXPIRATION_INVALID", Message: "有効期限は未来の日時を指定してください"}
	default:
		return 0, ErrorDetail{}
	}
}
