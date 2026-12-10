package http

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
)

// RoomSpectating is the run hosts' spectator port (legacy ＠けんがく).
type RoomSpectating interface {
	AdmitSpectator(ctx context.Context, roomID, password string) error
	SpectateRoom(ctx context.Context, spectator, roomID string) (*runhost.Spectation, error)
}

// LobbySpectating is the waiting lobbies' spectator port.
type LobbySpectating interface {
	AdmitSpectator(ctx context.Context, lobbyID, password string) error
	SpectateLobby(ctx context.Context, lobbyID string) (*party.PartySummary, error)
}

// SpectateSceneData is a spectated room: the run once it started, else the
// waiting lobby. にげる is scene_back.
type SpectateSceneData struct {
	Parent     string              `json:"parent"`
	RoomID     string              `json:"room_id"`
	Name       string              `json:"name"`
	Run        *SpectatedRunView   `json:"run,omitempty"`
	Lobby      *party.PartySummary `json:"lobby,omitempty"`
	Operations []RunOperationView  `json:"operations"`

	title string
	// log is the spectator's room log, which the scene shows as place_log.
	log []PlaceLogEntry
}

// SpectatedRunView carries what every member sees, never a ledger or timing.
type SpectatedRunView struct {
	RunID     string         `json:"run_id"`
	StageID   string         `json:"stage_id"`
	StageName string         `json:"stage_name,omitempty"`
	Mode      string         `json:"mode,omitempty"`
	Round     int            `json:"round"`
	Speed     int            `json:"speed"`
	Actors    []RunActorView `json:"actors"`
	Boxes     []RunBoxView   `json:"boxes"`
}

type spectateParams struct {
	RoomID   string `json:"room_id"`
	Password string `json:"password"`
}

type spectateResult struct {
	Message   string                  `json:"message"`
	Selection playercontext.Selection `json:"selection"`
}

// WithSpectating connects ＠けんがく: run_spectate from the quest scene and the
// confined spectate scene it enters.
func WithSpectating(runs RoomSpectating, lobbies LobbySpectating) Option {
	return func(h *Handler) {
		h.spectatedRuns, h.spectatedLobbies = runs, lobbies
		def, known := actionDefinition("run_spectate")
		if !known {
			panic("action command is not in the catalog: run_spectate")
		}
		if h.actionCommands == nil {
			h.actionCommands = make(map[string]actionCommand)
		}
		h.actionCommands["run_spectate"] = actionCommand{reject: spectateRejection, prepare: func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
			var p spectateParams
			if err := decodeActionParams(raw, def.RequiredParams, &p); err != nil {
				return nil, err
			}
			return func(ctx context.Context, owner, actor string, _ playercontext.Result) (any, error) {
				return h.spectate(ctx, owner, actor, p)
			}, nil
		}}
	}
}

// spectate checks the room's visitor flag and password, then moves the actor
// into it; the room itself never changes (quest.cgi:1109–1156).
func (h *Handler) spectate(ctx context.Context, owner, actor string, p spectateParams) (spectateResult, error) {
	if h.playerContext == nil || !h.playerContext.NavigationConfigured() {
		return spectateResult{}, errSceneNotConfigured
	}
	// A started lobby's run supersedes the lobby, so the run decides first.
	err := h.spectatedRuns.AdmitSpectator(ctx, p.RoomID, p.Password)
	if errors.Is(err, runhost.ErrNotFound) {
		err = h.spectatedLobbies.AdmitSpectator(ctx, p.RoomID, p.Password)
	}
	if err != nil {
		return spectateResult{}, err
	}
	observed, err := h.playerContext.Confine(ctx, owner, actor, "spectate", playercontext.Subject{Kind: "room", ID: p.RoomID})
	if err != nil {
		return spectateResult{}, err
	}
	h.leavePlace(ctx, actor)
	result := spectateResult{Selection: observed.Selection}
	if room, ok := observed.SubjectView.(spectatedRoomObservation); ok {
		result.Message = room.name + "を見学します"
	}
	return result, nil
}

type spectatedRoomObservation struct {
	name  string
	run   *runhost.Spectation
	lobby *party.PartySummary
}

// ObserveSpectatedRoom supplies the public view that establishes availability.
func ObserveSpectatedRoom(runs RoomSpectating, lobbies LobbySpectating) func(context.Context, string, string) (any, error) {
	return func(ctx context.Context, actor, roomID string) (any, error) {
		run, err := runs.SpectateRoom(ctx, actor, roomID)
		if err != nil {
			return nil, err
		}
		if run != nil {
			return spectatedRoomObservation{name: run.Name, run: run}, nil
		}
		lobby, err := lobbies.SpectateLobby(ctx, roomID)
		if errors.Is(err, party.ErrNotFound) {
			return nil, nil
		}
		if err != nil || lobby == nil {
			return nil, err
		}
		return spectatedRoomObservation{name: lobby.Name, lobby: lobby}, nil
	}
}

func (h *Handler) spectatedRoom(ctx context.Context, actor, roomID string, room spectatedRoomObservation) (*SpectateSceneData, error) {
	data := &SpectateSceneData{Parent: "quest", RoomID: roomID, Name: room.name, title: room.name, Operations: []RunOperationView{}}
	run := room.run
	if run != nil {
		data.title, data.log = cmp.Or(runTitle(run.Room, run.Round), room.name), runLogEntries(run.Log)
		data.Run = h.spectatedRunView(run)
		for _, o := range run.Choices {
			data.Operations = append(data.Operations, RunOperationView{Operation: o.Action, Name: o.Name, Kind: string(o.Kind), MPCost: o.MPCost, Submittable: o.Submittable})
		}
		return data, nil
	}
	data.Lobby = room.lobby
	if h.placeLog != nil {
		rows, err := h.placeLog.Read(ctx, placelog.Place{Kind: placelog.KindQuestRoom, ID: roomID}, actor)
		if err != nil {
			return nil, err
		}
		data.log = placeLogEntries(rows)
	}
	return data, nil
}

func (h *Handler) spectatedRunView(run *runhost.Spectation) *SpectatedRunView {
	view := &SpectatedRunView{RunID: run.RunID, StageID: run.StageID, Mode: run.Mode, Round: run.Round, Speed: run.Speed, Actors: []RunActorView{}, Boxes: []RunBoxView{}}
	for _, kind := range h.questRuns {
		if kind.Kind == run.Kind && kind.StageName != nil {
			view.StageName = kind.StageName(run.StageID)
			break
		}
	}
	for _, a := range run.Actors {
		view.Actors = append(view.Actors, runActorView(a))
	}
	for _, b := range run.Boxes {
		view.Boxes = append(view.Boxes, RunBoxView{ID: b.ID, Name: b.Name, OpenedBy: b.OpenedBy, ItemName: b.ItemName, Defeated: b.Defeated})
	}
	return view
}

var spectatorTalk = []string{"place_say", "place_whisper", "place_screenshot"}

// spectateFacility is a spectated quest room; navigation confines the actor
// to it until にげる (scene_back).
var spectateFacility = facility{
	title: "見学", commands: spectatorTalk,
	// A started run keeps the room's log; until then the waiting room keeps it.
	place: func(h *Handler, ctx context.Context, r playercontext.Result) (placelog.Place, error) {
		roomID := r.Navigation.Selection.Subject.ID
		if h.spectatedRuns == nil {
			return placelog.Place{}, errSceneNotConfigured
		}
		run, err := h.spectatedRuns.SpectateRoom(ctx, r.Snapshot.Character.ID, roomID)
		if err != nil {
			return placelog.Place{}, err
		}
		if run == nil {
			return placelog.Place{Kind: placelog.KindQuestRoom, ID: roomID}, nil
		}
		return placelog.Place{Kind: placeKindRunRoom, ID: roomID}, nil
	},
	read: func(h *Handler, ctx context.Context, r playercontext.Result) (any, error) {
		room, ok := r.Navigation.SubjectView.(spectatedRoomObservation)
		if !ok {
			return nil, errSceneNotConfigured
		}
		return h.spectatedRoom(ctx, r.Snapshot.Character.ID, r.Navigation.Selection.Subject.ID, room)
	},
	present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
		d, ok := data.(*SpectateSceneData)
		if !ok {
			return scenePresentation{}
		}
		return scenePresentation{title: &d.title, log: d.log}
	},
}

func spectateRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, runhost.ErrNotFound), errors.Is(err, party.ErrNotFound), errors.Is(err, playercontext.ErrSelectionNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "SPECTATE_ROOM_NOT_FOUND", Message: "見学しようとしたクエストは、解散してしまったようです"}
	case errors.Is(err, runhost.ErrSpectatorsNotAllowed):
		return http.StatusForbidden, ErrorDetail{Code: "SPECTATE_NOT_ALLOWED", Message: "このクエストの見学はできません"}
	case errors.Is(err, runhost.ErrInvalidPassword), errors.Is(err, party.ErrInvalidPassword):
		return http.StatusForbidden, ErrorDetail{Code: "SPECTATE_PASSWORD_MISMATCH", Message: "見学するための合言葉が違います"}
	}
	return navigationRejection(err)
}
