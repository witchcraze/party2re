package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/witchcraze/party2re/internal/chapel"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// ChapelService defines the chapel blessings operations exposed over HTTP.
type ChapelService interface {
	GetBlessing(ctx context.Context, characterID string) (chapel.CharacterBlessing, error)
	SelectBlessing(ctx context.Context, characterID string, blessing chapel.BlessingType) (chapel.CharacterBlessing, error)
}

// WithChapel configures the chapel service for the Handler.
func WithChapel(c ChapelService) Option {
	return func(h *Handler) {
		h.chapel = c
		if c == nil {
			withActionCommand[prayChapelRequest]("chapel_pray", nil, nil)(h)
			return
		}
		withEchoCommand("chapel_pray", func(ctx context.Context, actorID string, params prayChapelRequest) (chapelBlessingResponse, error) {
			kind, err := chapel.ParseBlessingType(params.Blessing)
			if err != nil || kind == chapel.BlessingNone {
				return chapelBlessingResponse{}, chapel.ErrInvalidBlessing
			}
			actor, err := h.characters.Get(ctx, actorID)
			if err != nil {
				return chapelBlessingResponse{}, err
			}
			var name string
			for _, info := range chapel.AvailableBlessings {
				if info.Type == kind {
					name = info.Name
					break
				}
			}
			blessing, err := c.SelectBlessing(ctx, actorID, kind)
			if errors.Is(err, chapel.ErrAlreadyPrayed) {
				blessing, err = c.GetBlessing(ctx, actorID)
				return chapelBlessingResponse{Blessing: blessing, Message: chapel.MsgAlreadyPrayed, commandEcho: commandEcho{target: name, reply: chapel.MsgAlreadyPrayed}}, err
			}
			if err != nil {
				return chapelBlessingResponse{}, err
			}
			return chapelBlessingResponse{Blessing: blessing, Message: fmt.Sprintf("%sは「%s」と祈るのですね…", actor.Name, name),
				commandEcho: commandEcho{target: name, reply: fmt.Sprintf("%sは「%s」 と祈るのですね…", actor.Name, name)}}, nil
		}, chapelActionRejection)(h)
	}
}

func chapelActionRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, chapel.ErrInvalidBlessing):
		return http.StatusBadRequest, ErrorDetail{Code: "CHAPEL_INVALID_BLESSING", Message: "Select a valid prayer."}
	case errors.Is(err, chapel.ErrInvalidCharacterID):
		return http.StatusBadRequest, ErrorDetail{Code: "CHAPEL_INVALID_CHARACTER_ID", Message: "Invalid chapel character ID."}
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	default:
		return 0, ErrorDetail{}
	}
}

type prayChapelRequest struct {
	Blessing string `json:"blessing"`
}

type chapelBlessingResponse struct {
	commandEcho
	Blessing chapel.CharacterBlessing `json:"blessing"`
	Message  string                   `json:"message"`
}
