package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
)

type casinoSceneData struct {
	Menu struct {
		Coins int64 `json:"coins"`
	} `json:"menu"`
	Rooms []struct {
		ID           string          `json:"id"`
		SelectParams json.RawMessage `json:"select_params"`
	} `json:"rooms"`
	JoinParams json.RawMessage `json:"join_params"`
	Casino     *struct {
		Coins    int64 `json:"coins"`
		Controls struct {
			Role    string   `json:"role"`
			Actions []string `json:"actions"`
		} `json:"controls"`
	} `json:"casino"`
}

// TestGameplayScenario_CasinoDoppelRoom plays a Doppel round between two
// accounts: both buy coins, one opens a room, the other selects and joins it,
// the leader starts, both choose marks and the round settles.
func TestGameplayScenario_CasinoDoppelRoom(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	leaderToken, leader := a.register()
	childToken, child := a.register()

	// Starting gold 200G buys 10 coins at 20G each (casino.cgi ryougae).
	buyCoins := func(token, characterID string) scenarioContext {
		t.Helper()
		casino := a.enter(token, characterID, a.context(token, characterID), "casino")
		bought := a.offered(token, characterID, casino, "casino_exchange", map[string]any{"coins": 10}, http.StatusOK)
		if bought.Context.Character.Gold != 0 || sceneData[casinoSceneData](t, bought.Context).Menu.Coins != 10 {
			t.Fatalf("exchange: gold %d coins %d", bought.Context.Character.Gold, sceneData[casinoSceneData](t, bought.Context).Menu.Coins)
		}
		return bought.Context
	}
	buyCoins(leaderToken, leader)
	buyCoins(childToken, child)

	a.elapseActionWait(leader)
	lobby := a.context(leaderToken, leader)
	opened := a.offered(leaderToken, leader, lobby, "casino_room_create", map[string]any{
		"name": "s" + leader[:7], "game_type": "doppel", "speed": 18, "max_players": 2, "rate": 10, "allow_spectators": false,
	}, http.StatusOK)
	var room struct {
		RoomID string `json:"room_id"`
	}
	if err := json.Unmarshal(opened.Result, &room); err != nil || room.RoomID == "" {
		t.Fatalf("create: %s %v", opened.Result, err)
	}

	a.elapseActionWait(child)
	childLobby := a.context(childToken, child)
	childLobbyData := sceneData[casinoSceneData](t, childLobby)
	if len(childLobbyData.Rooms) != 1 || childLobbyData.Rooms[0].ID != room.RoomID {
		t.Fatalf("lobby rooms: %+v", childLobbyData.Rooms)
	}
	selected := a.command(childToken, child, "scene_select", childLobbyData.Rooms[0].SelectParams, http.StatusOK).Context
	if joinParams := sceneData[casinoSceneData](t, selected).JoinParams; string(joinParams) != `{"room_id":"`+room.RoomID+`"}` {
		t.Fatalf("selected room: %s", joinParams)
	}
	a.offered(childToken, child, selected, "casino_room_join", nil, http.StatusOK)

	// The leader's create wait still runs: starting now is rejected and changes nothing.
	waiting := a.context(leaderToken, leader)
	if w := sceneData[casinoSceneData](t, waiting).Casino; w == nil || w.Controls.Role != "leader" {
		t.Fatalf("leader room: %+v", waiting.Scene)
	}
	rejected := a.command(leaderToken, leader, "casino_room_start", map[string]any{"room_id": room.RoomID}, http.StatusConflict)
	if rc := sceneData[casinoSceneData](t, rejected.Context).Casino; rejected.Error.Code != "ACTION_WAIT" || rc == nil || len(rc.Controls.Actions) != 0 {
		t.Fatalf("start during wait: %+v", rejected)
	}
	a.elapseActionWait(leader)
	started := a.offered(leaderToken, leader, a.context(leaderToken, leader), "casino_room_start", nil, http.StatusOK).Context
	// Room commands wait the room speed, 18 s for まったり (_casino.cgi:57,114).
	if started.Character.ActionWaitMS <= 4000 || started.Character.ActionWaitMS > 18000 {
		t.Fatalf("start wait %d ms, want the room speed", started.Character.ActionWaitMS)
	}
	a.elapseActionWait(leader)
	turn := a.context(leaderToken, leader)
	marks := sceneData[casinoSceneData](t, turn).Casino.Controls.Actions
	if len(marks) != 3 {
		t.Fatalf("two players choose from three marks: %v", marks)
	}
	a.offered(leaderToken, leader, turn, "casino_room_action", map[string]any{"action": marks[0]}, http.StatusOK)
	a.elapseActionWait(child)
	childTurn := a.context(childToken, child)
	a.offered(childToken, child, childTurn, "casino_room_action", map[string]any{"action": marks[1]}, http.StatusOK)

	// No child matched the leader's mark, so the leader takes both wagers; the
	// child, left with no coins, is ejected (casino_doppel.cgi).
	settled := a.context(leaderToken, leader)
	if sc := sceneData[casinoSceneData](t, settled).Casino; sc == nil || sc.Coins != 20 {
		t.Fatalf("leader after settlement: %+v", settled.Scene)
	}
	if out := a.context(childToken, child); sceneData[casinoSceneData](t, out).Casino != nil || sceneData[casinoSceneData](t, out).Menu.Coins != 0 {
		t.Fatalf("child after settlement: %+v", out.Scene)
	}
	var total int64
	if err := a.db.QueryRowContext(context.Background(), `SELECT SUM(coins) FROM casino_accounts WHERE character_id IN (?, ?)`, leader, child).Scan(&total); err != nil || total != 20 {
		t.Fatalf("persisted coins %d: %v", total, err)
	}

	// Leaving as a participant costs one fatigue and disbands the empty room.
	a.elapseActionWait(leader)
	settled = a.context(leaderToken, leader)
	left := a.offered(leaderToken, leader, settled, "casino_room_leave", nil, http.StatusOK).Context
	if leftData := sceneData[casinoSceneData](t, left); left.Character.Tired != settled.Character.Tired+1 || leftData.Casino != nil || len(leftData.Rooms) != 0 {
		t.Fatalf("leave: tired %d->%d %+v", settled.Character.Tired, left.Character.Tired, leftData)
	}
}

func TestGameplayScenario_CasinoKickWait(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	a.configure = func(cfg *Config) {
		cfg.CasinoSpeeds = map[casino.RoomSpeed]time.Duration{casino.SpeedNormal: 40 * time.Second}
		cfg.RoomIdle.Timeout = 3 * time.Hour
	}
	a.restart()
	leaderToken, leader := a.register()
	childToken, child := a.register()

	buyCoins := func(token, characterID string) {
		t.Helper()
		casino := a.enter(token, characterID, a.context(token, characterID), "casino")
		a.offered(token, characterID, casino, "casino_exchange", map[string]any{"coins": 10}, http.StatusOK)
	}
	buyCoins(leaderToken, leader)
	buyCoins(childToken, child)

	a.elapseActionWait(leader)
	opened := a.offered(leaderToken, leader, a.context(leaderToken, leader), "casino_room_create", map[string]any{
		"name": "k" + leader[:7], "game_type": "indian", "speed": 18, "max_players": 2, "rate": 1, "allow_spectators": false,
	}, http.StatusOK)
	var room struct {
		RoomID string `json:"room_id"`
	}
	if err := json.Unmarshal(opened.Result, &room); err != nil || room.RoomID == "" {
		t.Fatalf("create: %s %v", opened.Result, err)
	}

	if ttl, err := a.valkey.Do(t.Context(), a.valkey.B().Ttl().Key(casino.DefaultCharacterKeyPrefix+leader).Build()).AsInt64(); err != nil || ttl <= 2*60*60 {
		t.Fatalf("room mapping lives %d s, %v; want the configured idle timeout", ttl, err)
	}

	a.elapseActionWait(child)
	selected := a.command(childToken, child, "scene_select", map[string]any{"target_kind": "room", "target_id": room.RoomID}, http.StatusOK).Context
	a.offered(childToken, child, selected, "casino_room_join", nil, http.StatusOK)
	a.elapseActionWait(leader)

	kicked := a.offered(leaderToken, leader, a.context(leaderToken, leader), "casino_room_kick", map[string]any{"target_character_id": child}, http.StatusOK).Context
	if kicked.Character.ActionWaitMS <= 18000 || kicked.Character.ActionWaitMS > 40000 {
		t.Fatalf("leader kick wait %d ms, want the configured room speed", kicked.Character.ActionWaitMS)
	}

	childCtx := a.context(childToken, child)
	if sceneData[casinoSceneData](t, childCtx).Casino != nil || childCtx.Character.ActionWaitMS <= 50000 {
		t.Fatalf("kicked child context: wait=%d scene=%+v", childCtx.Character.ActionWaitMS, childCtx.Scene)
	}
	rejected := a.command(childToken, child, "scene_enter", map[string]any{"destination": "town"}, http.StatusConflict)
	if rejected.Error.Code != "ACTION_WAIT" {
		t.Fatalf("expected ACTION_WAIT during kick wait, got %+v", rejected)
	}

	a.elapseActionWait(child)
	a.offered(childToken, child, a.context(childToken, child), "scene_enter", map[string]any{"destination": "town"}, http.StatusOK)
}
