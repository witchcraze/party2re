package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/witchcraze/party2re/internal/pvp"
)

// Two accounts meet in a Colosseum lobby. Only the leader's first かいし
// hands the match to the run host (vs_player.cgi:75–93); members then act with
// explicit commands, and the winning color's かいし pays the pool once
// (vs_player.cgi:94–216). Lobby creation, join and colors stay REST routes.
func TestGameplayScenario_PvPMatch(t *testing.T) {
	a := newScenarioApp(t)
	leaderToken, leader := a.register()
	rivalToken, rival := a.register()
	ctx := context.Background()
	// The leader fells the rival in one blow; the rival is the stronger
	// opponent, so the leader also earns kill_p (_battle.cgi:231–241).
	stats := `UPDATE characters SET money = 1000, mp = 0, max_mp = 0, defense = 0, hp = ?, max_hp = ?, attack = ?, agility = ? WHERE id = ?`
	if _, err := a.db.ExecContext(ctx, stats, 300, 300, 2000, 200, leader); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.ExecContext(ctx, stats, 600, 600, 700, 0, rival); err != nil {
		t.Fatal(err)
	}

	var room pvp.RoomDetail
	a.call(leaderToken, http.MethodPost, "/characters/"+leader+"/pvp/rooms", `{"name":"arena","bet":100,"max_members":2,"target_wins":1}`, http.StatusCreated, &room)
	roomID := room.Room.ID
	a.call(rivalToken, http.MethodPost, "/characters/"+rival+"/pvp/rooms/"+roomID+"/join", `{}`, http.StatusOK, nil)
	a.call(leaderToken, http.MethodPost, "/characters/"+leader+"/pvp/rooms/"+roomID+"/team", `{"team_color":"`+pvp.ColorRed+`"}`, http.StatusOK, nil)
	a.call(rivalToken, http.MethodPost, "/characters/"+rival+"/pvp/rooms/"+roomID+"/team", `{"team_color":"`+pvp.ColorBlue+`"}`, http.StatusOK, nil)
	a.elapseActionWait(leader)
	a.elapseActionWait(rival)

	// Every member is offered かいし; a member's first one is rejected unchanged.
	early := a.runCommand(rivalToken, rival, a.runContext(rivalToken, rival), "pvp_start", nil, http.StatusForbidden)
	if early.Error.Code != "PVP_NOT_LEADER" {
		t.Fatalf("member's first かいし: %+v", early.Error)
	}
	started := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "pvp_start", nil, http.StatusOK)
	run := started.Context.Scene.Data.Run
	if started.Result.Round != 1 || run == nil || run.RunID != started.Result.RunID || run.Round != 1 || run.Version != started.Result.Version || len(run.Actors) != 2 {
		t.Fatalf("handoff: %+v / %+v", started.Result, run)
	}
	runID := started.Result.RunID
	// Both colors stand, so a later かいし changes nothing (vs_player.cgi:158–161).
	if undecided := a.runCommand(rivalToken, rival, a.runContext(rivalToken, rival), "run_operation", map[string]any{"command_id": "undecided", "operation": "start"}, http.StatusUnprocessableEntity); undecided.Error.Code != "PVP_NOT_DECIDED" || undecided.Context.Scene.Data.Run.Version != started.Result.Version {
		t.Fatalf("undecided かいし: %+v", undecided)
	}

	// GET never advances the match; the rival observes the same run.
	observed := a.runContext(rivalToken, rival)
	for range 2 {
		if again := a.runContext(rivalToken, rival); again.Scene.Data.Run == nil || again.Scene.Data.Run.RunID != runID || again.Scene.Data.Run.Version != observed.Scene.Data.Run.Version {
			t.Fatalf("GET changed the run: %+v", again.Scene.Data.Run)
		}
	}

	// The leader's first かいし was its action, so the blow waits out its interval.
	a.expireRunInterval(runID, leader)
	before := a.runContext(leaderToken, leader)
	attacked := a.runCommand(leaderToken, leader, before, "run_operation", map[string]any{"command_id": "blow", "operation": "attack", "target_id": rival}, http.StatusOK)
	for _, actor := range attacked.Context.Scene.Data.Run.Actors {
		if actor.ID == rival && actor.HP > 0 {
			t.Fatalf("the blow did not fell the rival: %+v", attacked.Context.Scene.Data.Run.Actors)
		}
	}
	// A lost handoff response is resolved by resending the identical pvp_start,
	// even after later commands: it returns the original receipt and moves no gold.
	startParams := map[string]any{"room_id": roomID}
	resent := a.command(leaderToken, leader, "pvp_start", startParams, http.StatusOK)
	var r struct {
		RunID   string `json:"run_id"`
		Version int    `json:"version"`
		Round   int    `json:"round"`
	}
	if err := json.Unmarshal(resent.Result, &r); err != nil {
		t.Fatal(err)
	}
	if r.RunID != runID || r.Round != started.Result.Round || r.Version != started.Result.Version {
		t.Fatalf("resent pvp_start: %+v, want %+v", r, started.Result)
	}
	if again := a.runContext(leaderToken, leader); again.Scene.Data.Run.Version != attacked.Result.Version {
		t.Fatalf("resent pvp_start changed the run: %+v", again.Scene.Data.Run)
	}
	// Another member can neither read the leader's receipt nor start the match.
	if foreign := a.command(rivalToken, rival, "pvp_start", startParams, http.StatusConflict); foreign.Error.Code != "ACTION_UNAVAILABLE" {
		t.Fatalf("foreign pvp_start: %+v", foreign.Error)
	}

	// A command against the stale version changes nothing.
	stale := a.runCommand(rivalToken, rival, observed, "run_operation", map[string]any{"command_id": "stale", "operation": "start"}, http.StatusConflict)
	if stale.Error.Code != "RUN_CONFLICT" || stale.Context.Scene.Data.Run.Version != attacked.Result.Version {
		t.Fatalf("stale command: %+v", stale)
	}

	// SQL owns the match across a restart; the fallen rival's かいし pays red.
	a.restart()
	afterRestart := a.runContext(rivalToken, rival)
	pay := map[string]any{"command_id": "pay", "operation": "start"}
	paid := a.runCommand(rivalToken, rival, afterRestart, "run_operation", pay, http.StatusOK)
	if paid.Result.Version != attacked.Result.Version+1 {
		t.Fatalf("payout: %+v", paid.Result)
	}
	// An identical retry returns the stored receipt and pays nothing more.
	if replay := a.runCommand(rivalToken, rival, afterRestart, "run_operation", pay, http.StatusOK); replay.Result != paid.Result {
		t.Fatalf("payout replay: %+v / %+v", replay.Result, paid.Result)
	}
	var held, receipts, kills int
	if err := a.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0), COUNT(*) FROM character_pending_remittances WHERE character_id = ? AND source = 'pvp_prize'`, leader).Scan(&held, &receipts); err != nil {
		t.Fatal(err)
	}
	if err := a.db.QueryRowContext(ctx, `SELECT pvp_wins FROM characters WHERE id = ?`, leader).Scan(&kills); err != nil {
		t.Fatal(err)
	}
	a.assertRowCount(`SELECT COUNT(*) FROM character_pending_remittances WHERE character_id = ?`, rival, 0)
	if held != 200 || receipts != 1 || kills != 1 {
		t.Fatalf("prize held=%d receipts=%d kill_p=%d; want 200, 1, 1", held, receipts, kills)
	}

	for _, p := range []struct{ token, id string }{{leaderToken, leader}, {rivalToken, rival}} {
		a.expireRunInterval(runID, p.id)
		if exited := a.runCommand(p.token, p.id, a.runContext(p.token, p.id), "run_exit", map[string]any{"command_id": "exit-" + p.id}, http.StatusOK); exited.Result.Disposition != "exit" || exited.Context.Scene.Data.Run != nil {
			t.Fatalf("exit %s: %+v", p.id, exited.Result)
		}
	}
	a.assertRowCount(`SELECT COUNT(*) FROM run_enrollments WHERE run_id = ?`, runID, 0)
	// Bets stay in the paid pool; no refund after the handoff (_battle.cgi:1229–1233).
	for _, id := range []string{leader, rival} {
		var money int
		if err := a.db.QueryRowContext(ctx, `SELECT money FROM characters WHERE id = ?`, id).Scan(&money); err != nil || money != 900 {
			t.Fatalf("%s money=%d err=%v; want 900", id, money, err)
		}
	}
}
