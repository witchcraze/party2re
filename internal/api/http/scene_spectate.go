package http

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
)

// SpectateSceneData is a spectated room: the run once it started, else the
// waiting room. にげる is scene_back.
type SpectateSceneData struct {
	Parent     string             `json:"parent"`
	RoomID     string             `json:"room_id"`
	Name       string             `json:"name"`
	Run        *SpectatedRunView  `json:"run,omitempty"`
	Lobby      *SpectatedRunView  `json:"lobby,omitempty"`
	Operations []RunOperationView `json:"operations"`

	title string
	// log is the spectator's room log, which the scene shows as place_log.
	log []PlaceLogEntry
}

// SpectatedRunView carries the room's roster from a spectator's perspective.
// A waiting room has no RunID and stands at round 0.
type SpectatedRunView struct {
	RunID     string         `json:"run_id,omitempty"`
	StageID   string         `json:"stage_id"`
	StageName string         `json:"stage_name,omitempty"`
	Round     int            `json:"round"`
	Speed     int            `json:"speed"`
	Actors    []RunActorView `json:"actors"`
	Boxes     []RunBoxView   `json:"boxes"`
	RunRoomFacts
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
func WithSpectating(rooms runhost.Spectating) Option {
	return func(h *Handler) {
		h.spectatedRooms = rooms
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
	if err := h.spectatedRooms.AdmitSpectator(ctx, p.RoomID, p.Password); err != nil {
		return spectateResult{}, err
	}
	observed, err := h.playerContext.Confine(ctx, owner, actor, "spectate", playercontext.Subject{Kind: "room", ID: p.RoomID})
	if err != nil {
		return spectateResult{}, err
	}
	h.leavePlace(ctx, actor)
	result := spectateResult{Selection: observed.Selection}
	if room, ok := observed.SubjectView.(*runhost.Spectation); ok {
		result.Message = room.Name + "を見学します"
	}
	return result, nil
}

// ObserveSpectatedRoom supplies the public view that establishes availability.
func ObserveSpectatedRoom(rooms runhost.Spectating) func(context.Context, string, string) (any, error) {
	return func(ctx context.Context, actor, roomID string) (any, error) {
		room, err := rooms.SpectateRoom(ctx, actor, roomID)
		if err != nil || room == nil {
			return nil, err
		}
		return room, nil
	}
}

func (h *Handler) spectatedRoom(ctx context.Context, actor, roomID string, room *runhost.Spectation) (*SpectateSceneData, error) {
	data := &SpectateSceneData{Parent: "quest", RoomID: roomID, Name: room.Name, Operations: []RunOperationView{},
		title: cmp.Or(runTitle(room.Room, room.Round), room.Name)}
	if room.RunID != "" {
		data.Run, data.log = h.spectatedRunView(room), runLogEntries(room.Log)
		for _, o := range room.Choices {
			data.Operations = append(data.Operations, runOperationView(o))
		}
		return data, nil
	}
	data.Lobby = h.spectatedRunView(room)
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
	actors, _ := runActorViews(run.Actors, "")
	view := &SpectatedRunView{RunID: run.RunID, StageID: run.StageID, Round: run.Round, Speed: run.Speed, Actors: actors, Boxes: []RunBoxView{},
		RunRoomFacts: runRoomFacts(run.Mode, run.Field, run.Room)}
	for _, kind := range h.questRuns {
		if kind.Kind == run.Kind && kind.StageName != nil {
			view.StageName = kind.StageName(run.StageID)
			break
		}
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
		if h.spectatedRooms == nil {
			return placelog.Place{}, errSceneNotConfigured
		}
		room, err := h.spectatedRooms.SpectateRoom(ctx, r.Snapshot.Character.ID, roomID)
		if err != nil {
			return placelog.Place{}, err
		}
		if room == nil || room.RunID == "" {
			return placelog.Place{Kind: placelog.KindQuestRoom, ID: roomID}, nil
		}
		return placelog.Place{Kind: placeKindRunRoom, ID: roomID}, nil
	},
	read: func(h *Handler, ctx context.Context, r playercontext.Result) (any, error) {
		room, ok := r.Navigation.SubjectView.(*runhost.Spectation)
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
	case errors.Is(err, runhost.ErrNotFound), errors.Is(err, playercontext.ErrSelectionNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "SPECTATE_ROOM_NOT_FOUND", Message: "見学しようとしたクエストは、解散してしまったようです"}
	case errors.Is(err, runhost.ErrSpectatorsNotAllowed):
		return http.StatusForbidden, ErrorDetail{Code: "SPECTATE_NOT_ALLOWED", Message: "このクエストの見学はできません"}
	case errors.Is(err, runhost.ErrInvalidPassword):
		return http.StatusForbidden, ErrorDetail{Code: "SPECTATE_PASSWORD_MISMATCH", Message: "見学するための合言葉が違います"}
	}
	return navigationRejection(err)
}
