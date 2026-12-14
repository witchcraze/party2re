package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
)

type questRunRow struct {
	// ID is a waiting room's; a run row names its room_id.
	ID              string `json:"id"`
	RoomID          string `json:"room_id"`
	Name            string `json:"name"`
	AllowSpectators bool   `json:"allow_spectators"`
	HasPassword     bool   `json:"has_password"`
}

// questRunRow opens the quest list and finds the in-progress or waiting match
// row whose room ID or unique name is room.
func (a *scenarioApp) questRunRow(token, characterID, room string) (scenarioContext, questRunRow) {
	a.t.Helper()
	quest := a.context(token, characterID)
	if quest.Scene.LocationID != "quest" {
		quest = a.enter(token, characterID, quest, "quest")
	}
	data := sceneData[struct {
		Runs         []questRunRow `json:"runs"`
		Arenas       []questRunRow `json:"arenas"`
		GuildBattles []questRunRow `json:"guild_battles"`
	}](a.t, quest)
	runs := data.Runs
	for _, waiting := range slices.Concat(data.Arenas, data.GuildBattles) {
		waiting.RoomID = waiting.ID
		runs = append(runs, waiting)
	}
	i := slices.IndexFunc(runs, func(r questRunRow) bool { return r.RoomID == room || r.Name == room })
	if i < 0 {
		a.t.Fatalf("no quest row for %s: %+v", room, runs)
	}
	return quest, runs[i]
}

// spectateQuestRow is ＠けんがく from room's 見学可 quest row
// (quest.cgi:154–163,1109–1156): a wrong 合言葉 is refused, the right one enters.
func (a *scenarioApp) spectateQuestRow(token, characterID, room, password string) {
	a.t.Helper()
	quest, row := a.questRunRow(token, characterID, room)
	if !row.AllowSpectators || row.HasPassword != (password != "") {
		a.t.Fatalf("quest row: %+v", row)
	}
	if password != "" {
		if wrong := a.offered(token, characterID, quest, "run_spectate", map[string]any{"room_id": row.RoomID, "password": "wrong"}, http.StatusForbidden); wrong.Error.Code != "SPECTATE_PASSWORD_MISMATCH" {
			a.t.Fatalf("wrong 合言葉: %+v", wrong.Error)
		}
	}
	a.offered(token, characterID, quest, "run_spectate", map[string]any{"room_id": row.RoomID, "password": password}, http.StatusOK)
}

// refuseQuestRow is ＠けんがく on room's 見学× quest row, which is refused
// (quest.cgi:154–163,1133–1135).
func (a *scenarioApp) refuseQuestRow(token, characterID, room string) {
	a.t.Helper()
	quest, row := a.questRunRow(token, characterID, room)
	if row.AllowSpectators {
		a.t.Fatalf("quest row: %+v", row)
	}
	if refused := a.offered(token, characterID, quest, "run_spectate", map[string]any{"room_id": row.RoomID}, http.StatusForbidden); refused.Error.Code != "SPECTATE_NOT_ALLOWED" {
		a.t.Fatalf("見学× room: %+v", refused.Error)
	}
}

// spectateWaitingMatch is ＠けんがく into a waiting PvP or GvG room stored under
// key: entering changes nothing, the scene shows the members' own view, and the
// spectator talks and shoots in the room (quest.cgi:1109–1156, _skill.cgi:22–31).
func (a *scenarioApp) spectateWaitingMatch(token, characterID, key, roomID, title string, members int) {
	a.t.Helper()
	stored := func() string {
		a.t.Helper()
		raw, err := a.valkey.Do(context.Background(), a.valkey.B().Get().Key(key).Build()).ToString()
		if err != nil {
			a.t.Fatal(err)
		}
		return raw
	}
	before := stored()
	a.spectateQuestRow(token, characterID, roomID, "pw")
	observed := a.runContext(token, characterID)
	view := sceneData[apihttp.SpectateSceneData](a.t, a.context(token, characterID))
	if observed.Scene.Title != title || view.Run != nil || view.Lobby == nil || len(view.Lobby.Actors) != members || !view.Lobby.Actors[0].Leader || view.Lobby.Actors[0].TeamID == "" {
		a.t.Fatalf("spectated waiting room: %q %+v", observed.Scene.Title, view.Lobby)
	}
	if after := stored(); after != before {
		a.t.Fatalf("spectating changed the room:\n%s\n%s", before, after)
	}
	a.elapseActionWait(characterID)
	a.offered(token, characterID, a.context(token, characterID), "place_say", map[string]any{"text": "from the stands"}, http.StatusOK)
	var shot apihttp.ScreenshotResult
	if err := json.Unmarshal(a.offered(token, characterID, a.context(token, characterID), "place_screenshot", nil, http.StatusOK).Result, &shot); err != nil {
		a.t.Fatal(err)
	}
	if c := shot.Photo.Capture; c.Title != title || len(c.Members) != members || c.Members[0].Color != view.Lobby.Actors[0].TeamID || len(c.Logs) == 0 || c.Logs[0].Text != "from the stands" {
		a.t.Fatalf("waiting room capture: %+v", c)
	}
}

// assertSpectatesRun checks that a waiting room's spectator continues on its run.
func (a *scenarioApp) assertSpectatesRun(token, characterID, runID string) {
	a.t.Helper()
	if view := sceneData[apihttp.SpectateSceneData](a.t, a.context(token, characterID)); view.Lobby != nil || view.Run == nil || view.Run.RunID != runID {
		a.t.Fatalf("spectator after the first かいし: %+v", view)
	}
	var log []string
	for _, row := range a.runContext(token, characterID).Scene.PlaceLog {
		log = append(log, row.Text)
	}
	if !slices.Contains(log, "from the stands") {
		a.t.Fatalf("run log lost the stands: %q", log)
	}
}
