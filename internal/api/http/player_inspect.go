package http

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// PlayerInspection is the common しらべる result for another player or the actor
// (lib/system.cgi shiraberu). Guild, gems, message and presence come from their
// owning features; gem IDs and names follow the custom skill's non-empty slots.
type PlayerInspection struct {
	character.InspectResult
	JobName       string                    `json:"job_name"`
	OldJobName    string                    `json:"old_job_name"`
	GuildID       string                    `json:"guild_id"`
	GuildName     string                    `json:"guild_name"`
	Gems          []string                  `json:"gems"`
	GemNames      []string                  `json:"gem_names"`
	Location      *PlayerInspectionLocation `json:"location"`
	LoginMessage  string                    `json:"login_message"`
	Online        bool                      `json:"online"`
	LastUpdatedAt *time.Time                `json:"last_updated_at"`
}

type PlayerInspectionLocation struct {
	playercontext.PublicLocation
	Title string `json:"title"`
}

// PlayerInspector composes PlayerInspection at the composition root. An omitted
// or missing target inspects the actor, as legacy does.
type PlayerInspector interface {
	InspectPlayer(ctx context.Context, actorID, targetName string) (PlayerInspection, error)
}

type playerInspectParams struct {
	TargetCharacterName string `json:"target_character_name,omitempty"`
}

// WithPlayerInspect connects the common player_inspect command.
func WithPlayerInspect(inspector PlayerInspector) Option {
	return func(h *Handler) {
		h.inspector = inspector
		withActionCommand("player_inspect", func(ctx context.Context, actorID string, p playerInspectParams) (any, error) {
			result, err := inspector.InspectPlayer(ctx, actorID, p.TargetCharacterName)
			if err != nil {
				return nil, err
			}
			result.JobName, result.OldJobName = h.jobName(result.JobID), h.jobName(result.OldJobID)
			if location := result.Location; location != nil {
				switch location.Kind {
				case "quest":
					location.Title = "クエスト中"
				case "home":
					location.Title = location.HomeOwnerName + "の家"
				case "scene":
					adapter, ok := h.sceneAdapters[location.SceneID]
					if !ok || adapter.title == "" {
						return nil, errSceneUnregistered
					}
					location.Title = adapter.title
				default:
					return nil, errSceneUnregistered
				}
			}
			return result, nil
		}, nil)(h)
	}
}
