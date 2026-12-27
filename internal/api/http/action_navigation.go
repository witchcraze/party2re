package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
)

type sceneEnterParams struct {
	Destination string `json:"destination"`
}

// sceneBackResult adds the Tavern delivery settled when a banished player
// leaves the sealing room it watched.
type sceneBackResult struct {
	playercontext.Selection
	DeliveryNotice string `json:"delivery_notice,omitempty"`
}

type sceneHomeParams struct {
	OwnerName string `json:"owner_name"`
}

// navigationCommand supplies the authenticated owner separately from typed params.
func navigationCommand[P, R any](h *Handler, id string, execute func(context.Context, string, string, P, playercontext.Result) (R, error)) {
	def, ok := playercontext.GetAction(id)
	if !ok {
		panic("unregistered navigation command: " + id)
	}
	if _, exists := h.actionCommands[id]; exists {
		panic("duplicate navigation command: " + id)
	}
	h.actionCommands[id] = actionCommand{
		reject: navigationRejection,
		prepare: func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
			var p P
			if err := decodeActionParams(raw, def.RequiredParams, &p); err != nil {
				return nil, err
			}
			var fields map[string]json.RawMessage
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &fields); err != nil {
					return nil, err
				}
				for name, value := range fields {
					if !slices.Contains(def.RequiredParams, name) && !(id == "scene_page" && slices.Contains([]string{"limit", "offset", "cursor"}, name)) {
						return nil, playercontext.ErrInvalidSelection
					}
					if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
						return nil, playercontext.ErrInvalidSelection
					}
				}
				if id == "scene_page" {
					_, offset := fields["offset"]
					_, cursor := fields["cursor"]
					if offset == cursor {
						return nil, playercontext.ErrInvalidSelection
					}
				}
				if value, supplied := fields["limit"]; supplied {
					var limit int
					if err := json.Unmarshal(value, &limit); err != nil || limit < 1 || limit > 100 {
						return nil, playercontext.ErrInvalidSelection
					}
				}
			}
			return func(ctx context.Context, playerID, actorID string, current playercontext.Result) (any, error) {
				return execute(ctx, playerID, actorID, p, current)
			}, nil
		},
	}
}

func (h *Handler) registerNavigation(service *playercontext.Service) {
	navigationCommand(h, "scene_enter", func(ctx context.Context, owner, actor string, p sceneEnterParams, current playercontext.Result) (sceneEnterResult, error) {
		entry, err := service.EnterScene(ctx, owner, actor, p.Destination, func(claimed any) []placelog.Entry {
			return alchemyClaimRows(current.Snapshot.Character, claimed)
		})
		if err != nil {
			return sceneEnterResult{}, err
		}
		return newSceneEnterResult(entry), nil
	})
	navigationCommand(h, "scene_home", func(ctx context.Context, owner, actor string, p sceneHomeParams, current playercontext.Result) (playercontext.Selection, error) {
		if p.OwnerName == "" {
			return playercontext.Selection{}, playercontext.ErrInvalidSelection
		}
		if err := service.Enterable(ctx, current, "home"); err != nil {
			return playercontext.Selection{}, err
		}
		targetID := ""
		target, err := h.recipientByName(ctx, p.OwnerName)
		var missing placelog.RecipientNotFoundError
		if err != nil && !errors.As(err, &missing) {
			return playercontext.Selection{}, err
		}
		if err == nil {
			targetID = target.ID
		}
		return service.EnterHome(ctx, owner, actor, targetID)
	})
	navigationCommand(h, "scene_select", func(ctx context.Context, owner, actor string, p playercontext.Subject, _ playercontext.Result) (playercontext.Selection, error) {
		return service.Select(ctx, owner, actor, p)
	})
	navigationCommand(h, "scene_page", func(ctx context.Context, owner, actor string, p playercontext.PageParams, _ playercontext.Result) (playercontext.Selection, error) {
		return service.Page(ctx, owner, actor, p)
	})
	navigationCommand(h, "scene_back", func(ctx context.Context, owner, actor string, _ struct{}, current playercontext.Result) (sceneBackResult, error) {
		var result sceneBackResult
		if n := current.Navigation; n != nil && n.Selection.Destination == "spectate" && h.spectatedRooms != nil {
			delivery, err := h.spectatedRooms.LeaveRoom(ctx, owner, actor, n.Selection.Subject.ID)
			if err != nil {
				return result, err
			}
			if delivery != nil {
				result.DeliveryNotice = deliveryNoticeText(delivery.ItemName, delivery.Paid)
			}
		}
		var err error
		result.Selection, err = service.Back(ctx, owner, actor)
		return result, err
	})
}

func navigationRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, runhost.ErrRecovery):
		// Unknown commits join ErrRecovery; never present them as rejections.
		return 0, ErrorDetail{}
	case errors.Is(err, playercontext.ErrInvalidSelection):
		return http.StatusBadRequest, ErrorDetail{Code: "INVALID_SELECTION", Message: "Invalid scene, subject or page."}
	case errors.Is(err, playercontext.ErrSelectionNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "SELECTION_NOT_FOUND", Message: "Selected subject is unavailable."}
	case errors.Is(err, playercontext.ErrSceneAccessDenied):
		return http.StatusForbidden, ErrorDetail{Code: "SCENE_ACCESS_DENIED", Message: "Character does not qualify for the selected scene."}
	case errors.Is(err, playercontext.ErrNavigationForbidden), errors.Is(err, adventure.ErrRecordForbidden), errors.Is(err, runhost.ErrForbidden):
		return http.StatusForbidden, ErrorDetail{Code: "NAVIGATION_FORBIDDEN", Message: "Character is not owned."}
	case errors.Is(err, runhost.ErrCooldown):
		return http.StatusConflict, ErrorDetail{Code: "RUN_COOLDOWN", Message: "Wait before performing another action."}
	case errors.Is(err, playercontext.ErrNavigationUnavailable), errors.Is(err, runhost.ErrBusy), errors.Is(err, runhost.ErrConflict):
		return http.StatusConflict, ErrorDetail{Code: "ACTION_UNAVAILABLE", Message: "Navigation is unavailable during recovery or unfinished work."}
	default:
		return 0, ErrorDetail{}
	}
}
