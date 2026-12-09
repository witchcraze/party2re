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

// questRunRow enters the quest list and finds the in-progress row whose room
// ID or unique name is room.
func (a *scenarioApp) questRunRow(token, characterID, room string) (scenarioContext, questRunRow) {
	a.t.Helper()
	quest := a.enter(token, characterID, a.context(token, characterID), "quest")
	runs := sceneData[struct {
		Runs []questRunRow `json:"runs"`
	}](a.t, quest).Runs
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
