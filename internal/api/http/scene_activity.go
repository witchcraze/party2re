package http

import (
	"context"
	"fmt"
	"slices"

	"github.com/witchcraze/party2re/internal/playercontext"
)

// ActivitySceneData retains owned facts and authorized feature projections;
// private game facts remain masked by the owning service.
type ActivitySceneData struct {
	Activities []playercontext.Activity `json:"activities"`
	Casino     *CasinoRoomSceneData     `json:"casino,omitempty"`
	Run        *RunSceneData            `json:"run,omitempty"`
	PvP        *MatchRoomView           `json:"pvp,omitempty"`
	GvG        *MatchRoomView           `json:"gvg,omitempty"`
}

// MatchRoomView is the member's PvP or GvG waiting room, with members shown as
// in the match's run.
type MatchRoomView struct {
	RoomName   string         `json:"room_name"`
	TargetWins int            `json:"target_wins"`
	Actors     []RunActorView `json:"actors"`
}

func newMatchRoomView(room *playercontext.MatchRoom) *MatchRoomView {
	if room == nil {
		return nil
	}
	view := &MatchRoomView{RoomName: room.Name, TargetWins: room.TargetWins, Actors: []RunActorView{}}
	for _, a := range room.Actors {
		view.Actors = append(view.Actors, runActorView(a))
	}
	return view
}

var activitySceneTitles = map[string]string{
	"sleep":             "休息中",
	"scheduled":         "実行待ち",
	"party":             "パーティー",
	"adventure":         "冒険",
	"pvp":               "対戦部屋",
	"gvg":               "ギルド戦",
	"challenge":         "試練",
	"casino":            "カジノ",
	"activity_conflict": "活動の状態を確認してください",
}

// matchTitle is get_header_data's title (vs_player.cgi, vs_guild.cgi:24–27).
func matchTitle(roomName string, targetWins, round int) string {
	return fmt.Sprintf("%s(%d先勝) %d回戦目", roomName, targetWins, round)
}

func activitySceneTitle(kind string, data ActivitySceneData) string {
	switch {
	case kind == "pvp" && data.PvP != nil:
		return matchTitle(data.PvP.RoomName, data.PvP.TargetWins, 0)
	case kind == "gvg" && data.GvG != nil:
		return matchTitle(data.GvG.RoomName, data.GvG.TargetWins, 0)
	case kind == "adventure" && data.Run != nil:
		match := data.Run.PvP
		if match == nil {
			match = data.Run.GvG
		}
		if match != nil {
			return matchTitle(match.RoomName, match.TargetWins, data.Run.Round)
		}
		if name := data.Run.challengeStageName; name != "" {
			return fmt.Sprintf("%s Lv.%d", name, data.Run.Round)
		}
		if name := data.Run.sealingRoomName; name != "" {
			return name
		}
		// get_header_data's title (vs_dungeon.cgi:30–35).
		if d := data.Run.Dungeon; d != nil && d.FloorName != "" {
			return fmt.Sprintf("%s 限界ターン %d/%d", d.FloorName, d.Round, d.RoundLimit)
		}
	}
	return activitySceneTitles[kind]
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
		case "pvp":
			data.PvP = newMatchRoomView(facts[i].MatchRoom)
		case "gvg":
			data.GvG = newMatchRoomView(facts[i].MatchRoom)
		}
		if err != nil {
			return true, err
		}
		facts[i].Actions = slices.DeleteFunc(facts[i].Actions, func(id string) bool { return !slices.Contains(result.AvailableActions, id) })
	}
	kind := result.Snapshot.LocationID
	scene := SceneSnapshot{Kind: "activity", LocationID: kind, Title: activitySceneTitle(kind, data), Dialogue: "現在の活動を確認してください。", Data: data, Support: SceneSupport{Observation: "details", Actions: []SceneActionSupport{}}, PlaceLog: []PlaceLogEntry{}, Members: []PlaceMember{}}
	if kind == "activity_conflict" {
		scene.Kind = "activity_conflict"
	}
	if data.Casino != nil {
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
		connected := h.actionCommands[def.ID].prepare != nil
		support := SceneActionSupport{Action: def.ID, Connected: connected, Mode: "continuation"}
		switch {
		case def.Recovery:
			support.Mode = "recovery"
		case def.ActivityKind == "":
			support.Mode, support.EntryEligible = "", true
		}
		scene.Support.Actions = append(scene.Support.Actions, support)
		if !connected {
			continue
		}
		template := make(map[string]any)
		for _, a := range facts {
			if a.Kind != def.ActivityKind {
				continue
			}
			for _, field := range []string{"room_id", "party_id", "session_id", "run_id"} {
				if slices.Contains(def.RequiredParams, field) {
					template[field] = a.ID
				}
			}
			if slices.Contains(def.RequiredParams, "expected_revision") {
				template["expected_revision"] = a.Revision
			}
			if slices.Contains(def.RequiredParams, "version") {
				template["version"] = a.Revision
			}
		}
		action, err := h.contextAction(ctx, def.ID, template, result)
		if err == nil {
			action, err = withEnums(action, data.Run.runInputEnums(def.ID))
		}
		if err != nil {
			return true, err
		}
		response.AvailableActions = append(response.AvailableActions, action)
	}
	response.Scene = scene
	return true, nil
}
