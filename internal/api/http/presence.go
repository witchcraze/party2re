package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// PresenceService owns the public online list and explicit game entry.
type PresenceService interface {
	Observe(ctx context.Context) (character.PresenceObservation, error)
	Enter(ctx context.Context, playerID, characterID string, message *string) error
}

// WithPresence serves the public online list and presence_enter.
func WithPresence(presence PresenceService) Option {
	return func(h *Handler) {
		h.presence = presence
		h.actionCommands["presence_enter"] = actionCommand{verbatim: true, prepare: preparePresenceEnter(presence), reject: presenceEnterRejection}
	}
}

// presenceEnterRejection covers a character deleted or moved after admission.
func presenceEnterRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, character.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.Is(err, character.ErrForbidden):
		return http.StatusForbidden, ErrorDetail{Code: "FORBIDDEN", Message: "Character does not belong to this player."}
	}
	return 0, ErrorDetail{}
}

// preparePresenceEnter answers login.cgi: an invalid message ends through &error before
// any save (login.cgi:25-30), so it is rejected as an invalid parameter.
func preparePresenceEnter(presence PresenceService) func(json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
	return func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
		var p struct {
			LoginMessage *string `json:"login_message"`
		}
		if err := decodeActionParams(raw, nil, &p); err != nil {
			return nil, err
		}
		if p.LoginMessage != nil {
			if err := character.ValidateLoginMessage(*p.LoginMessage); err != nil {
				return nil, err
			}
		}
		return func(ctx context.Context, playerID, characterID string, _ playercontext.Result) (any, error) {
			return struct{}{}, presence.Enter(ctx, playerID, characterID, p.LoginMessage)
		}, nil
	}
}

// handleGetPresence is the legacy top page's online list (index.cgi:17-25).
func (h *Handler) handleGetPresence(w http.ResponseWriter, r *http.Request) {
	observation, err := h.presence.Observe(r.Context())
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}
	ids := make([]string, len(observation.Characters))
	for i, c := range observation.Characters {
		ids[i] = c.CharacterID
	}
	icons, err := h.actorIcons(r.Context(), ids)
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}
	online := make([]presenceCharacter, len(observation.Characters))
	for i, c := range observation.Characters {
		online[i] = presenceCharacter{PresenceSnapshot: c, Icon: icons[c.CharacterID]}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, struct {
		character.PresenceObservation
		Characters []presenceCharacter `json:"characters"`
	}{observation, online})
}

// presenceCharacter adds the present look to the published row.
type presenceCharacter struct {
	character.PresenceSnapshot
	Icon string `json:"icon"`
}
