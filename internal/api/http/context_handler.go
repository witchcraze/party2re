package http

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// WithPlayerContext configures the existing observation query service.
func WithPlayerContext(service *playercontext.Service) Option {
	return func(h *Handler) {
		h.playerContext = service
		h.registerNavigation(service)
		h.registerHiddenEntries(service)
		h.registerNPC(service)
		h.registerScenes(service)
	}
}

// StatusHeaderReader projects the owner's status header.
type StatusHeaderReader interface {
	StatusHeader(ctx context.Context, char corecharacter.Character) (character.StatusHeader, error)
}

// WithStatusHeader connects the status header; without it every hand is empty.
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
	BgimgURL   string                 `json:"bgimg_url"`
	Dialogue   string                 `json:"dialogue"`
	Speaker    *SceneSpeaker          `json:"speaker,omitempty"`
	Opponent   *SceneOpponent         `json:"opponent,omitempty"`
	PlaceLog   []PlaceLogEntry        `json:"place_log"`
	Members    []PlaceMember          `json:"members"`
}

type SceneSpeaker struct {
	Name    string `json:"name"`
	IconURL string `json:"icon_url"`
}

// SceneOpponent reserves structured opponent facts for the combat migration.
type SceneOpponent struct {
	Name    string `json:"name"`
	IconURL string `json:"icon_url"`
	HP      int    `json:"hp"`
	MaxHP   int    `json:"max_hp"`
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
	Label          string          `json:"label"`
	Category       string          `json:"category"`
	Style          string          `json:"style"`
	RequiredParams []string        `json:"required_params"`
	ParamsSchema   json.RawMessage `json:"params_schema"`
	ParamsTemplate map[string]any  `json:"params_template,omitempty"`
}

func (h *Handler) handleGetPlayerContext(w http.ResponseWriter, r *http.Request) {
	h.withAuthenticatedCharacter(w, r, r.PathValue("id"), func(player coreplayer.Player, char corecharacter.Character) {
		if h.playerContext == nil {
			writeServerError(w, http.StatusNotImplemented, errors.New("player context service not configured"))
			return
		}
		result, err := h.playerContext.Query(r.Context(), char.ID, player.ID)
		if err != nil {
			if errors.Is(err, playercontext.ErrNavigationForbidden) {
				writeError(w, http.StatusForbidden, "navigation actor is not owned")
			} else {
				writeServerError(w, http.StatusInternalServerError, err)
			}
			return
		}
		response, err := h.playerContextResponse(r.Context(), offeredTo(r, result), time.Now().UTC())
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, errSceneNotConfigured) {
				status = http.StatusNotImplemented
			}
			writeServerError(w, status, err)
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
		Scene: SceneSnapshot{LocationID: s.LocationID, Title: "交流広場", Bgimg: "bg_town",
			BgimgURL: "data:image/svg+xml," + url.PathEscape(townBackgroundPlaceholder),
			Dialogue: "広場へようこそ。次の行動を選んでください。", Speaker: &SceneSpeaker{Name: parkNPCName}, PlaceLog: []PlaceLogEntry{}, Members: []PlaceMember{}},
		OngoingActions:   make([]OngoingActionSnapshot, 0, len(s.OngoingActions)+1),
		AvailableActions: make([]ContextAction, 0, len(result.AvailableActions)),
	}
	response.Character.JobName = h.jobName(c.JobID)
	if c.OldJobID != "" {
		response.Character.OldJobName = h.jobName(c.OldJobID)
	}
	header := character.NewStatusHeader(c, character.HeldItems{}, nil)
	if h.statusHeader != nil {
		if header, err = h.statusHeader.StatusHeader(ctx, c); err != nil {
			return PlayerContextResponse{}, err
		}
	}
	response.Character.Held, response.Character.Attack, response.Character.Defense, response.Character.Agility = header.Held, header.Attack, header.Defense, header.Agility
	for _, action := range s.OngoingActions {
		response.OngoingActions = append(response.OngoingActions, ongoingAction(action.ID, action.ActionType, ongoingActionLabel(action.ActionType), action.ExecuteAt, now))
	}
	if s.Sleeping {
		// Sleep locks are not ScheduledActions. Include pending wake recovery even
		// after the duration lock expires; waking remains an explicit command.
		response.OngoingActions = append(response.OngoingActions, ongoingAction("sleep", "home_sleep", ongoingActionLabel("home_sleep"), now.Add(max(s.SleepRemaining, 0)), now))
	}
	slices.SortFunc(response.OngoingActions, func(a, b OngoingActionSnapshot) int {
		if cmp := a.ExecuteAt.Compare(b.ExecuteAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	if err := h.composeSelectedScene(ctx, result, &response); err != nil {
		return PlayerContextResponse{}, err
	}
	return response, nil
}

const defaultOngoingActionLabel = "実行待ち"

var ongoingActionLabels = map[string]string{
	"home_sleep": "休息中",
}

func ongoingActionLabel(actionType string) string {
	if label, ok := ongoingActionLabels[actionType]; ok {
		return label
	}
	return defaultOngoingActionLabel
}

func ongoingAction(id, actionType, label string, deadline, now time.Time) OngoingActionSnapshot {
	return OngoingActionSnapshot{ID: id, ActionType: actionType, Label: label, ExecuteAt: deadline,
		RemainingSeconds: int64(math.Ceil(max(deadline.Sub(now).Seconds(), 0))), IsReady: !deadline.After(now)}
}

// Self-authored neutral placeholder; production art resolution belongs to
// #654/#729. No reference-game images are reused.
const townBackgroundPlaceholder = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 400"><path fill="#dbeafe" d="M0 0h800v400H0z"/><path fill="#bbf7d0" d="M0 260h800v140H0z"/><path fill="#e2e8f0" d="M300 400l60-180h80l60 180z"/><path fill="#94a3b8" d="M100 180h150v100H100zm450 0h150v100H550z"/><path fill="#64748b" d="M80 180l95-70 95 70zm450 0l95-70 95 70z"/></svg>`
