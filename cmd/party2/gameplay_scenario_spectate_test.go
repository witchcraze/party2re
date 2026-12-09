package main

import (
	"net/http"
	"slices"
)

type questRunRow struct {
	RoomID          string `json:"room_id"`
	Name            string `json:"name"`
	AllowSpectators bool   `json:"allow_spectators"`
	HasPassword     bool   `json:"has_password"`
}

// spectateQuestRow is ＠けんがく from the in-progress quest row whose room ID
// or unique name is room (quest.cgi:154–163,1109–1156): a wrong 合言葉 is
// refused, the right one enters.
func (a *scenarioApp) spectateQuestRow(token, characterID, room, password string) {
	a.t.Helper()
	quest := a.enter(token, characterID, a.context(token, characterID), "quest")
	runs := sceneData[struct {
		Runs []questRunRow `json:"runs"`
	}](a.t, quest).Runs
	i := slices.IndexFunc(runs, func(r questRunRow) bool { return r.RoomID == room || r.Name == room })
	if i < 0 || !runs[i].AllowSpectators || runs[i].HasPassword != (password != "") {
		a.t.Fatalf("quest row of %s: %+v", room, runs)
	}
	roomID := runs[i].RoomID
	if password != "" {
		if wrong := a.offered(token, characterID, quest, "run_spectate", map[string]any{"room_id": roomID, "password": "wrong"}, http.StatusForbidden); wrong.Error.Code != "SPECTATE_PASSWORD_MISMATCH" {
			a.t.Fatalf("wrong 合言葉: %+v", wrong.Error)
		}
	}
	a.offered(token, characterID, quest, "run_spectate", map[string]any{"room_id": roomID, "password": password}, http.StatusOK)
}
