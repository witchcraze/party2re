package http

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/theme"
)

// WithPlayerContext configures the existing observation query service.
func WithPlayerContext(service *playercontext.Service) Option {
	return func(h *Handler) {
		h.playerContext = service
	}
}

// StatusHeaderReader projects the owner's status header.
type StatusHeaderReader interface {
	StatusHeader(ctx context.Context, char corecharacter.Character) (character.StatusHeader, error)
}

// WithStatusHeader connects the status header.
func WithStatusHeader(reader StatusHeaderReader) Option {
	return func(h *Handler) { h.statusHeader = reader }
}

// PlayerContextResponse is the shared observation DTO for GET /context and the
// action gateway. Arrays are always present, including when empty.
type PlayerContextResponse struct {
	Character        CharacterSnapshot       `json:"character"`
	Scene            SceneSnapshot           `json:"scene"`
	OngoingActions   []OngoingActionSnapshot `json:"ongoing_actions"`
	AvailableActions []ContextAction         `json:"available_actions"`
	// Theme draws the observer's own screen; it is left out while the administrator's order does.
	Theme string `json:"theme,omitempty"`
}

type CharacterSnapshot struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	JobID   string `json:"job_id"`
	JobName string `json:"job_name"`
	SP      int    `json:"sp"`
	// The previous job is omitted before the first job change.
	OldJobID   string `json:"old_job_id,omitempty"`
	OldJobName string `json:"old_job_name,omitempty"`
	OldSP      int    `json:"old_sp,omitempty"`
	Level      int    `json:"level"`
	HP         int    `json:"hp"`
	MaxHP      int    `json:"max_hp"`
	MP         int    `json:"mp"`
	MaxMP      int    `json:"max_mp"`
	Gold       int    `json:"gold"`
	// Attack, Defense and Agility are the status header's hand-adjusted values.
	Attack     int    `json:"attack"`
	Defense    int    `json:"defense"`
	Agility    int    `json:"agility"`
	Tired      int    `json:"tired"`
	IsDead     bool   `json:"is_dead"`
	IsSleeping bool   `json:"is_sleeping"`
	Icon       string `json:"icon"`
	IconURL    string `json:"icon_url"`
	// ActionWaitMS is the remaining legacy action wait for the client gauge.
	ActionWaitMS int64               `json:"action_wait_ms"`
	Held         character.HeldItems `json:"held"`
}

type SceneSnapshot struct {
	Kind       string                 `json:"kind"`
	Subject    *playercontext.Subject `json:"subject,omitempty"`
	Data       any                    `json:"data"`
	Support    SceneSupport           `json:"support"`
	LocationID string                 `json:"location_id"`
	Title      string                 `json:"title"`
	Bgimg      string                 `json:"bgimg"`
	Dialogue   string                 `json:"dialogue"`
	Speaker    *SceneSpeaker          `json:"speaker,omitempty"`
	PlaceLog   []PlaceLogEntry        `json:"place_log"`
	Members    []PlaceMember          `json:"members"`
}

type SceneSpeaker struct {
	Name string `json:"name"`
	Icon string `json:"icon"`
}

type OngoingActionSnapshot struct {
	ID               string    `json:"id"`
	ActionType       string    `json:"action_type"`
	Label            string    `json:"label"`
	ExecuteAt        time.Time `json:"execute_at"`
	RemainingSeconds int64     `json:"remaining_seconds"`
	IsReady          bool      `json:"is_ready"`
}

type ContextAction struct {
	Action         string          `json:"action"`
	Verb           string          `json:"verb"`
	Label          string          `json:"label"`
	Category       string          `json:"category"`
	Style          string          `json:"style"`
	RequiredParams []string        `json:"required_params"`
	ParamsSchema   json.RawMessage `json:"params_schema"`
	ParamsTemplate map[string]any  `json:"params_template,omitempty"`
	// Waits marks a command that is refused until the action wait or the run's pace has passed.
	Waits bool `json:"waits,omitempty"`
}

func (h *Handler) handleGetPlayerContext(w http.ResponseWriter, r *http.Request) {
	h.withAuthenticatedCharacter(w, r, r.PathValue("id"), func(player coreplayer.Player, char corecharacter.Character) {
		result, err := h.playerContext.Query(r.Context(), char.ID, player.ID)
		if err != nil {
			if errors.Is(err, playercontext.ErrNavigationForbidden) {
				writeAppError(w, http.StatusForbidden, "CHARACTER_FORBIDDEN", "Navigation actor is not owned.")
			} else {
				writeServerError(w, http.StatusInternalServerError, err)
			}
			return
		}
		response, err := h.playerContextResponse(r.Context(), offeredTo(r, result), time.Now().UTC())
		if err != nil {
			writeServerError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, response)
	})
}

// playerContextResponse enriches read facts with HTTP-owned presentation. It
// performs no mutations and never treats an eligible entry as command approval.
// Profile and status-header read errors propagate so GET /context yields 500 and
// command gateway refresh yields CONTEXT_REFRESH_FAILED instead of defaulting.
func (h *Handler) playerContextResponse(ctx context.Context, result playercontext.Result, now time.Time) (PlayerContextResponse, error) {
	s := result.Snapshot
	c := s.Character
	profile, err := h.characters.GetProfile(ctx, c.ID)
	if err != nil {
		return PlayerContextResponse{}, err
	}
	if profile.Character.PlayerID != c.PlayerID {
		return PlayerContextResponse{}, errors.New("context ownership changed during profile read")
	}
	response := PlayerContextResponse{
		Character: CharacterSnapshot{ID: c.ID, Name: c.Name, JobID: c.JobID, SP: c.SP, OldJobID: c.OldJobID, OldSP: c.OldSP, Level: c.Level,
			HP: c.Stats.HP, MaxHP: c.Stats.MaxHP, MP: c.Stats.MP, MaxMP: c.Stats.MaxMP,
			Gold: c.Money, Tired: c.Tired, IsDead: c.Stats.HP <= 0, IsSleeping: s.Sleeping, IconURL: profile.Profile.AvatarURL, ActionWaitMS: s.ActionWait.Milliseconds()},
		Scene: SceneSnapshot{LocationID: s.LocationID, Title: "交流広場", Bgimg: facilityLooks["town"].background,
			Dialogue: "広場へようこそ。次の行動を選んでください。", Speaker: &SceneSpeaker{Name: parkNPCName, Icon: facilityLooks["town"].npc}, PlaceLog: []PlaceLogEntry{}, Members: []PlaceMember{}},
		OngoingActions:   []OngoingActionSnapshot{},
		AvailableActions: make([]ContextAction, 0, len(result.AvailableActions)),
	}
	response.Character.JobName = h.jobName(c.JobID)
	if c.OldJobID != "" {
		response.Character.OldJobName = h.jobName(c.OldJobID)
	}
	if response.Character.Icon, err = battle.ResolveActorAppearance(ctx, h.appearances, c); err != nil {
		return PlayerContextResponse{}, err
	}
	header, err := h.statusHeader.StatusHeader(ctx, c)
	if err != nil {
		return PlayerContextResponse{}, err
	}
	response.Character.Held, response.Character.Attack, response.Character.Defense, response.Character.Agility = header.Held, header.Attack, header.Defense, header.Agility
	if worn, err := h.themes.Current(ctx, c.ID); err != nil {
		return PlayerContextResponse{}, err
	} else if worn != theme.Default {
		response.Theme = worn
	}
	if s.Sleeping {
		// Include pending wake recovery even after the duration lock expires;
		// waking remains an explicit command.
		remaining := max(s.SleepRemaining, 0)
		response.OngoingActions = append(response.OngoingActions, OngoingActionSnapshot{ID: "sleep", ActionType: "home_sleep", Label: activitySceneTitles["sleep"],
			ExecuteAt: now.Add(remaining), RemainingSeconds: int64(math.Ceil(remaining.Seconds())), IsReady: remaining == 0})
	}
	if err := h.composeSelectedScene(ctx, result, &response); err != nil {
		return PlayerContextResponse{}, err
	}
	return response, nil
}
