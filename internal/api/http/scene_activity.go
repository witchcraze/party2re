package http

import (
	"context"
	"fmt"
	"slices"

	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
)

// ActivitySceneData retains owned facts and authorized feature projections;
// private game facts remain masked by the owning service.
type ActivitySceneData struct {
	Activities []playercontext.Activity `json:"activities"`
	Casino     *CasinoRoomSceneData     `json:"casino,omitempty"`
	Run        *RunSceneData            `json:"run,omitempty"`
	Party      *MatchRoomView           `json:"party,omitempty"`
	PvP        *MatchRoomView           `json:"pvp,omitempty"`
	GvG        *MatchRoomView           `json:"gvg,omitempty"`
}

// MatchRoomView is the member's waiting Party, PvP or GvG room, with members
// shown as in the room's run.
type MatchRoomView struct {
	RoomName     string           `json:"room_name"`
	Mode         string           `json:"mode,omitempty"`
	TargetWins   int              `json:"target_wins,omitempty"`
	Actors       []RunActorView   `json:"actors"`
	SelfVitality *RunVitalityView `json:"self_vitality,omitempty"`
	// KickTargets are the other members, for きっく.
	KickTargets []casino.KickTarget `json:"kick_targets"`

	title, background string
}

func (h *Handler) matchRoomView(ctx context.Context, room *playercontext.MatchRoom, viewerID string) (*MatchRoomView, error) {
	if room == nil {
		return nil, nil
	}
	actors, self, err := h.runActorViews(ctx, room.Actors, viewerID)
	if err != nil {
		return nil, err
	}
	targets := []casino.KickTarget{}
	for _, a := range actors {
		if a.ID != viewerID {
			targets = append(targets, casino.KickTarget{CharacterID: a.ID, Name: a.Name})
		}
	}
	return &MatchRoomView{RoomName: room.Name, Mode: room.Mode, TargetWins: room.TargetWins, Actors: actors, SelfVitality: self, KickTargets: targets,
		title: runTitle(room.Room, 0), background: runBackground(room.Room, runhost.ObservedField{})}, nil
}

var activitySceneTitles = map[string]string{
	"sleep":             "休息中",
	"party":             "パーティー",
	"adventure":         "冒険",
	"pvp":               "対戦部屋",
	"gvg":               "ギルド戦",
	"casino":            "カジノ",
	"activity_conflict": "活動の状態を確認してください",
}

// matchTitle is get_header_data's title (vs_player.cgi, vs_guild.cgi:24–27).
func matchTitle(roomName string, targetWins, round int) string {
	return fmt.Sprintf("%s(%d先勝) %d回戦目", roomName, targetWins, round)
}

func activitySceneTitle(kind string, data ActivitySceneData) string {
	switch {
	case kind == "party" && data.Party != nil && data.Party.title != "":
		return data.Party.title
	case kind == "pvp" && data.PvP != nil:
		return matchTitle(data.PvP.RoomName, data.PvP.TargetWins, 0)
	case kind == "gvg" && data.GvG != nil:
		return matchTitle(data.GvG.RoomName, data.GvG.TargetWins, 0)
	case kind == "adventure" && data.Run != nil && data.Run.title != "":
		return data.Run.title
	case kind == "casino" && data.Casino != nil:
		return casinoRoomTitle(data.Casino.View.Room)
	}
	return activitySceneTitles[kind]
}

// activityBackground is the asset ID of the picture behind the activity;
// sleep has none.
func activityBackground(kind string, data ActivitySceneData) string {
	if kind == "casino" {
		return facilityLooks["casino"].background
	}
	if kind == "adventure" && data.Run != nil {
		return data.Run.background
	}
	if room := map[string]*MatchRoomView{"party": data.Party, "pvp": data.PvP, "gvg": data.GvG}[kind]; room != nil {
		return room.background
	}
	return ""
}

func (h *Handler) composeActivityScene(ctx context.Context, result playercontext.Result, response *PlayerContextResponse) (bool, error) {
	facts := result.Snapshot.ActiveActivities()
	if len(facts) == 0 {
		return false, nil
	}
	data := ActivitySceneData{Activities: facts}
	for i := range facts {
		var err error
		switch facts[i].Kind {
		case "casino":
			data.Casino, err = h.casinoActivityData(ctx, result, facts[i])
		case "adventure":
			data.Run, err = h.runActivityData(ctx, result)
		case "party":
			data.Party, err = h.matchRoomView(ctx, facts[i].MatchRoom, result.Snapshot.Character.ID)
		case "pvp":
			data.PvP, err = h.matchRoomView(ctx, facts[i].MatchRoom, result.Snapshot.Character.ID)
		case "gvg":
			data.GvG, err = h.matchRoomView(ctx, facts[i].MatchRoom, result.Snapshot.Character.ID)
		}
		if err != nil {
			return true, err
		}
		facts[i].Actions = slices.DeleteFunc(facts[i].Actions, func(id string) bool { return !slices.Contains(result.AvailableActions, id) })
	}
	kind := result.Snapshot.LocationID
	if _, named := activitySceneTitles[kind]; !named {
		return true, fmt.Errorf("activity location %q has no scene", kind)
	}
	scene := SceneSnapshot{Kind: "activity", LocationID: kind, Title: activitySceneTitle(kind, data), Bgimg: activityBackground(kind, data), Data: data, Support: SceneSupport{Observation: "details", Actions: []SceneActionSupport{}}, PlaceLog: []PlaceLogEntry{}, Members: []PlaceMember{}}
	if kind == "activity_conflict" {
		scene.Kind = "activity_conflict"
	}
	if _, waiting := waitingRoom(result); data.Casino != nil || waiting && data.Run == nil {
		var err error
		if scene.PlaceLog, err = h.readPlaceLog(ctx, result); err != nil {
			return true, err
		}
	}
	if data.Run != nil {
		scene.PlaceLog = data.Run.log
	}
	for _, def := range playercontext.DefaultCatalog {
		// Top-level actions are eligible here only when exempt or admitted by the activity.
		if !slices.Contains(result.AvailableActions, def.ID) {
			continue
		}
		support := SceneActionSupport{Action: def.ID, Mode: "continuation"}
		switch {
		case def.Recovery:
			support.Mode = "recovery"
		case def.ActivityKind == "":
			support.Mode, support.EntryEligible = "", true
		}
		scene.Support.Actions = append(scene.Support.Actions, support)
		template := make(map[string]any)
		for _, a := range facts {
			if a.Kind == def.ActivityKind {
				template = activityTemplate(def, a)
			}
		}
		action, err := h.contextAction(ctx, def.ID, template, result)
		if err == nil {
			action, err = data.Run.narrowInputs(action)
		}
		if err != nil {
			return true, err
		}
		action.Waits = action.Waits || data.Run.holds(def.ID)
		response.AvailableActions = append(response.AvailableActions, action)
	}
	response.Scene = scene
	return true, nil
}

// pacedByRun are the commands the run host refuses with runhost.ErrCooldown until
// the actor's interval has passed.
var pacedByRun = []string{"run_operation", "run_chest", "run_exit", "place_whisper", "place_screenshot"}

// holds reports whether the observed run refuses a command for now.
func (d *RunSceneData) holds(action string) bool {
	return d != nil && d.ServerTime.Before(d.ReadyAt) && slices.Contains(pacedByRun, action)
}

// activityTemplate fixes a continuation command's inputs to the observed activity.
func activityTemplate(def playercontext.ActionDefinition, a playercontext.Activity) map[string]any {
	template := make(map[string]any)
	for field, value := range map[string]any{"room_id": a.ID, "party_id": a.ID, "session_id": a.ID, "run_id": a.ID, "expected_revision": a.Revision, "version": a.Revision} {
		if slices.Contains(def.RequiredParams, field) {
			template[field] = value
		}
	}
	return template
}
