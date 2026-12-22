package http

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
)

// actionCommand separates parameter decoding from execution so invalid requests
// never reach a service. Only explicit 4xx mappings are known rejections.
type actionCommand struct {
	prepare func(json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error)
	reject  func(error) (int, ErrorDetail)
	replay  actionReplay
	// verbatim skips only the legacy stripping of string parameters: unsafe text is
	// still rejected, including the line breaks that stripping would remove.
	verbatim bool
	// credentials skips both, as the REST registration and login routes do:
	// passwords are compared byte for byte and never displayed or stored.
	credentials bool
	// callerSession passes the request's bearer credential under callerSessionKey.
	callerSession bool
}

// actionReplay recovers a committed result without action eligibility or a new wait.
type actionReplay func(context.Context, string, string, json.RawMessage) (any, error)

// ActivityRecorder records the acting character's gameplay save.
type ActivityRecorder interface {
	// Begin lets the command's SQL transactions commit the save with their changes.
	Begin(ctx context.Context, characterID string) context.Context
	// Save records it when no transaction under ctx did.
	Save(ctx context.Context, characterID string) error
}

// WithActivity records one save per command with a known outcome, as party.cgi
// ends every page with write_user, $mes rejections included (party.cgi:19-30).
func WithActivity(recorder ActivityRecorder) Option {
	return func(h *Handler) { h.activity = recorder }
}

// withActionCommand is the package-local seam for subsequent service adapters.
// Register only catalog IDs, once during Handler construction. A nil execute
// function represents an unconfigured dependency. No domain adapters are enabled
// by this common boundary alone.
func withActionCommand[P any](id string, execute func(context.Context, string, P) (any, error), reject func(error) (int, ErrorDetail)) Option {
	def, known := actionDefinition(id)
	if !known {
		panic("action command is not in the catalog: " + id)
	}
	command := actionCommand{reject: reject}
	if execute != nil {
		command.prepare = func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
			var params P
			if err := decodeActionParams(raw, def.RequiredParams, &params); err != nil {
				return nil, err
			}
			return func(ctx context.Context, _ string, actorID string, _ playercontext.Result) (any, error) {
				return execute(ctx, actorID, params)
			}, nil
		}
	}
	return func(h *Handler) {
		if h.actionCommands == nil {
			h.actionCommands = make(map[string]actionCommand)
		}
		if _, exists := h.actionCommands[id]; exists {
			panic("action command already registered: " + id)
		}
		h.actionCommands[id] = command
	}
}

// commandEcho is a successful command's place-log echo: the target display
// (names and amounts, never IDs), the outcome the command appends to the
// actor's own row ($com .=) and the facility's $npc_com reply, which
// actorFirst prefixes with the actor's name ($m) and whisper addresses both rows
// to the actor ($to_name = $m). The zero value is a private $mes outcome.
// Results embed it unexported, so it is never serialized.
type commandEcho struct {
	verb                   string         // Commands with a result-dependent verb, such as a Wishing Well stat.
	partyID                string         // The waiting lobby whose Replay records the command's scene.
	place                  placelog.Place // Overrides the current scene's place, which an activity conflict hides.
	speaker                string         // Overrides the scene NPC, such as a guild room's @<guild>.
	color                  string         // The actor's colour when the command changed it before legacy wrote the row.
	row                    string         // Replaces the whole actor row, as a callback assigning $com does.
	target, outcome, reply string
	actorFirst, whisper    bool
}

func (e commandEcho) placeEcho() commandEcho { return e }

type echoResult interface{ placeEcho() commandEcho }

// withEchoCommand registers a command whose success legacy logs as the actor's
// ＠verb>target and the NPC reply (lib/system.cgi:660-676).
func withEchoCommand[P any, R echoResult](id string, execute func(context.Context, string, P) (R, error), reject func(error) (int, ErrorDetail)) Option {
	legacyVerb(id)
	if execute == nil {
		return withActionCommand[P](id, nil, reject)
	}
	return withActionCommand(id, func(ctx context.Context, actorID string, params P) (any, error) {
		result, err := execute(ctx, actorID, params)
		if err != nil {
			return nil, err
		}
		return result, nil
	}, reject)
}

// legacyVerb renders the catalog verb of a command that writes the place log;
// a missing verb fails registration.
func legacyVerb(id string) string {
	def, _ := actionDefinition(id)
	if def.LegacyVerb == "" {
		panic("logged action has no legacy verb: " + id)
	}
	return "＠" + def.LegacyVerb
}

func actionDefinition(id string) (playercontext.ActionDefinition, bool) {
	for _, def := range playercontext.DefaultCatalog {
		if def.ID == id {
			return def, true
		}
	}
	return playercontext.ActionDefinition{}, false
}

type actionRequest struct {
	Action string          `json:"action"`
	Params json.RawMessage `json:"params"`
}

type actionFailureResponse struct {
	Success bool        `json:"success"`
	Error   ErrorDetail `json:"error"`
}

type actionSuccessResponse struct {
	Success      bool                   `json:"success"`
	Action       string                 `json:"action"` // selects the result schema in CharacterActionSuccess
	Result       any                    `json:"result"`
	Context      *PlayerContextResponse `json:"context"`
	ContextError *ErrorDetail           `json:"context_error,omitempty"`
}

type actionRejectionResponse struct {
	actionFailureResponse
	Context      *PlayerContextResponse `json:"context"`
	ContextError *ErrorDetail           `json:"context_error,omitempty"`
}

// writeActionError reports a 5xx whose cause is logged but never sent to the client.
func writeActionError(w http.ResponseWriter, status int, code, message, action string, cause error) {
	recordFailure(w, status, cause, action)
	writeActionFailure(w, status, code, message)
}

func writeActionFailure(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, actionFailureResponse{Error: ErrorDetail{Code: code, Message: message}})
}

type pvpDepartureRecoverer interface {
	RecoverCharacterDeparture(ctx context.Context, characterID string) error
	HasPendingKickWait(ctx context.Context, characterID string) (bool, error)
}

func (h *Handler) handleCharacterAction(w http.ResponseWriter, r *http.Request) {
	h.withAuthenticatedCharacter(w, r, r.PathValue("id"), func(player coreplayer.Player, char corecharacter.Character) {
		var req *actionRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		if req == nil || strings.TrimSpace(req.Action) == "" {
			writeError(w, http.StatusBadRequest, "missing action")
			return
		}
		if _, known := actionDefinition(req.Action); !known {
			writeActionFailure(w, http.StatusNotFound, "ACTION_NOT_FOUND", "Unknown action.")
			return
		}
		command := h.actionCommands[req.Action]
		if command.prepare == nil || h.playerContext == nil {
			writeActionError(w, http.StatusNotImplemented, "ACTION_NOT_IMPLEMENTED", "Action service not configured.", req.Action, errors.New("action service not configured"))
			return
		}
		params, err := req.Params, error(nil)
		if !command.credentials {
			params, err = checkTextParams(req.Params, !command.verbatim)
		}
		var execute func(context.Context, string, string, playercontext.Result) (any, error)
		if err == nil {
			execute, err = command.prepare(params)
		}
		if err != nil {
			writeActionFailure(w, http.StatusBadRequest, "INVALID_ACTION_PARAMS", "Invalid action parameters.")
			return
		}
		if command.replay != nil {
			result, err := command.replay(r.Context(), player.ID, char.ID, params)
			if err != nil {
				if command.reject != nil {
					status, detail := command.reject(err)
					if status >= 400 && status < 500 {
						h.writeActionRejection(w, r, player.ID, char.ID, req.Action, status, detail)
						return
					}
					if status == http.StatusNotImplemented {
						writeActionError(w, http.StatusNotImplemented, "ACTION_NOT_IMPLEMENTED", cmp.Or(detail.Message, "Action service not configured."), req.Action, err)
						return
					}
				}
				if errors.Is(err, errSceneNotConfigured) {
					writeActionError(w, http.StatusNotImplemented, "ACTION_NOT_IMPLEMENTED", "Action service not configured.", req.Action, err)
					return
				}
				writeActionError(w, http.StatusInternalServerError, "ACTION_PREFLIGHT_FAILED", "Unable to recover the owned command receipt.", req.Action, err)
				return
			}
			if result != nil {
				h.writeActionSuccess(w, r, player.ID, char.ID, req.Action, result)
				return
			}
		}
		if h.casino != nil {
			if err := h.casino.RecoverCharacterDeparture(r.Context(), char.ID); err != nil {
				writeActionError(w, http.StatusInternalServerError, "ACTION_PREFLIGHT_FAILED", "Unable to verify current action eligibility.", req.Action, err)
				return
			}
		}
		if rec, ok := h.pvp.(pvpDepartureRecoverer); ok {
			if err := rec.RecoverCharacterDeparture(r.Context(), char.ID); err != nil {
				writeActionError(w, http.StatusInternalServerError, "ACTION_PREFLIGHT_FAILED", "Unable to verify current action eligibility.", req.Action, err)
				return
			}
		}
		current, err := h.playerContext.Query(r.Context(), char.ID, player.ID)
		if errors.Is(err, casino.ErrDepartureRecovery) && h.casino != nil {
			// A concurrent kick can claim this character's departure after the
			// recovery above; commands recover it, observations never do.
			if err = h.casino.RecoverCharacterDeparture(r.Context(), char.ID); err == nil {
				current, err = h.playerContext.Query(r.Context(), char.ID, player.ID)
			}
		}
		if err == nil {
			if rec, ok := h.pvp.(pvpDepartureRecoverer); ok {
				if pendingKick, penErr := rec.HasPendingKickWait(r.Context(), char.ID); penErr != nil {
					writeActionError(w, http.StatusInternalServerError, "ACTION_PREFLIGHT_FAILED", "Unable to verify current action eligibility.", req.Action, penErr)
					return
				} else if pendingKick {
					if err = rec.RecoverCharacterDeparture(r.Context(), char.ID); err == nil {
						current, err = h.playerContext.Query(r.Context(), char.ID, player.ID)
					}
				}
			}
		}
		if err != nil {
			if errors.Is(err, playercontext.ErrNavigationForbidden) {
				writeError(w, http.StatusForbidden, "navigation actor is not owned")
				return
			}
			writeActionError(w, http.StatusInternalServerError, "ACTION_PREFLIGHT_FAILED", "Unable to verify current action eligibility.", req.Action, err)
			return
		}
		visit, err := h.refreshPlaceMember(r.Context(), current)
		if err != nil {
			writeActionError(w, http.StatusInternalServerError, "ACTION_PREFLIGHT_FAILED", "Unable to refresh the place member list.", req.Action, err)
			return
		}
		def, _ := actionDefinition(req.Action)
		// Legacy rejects every registered action while $m{wt} runs (lib/system.cgi:641-644).
		if current.Snapshot.ActionWait > 0 && !(playercontext.ActionWaitGate{}).Allows(def, &current.Snapshot) {
			h.writeActionRejection(w, r, player.ID, char.ID, req.Action, http.StatusConflict, ErrorDetail{Code: "ACTION_WAIT", Message: "次の行動まで少しお待ちください。"})
			return
		}
		// A premature Wake reaches the service for its recognized rejection.
		// GET still offers Wake only when recovery is ready; an awake actor
		// remains subject to entry eligibility.
		earlyWake := def.RequiresWake && current.Snapshot.SleepRemaining > 0
		if !earlyWake && !slices.Contains(current.AvailableActions, req.Action) {
			h.writeActionRejection(w, r, player.ID, char.ID, req.Action, http.StatusConflict, ErrorDetail{Code: "ACTION_UNAVAILABLE", Message: "Action is currently unavailable."})
			return
		}
		if !matchesBoundParams(params, h.boundParams(current)[req.Action]) {
			h.writeActionRejection(w, r, player.ID, char.ID, req.Action, http.StatusConflict, ErrorDetail{Code: "ACTION_UNAVAILABLE", Message: "Action is unavailable for the current selection."})
			return
		}
		if !current.Snapshot.AllowsSleepRecovery(def, current.Snapshot.LocationID) {
			message, err := h.sleepingCharacterMessage(r.Context(), char.ID)
			if err != nil {
				writeActionError(w, http.StatusInternalServerError, "ACTION_PREFLIGHT_FAILED", "Unable to verify current sleep state.", req.Action, err)
				return
			}
			if message != "" {
				h.writeActionRejection(w, r, player.ID, char.ID, req.Action, http.StatusConflict, ErrorDetail{Code: "ACTION_SLEEPING", Message: message})
				return
			}
		}
		// Claim the wait atomically before running, so concurrent commands cannot
		// all pass the read-only check above.
		var claim playercontext.ActionWaitClaim
		// The park answers ＠しらべる>@町娘 through ＠はなす, a logged reply that waits.
		npc := h.sceneAdapters[current.Snapshot.LocationID].npc
		loggedInspect := req.Action == "npc_inspect" && npc != nil && len(npc.inspectWords) > 0
		pace := playercontext.ActionPace(def, current.Snapshot)
		if playercontext.StartsActionWait(def) || loggedInspect || pace > 0 {
			var claimed bool
			claim, claimed, err = h.playerContext.ClaimActionWait(r.Context(), char.ID, pace)
			if err != nil {
				writeActionError(w, http.StatusInternalServerError, "ACTION_PREFLIGHT_FAILED", "Unable to verify the action wait.", req.Action, err)
				return
			}
			if !claimed {
				h.writeActionRejection(w, r, player.ID, char.ID, req.Action, http.StatusConflict, ErrorDetail{Code: "ACTION_WAIT", Message: "次の行動まで少しお待ちください。"})
				return
			}
		}
		// Preflight writes are not the command's, so they must not commit its save.
		if h.activity != nil {
			visit = h.activity.Begin(visit, char.ID)
			r = r.WithContext(visit)
		}
		execCtx := visit
		if command.callerSession {
			execCtx = context.WithValue(visit, callerSessionKey{}, sessionIDFromRequest(r))
		}
		result, err := execute(execCtx, player.ID, char.ID, current)
		if err != nil {
			// Rejected and unknown outcomes never keep the wait.
			if releaseErr := claim.Release(r.Context()); releaseErr != nil {
				slog.WarnContext(r.Context(), "action wait not released", slog.String("action", req.Action), slog.String("error", releaseErr.Error()))
			}
			if command.reject != nil {
				status, detail := command.reject(err)
				if status >= 400 && status < 500 {
					h.writeActionRejection(w, r, player.ID, char.ID, req.Action, status, detail)
					return
				}
				if status == http.StatusNotImplemented {
					writeActionError(w, http.StatusNotImplemented, "ACTION_NOT_IMPLEMENTED", cmp.Or(detail.Message, "Action service not configured."), req.Action, err)
					return
				}
			}
			if errors.Is(err, errSceneNotConfigured) {
				writeActionError(w, http.StatusNotImplemented, "ACTION_NOT_IMPLEMENTED", "Action service not configured.", req.Action, err)
				return
			}
			if errors.Is(err, runhost.ErrBusy) && !errors.Is(err, runhost.ErrRecovery) {
				h.writeActionRejection(w, r, player.ID, char.ID, req.Action, http.StatusConflict, ErrorDetail{Code: runBusyCode, Message: "A character has unfinished run work."})
				return
			}
			writeActionError(w, http.StatusInternalServerError, "EXECUTION_FAILED", "Action outcome could not be confirmed. Do not automatically retry.", req.Action, err)
			return
		}
		if echo, ok := result.(echoResult); ok && def.LegacyVerb != "" {
			if e := echo.placeEcho(); e == (commandEcho{}) {
				// A private $mes writes no log and starts no wait (lib/system.cgi:651).
				if releaseErr := claim.Release(r.Context()); releaseErr != nil {
					slog.WarnContext(r.Context(), "action wait not released", slog.String("action", req.Action), slog.String("error", releaseErr.Error()))
				}
			} else {
				row := e.row
				if row == "" {
					row = "＠" + cmp.Or(e.verb, def.LegacyVerb)
					if e.target != "" {
						row += ">" + e.target
					}
					if e.outcome != "" {
						row += " " + e.outcome
					}
				}
				current.Snapshot.Character.Color = cmp.Or(e.color, current.Snapshot.Character.Color)
				name := e.speaker
				if npc != nil {
					name = cmp.Or(name, npc.name)
				}
				name = cmp.Or(name, "＠") // legacy's default $npc_name
				reply := e.reply
				if e.actorFirst {
					reply = char.Name + reply
				}
				recipient := ""
				if e.whisper {
					recipient = char.ID
				}
				if e.place != (placelog.Place{}) {
					h.appendPlaceLog(r.Context(), e.place, current.Snapshot.Character, row, name, reply, recipient)
				} else {
					h.appendNPCLog(r.Context(), current, row, name, reply, recipient)
				}
				if e.partyID != "" {
					if err := h.recordLobbyScene(r.Context(), current, e.partyID, placelog.Place{Kind: placelog.KindQuestRoom, ID: e.partyID}); err != nil {
						slog.WarnContext(r.Context(), "lobby replay scene not recorded", slog.String("party_id", e.partyID), slog.String("error", err.Error()))
					}
				}
			}
		}
		if npc, ok := result.(NPCResult); ok && npc.Private {
			// A private $mes reply writes no log and starts no wait (lib/system.cgi:651).
			if releaseErr := claim.Release(r.Context()); releaseErr != nil {
				slog.WarnContext(r.Context(), "action wait not released", slog.String("action", req.Action), slog.String("error", releaseErr.Error()))
			}
		}
		h.writeActionSuccess(w, r, player.ID, char.ID, req.Action, result)
	})
}

// matchesBoundParams reports whether every submitted input the scene fixes
// carries the fixed value, as the offered schema constants require.
func matchesBoundParams(raw json.RawMessage, bound map[string]any) bool {
	var fields map[string]any
	if len(bound) == 0 || len(raw) == 0 || json.Unmarshal(raw, &fields) != nil {
		return true // prepare already rejected malformed params
	}
	for name, want := range bound {
		if got, submitted := fields[name]; submitted && got != want {
			return false
		}
	}
	return true
}

func (h *Handler) writeActionRejection(w http.ResponseWriter, r *http.Request, playerID, charID, action string, status int, detail ErrorDetail) {
	if !detail.unsaved && !h.saveActivity(w, r, charID, action) {
		return
	}
	observation, refreshError := h.refreshActionContext(r, playerID, charID, action)
	writeJSON(w, status, actionRejectionResponse{actionFailureResponse: actionFailureResponse{Error: detail}, Context: observation, ContextError: refreshError})
}

func (h *Handler) writeActionSuccess(w http.ResponseWriter, r *http.Request, playerID, charID, action string, result any) {
	if !h.saveActivity(w, r, charID, action) {
		return
	}
	observation, refreshError := h.refreshActionContext(r, playerID, charID, action)
	writeJSON(w, http.StatusOK, actionSuccessResponse{Success: true, Action: action, Result: result, Context: observation, ContextError: refreshError})
}

// saveActivity reports an unrecorded save as an unknown outcome, never as success.
func (h *Handler) saveActivity(w http.ResponseWriter, r *http.Request, charID, action string) bool {
	if h.activity == nil {
		return true
	}
	if err := h.activity.Save(r.Context(), charID); err != nil {
		writeActionError(w, http.StatusInternalServerError, "EXECUTION_FAILED", "Action outcome could not be confirmed. Do not automatically retry.", action, err)
		return false
	}
	return true
}

func (h *Handler) refreshActionContext(r *http.Request, playerID, charID, action string) (*PlayerContextResponse, *ErrorDetail) {
	ctx := r.Context()
	failure := &ErrorDetail{Code: "CONTEXT_REFRESH_FAILED", Message: "状態を再取得してください。操作を再送しないでください。"}
	result, err := h.playerContext.Query(ctx, charID, playerID)
	if err != nil {
		if h.logger != nil {
			h.logger.Error(ctx, "http.action.context_refresh", err, slog.String("action", action), slog.String("character_id", charID))
		}
		return nil, failure
	}
	observation, err := h.playerContextResponse(ctx, offeredTo(r, result), time.Now().UTC())
	if err != nil {
		if h.logger != nil {
			h.logger.Error(ctx, "http.action.context_refresh", err, slog.String("action", action), slog.String("character_id", charID))
		}
		return nil, failure
	}
	return &observation, nil
}
