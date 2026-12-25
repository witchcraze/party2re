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
)

type sceneEnterParams struct {
	Destination string `json:"destination"`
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
		selection, err := service.Enter(ctx, owner, actor, p.Destination)
		if err != nil {
			return sceneEnterResult{}, err
		}
		h.leavePlace(ctx, actor)
		return h.deliverOnEntry(ctx, owner, actor, selection, current.Snapshot.Character)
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
		selection, err := service.EnterHome(ctx, owner, actor, targetID)
		if err == nil {
			h.leaveIfPlaceChanged(ctx, actor, current, selection)
		}
		return selection, err
	})
	navigationCommand(h, "scene_select", func(ctx context.Context, owner, actor string, p playercontext.Subject, current playercontext.Result) (playercontext.Selection, error) {
		selection, err := service.Select(ctx, owner, actor, p)
		if err == nil {
			h.leaveIfPlaceChanged(ctx, actor, current, selection)
		}
		return selection, err
	})
	navigationCommand(h, "scene_page", func(ctx context.Context, owner, actor string, p playercontext.PageParams, _ playercontext.Result) (playercontext.Selection, error) {
		return service.Page(ctx, owner, actor, p)
	})
	navigationCommand(h, "scene_back", func(ctx context.Context, owner, actor string, _ struct{}, _ playercontext.Result) (playercontext.Selection, error) {
		selection, err := service.Back(ctx, owner, actor)
		if err == nil {
			h.leavePlace(ctx, actor)
		}
		return selection, err
	})
}

func (h *Handler) leaveIfPlaceChanged(ctx context.Context, actor string, current playercontext.Result, selection playercontext.Selection) {
	next := current
	next.Navigation = &playercontext.NavigationObservation{Selection: selection}
	// An unresolved place counts as a move; the entry would expire anyway.
	from, fromErr := h.scenePlace(ctx, current)
	to, toErr := h.scenePlace(ctx, next)
	if fromErr != nil || toErr != nil || from != to {
		h.leavePlace(ctx, actor)
	}
}

func navigationRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, playercontext.ErrInvalidSelection):
		return http.StatusBadRequest, ErrorDetail{Code: "INVALID_SELECTION", Message: "Invalid scene, subject or page."}
	case errors.Is(err, playercontext.ErrSelectionNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "SELECTION_NOT_FOUND", Message: "Selected subject is unavailable."}
	case errors.Is(err, playercontext.ErrSceneAccessDenied):
		return http.StatusForbidden, ErrorDetail{Code: "SCENE_ACCESS_DENIED", Message: "Character does not qualify for the selected scene."}
	case errors.Is(err, playercontext.ErrNavigationForbidden), errors.Is(err, adventure.ErrRecordForbidden):
		return http.StatusForbidden, ErrorDetail{Code: "NAVIGATION_FORBIDDEN", Message: "Character is not owned."}
	case errors.Is(err, playercontext.ErrNavigationUnavailable):
		return http.StatusConflict, ErrorDetail{Code: "ACTION_UNAVAILABLE", Message: "Navigation is unavailable during recovery or unfinished work."}
	default:
		return 0, ErrorDetail{}
	}
}

// navigationSkipsActionWait reports whether a successful scene_enter or scene_back
// corresponds to a legacy transition without auto_reload/reload, so its wait claim is released.
func navigationSkipsActionWait(action string, current playercontext.Result, result any) bool {
	if current.Navigation == nil {
		return false
	}
	from := current.Navigation.Selection
	switch action {
	case "scene_enter":
		r, ok := result.(sceneEnterResult)
		if !ok {
			return false
		}
		switch r.Destination {
		// Legacy monster_book, mailbox prompts, inline notices and Replay open without auto_reload
		// (lib/home.cgi:49-68,138-141,379-417; lib/_battle.cgi:1269-1277).
		case "home_monster_book", "home_inbox", "home_outbox", "home_notices", "replay":
			return true
		// ＠ほーむ and ＠ぎるど unconditionally call auto_reload (lib/system.cgi:230-235,418-432).
		case "home", "guild":
			return false
		}
		// ＠いどう/＠まち to the place already occupied sets $mes only (lib/system.cgi:273-275,301-303);
		// a store has its own legacy $m{lib} ('store'), distinct from the town, and
		// re-entering a visited Home child switches to the owner's view.
		return !current.Navigation.Unavailable && from.Destination == r.Destination &&
			from.Subject.Kind != "store" && from.Subject.Kind != "home"
	case "scene_back":
		to, ok := result.(playercontext.Selection)
		if !ok {
			return false
		}
		// Returning from a Home child view uses a plain form without a ＠ action
		// (collection.cgi:16,23-26; job_master.cgi:4,11-13; profile.cgi:51-55;
		// adventure_record.cgi:8,15-18; custom_skill.cgi:38-42; custom_image.cgi:24-29).
		// Replay opens in a separate window (_battle.cgi:1269-1277).
		if (to.Destination == "home" && from.Destination != "home") || from.Destination == "replay" {
			return true
		}
		// Deselecting a UI subject (item, guild, party, room) is not a legacy move;
		// leaving another player's home (＠ほーむ) or a store (＠まち) calls auto_reload.
		return from.Destination == to.Destination && from.Subject != (playercontext.Subject{}) && to.Subject == (playercontext.Subject{}) &&
			from.Subject.Kind != "home" && from.Subject.Kind != "store"
	default:
		return false
	}
}
