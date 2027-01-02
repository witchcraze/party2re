package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/valkey-io/valkey-go"
	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

type failPvPRoomDelete struct {
	valkey.Client
	key string
}

func (f failPvPRoomDelete) Do(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
	if slices.Equal(cmd.Commands(), []string{"DEL", f.key}) {
		return valkeytest.MakeErrorResult(errors.New("PvP room deletion unavailable"))
	}
	return f.Client.Do(ctx, cmd)
}

func prepareMatchBattleRows(t *testing.T, a *scenarioApp, leader, rival string) func() {
	t.Helper()
	ctx := t.Context()
	if _, err := a.db.ExecContext(ctx, `UPDATE characters SET level = 20, job_level = 2, hp = max_hp - 1 WHERE id IN (?, ?)`, leader, rival); err != nil {
		t.Fatal(err)
	}
	invs, err := database.NewInventoryRepository(a.db)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := invs.FindByCharacterID(ctx, rival)
	if err != nil {
		t.Fatal(err)
	}
	bracelet, err := item.NewInstance("item-113", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.Add(bracelet); err != nil {
		t.Fatal(err)
	}
	if err := invs.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if _, err := a.db.ExecContext(ctx, `UPDATE characters SET level = 24, attack = 1 WHERE id IN (?, ?)`, leader, rival); err != nil {
			t.Fatal(err)
		}
		if err := inv.ConsumeOne(bracelet.ID); err != nil {
			t.Fatal(err)
		}
		if err := invs.Save(ctx, inv); err != nil {
			t.Fatal(err)
		}
	}
}

func assertMatchRowsPrivate(t *testing.T, responses ...json.RawMessage) {
	t.Helper()
	for _, response := range responses {
		if bytes.Contains(response, []byte(`"battle_actors"`)) || bytes.Contains(response, []byte(`"held_tool_id"`)) {
			t.Fatalf("lobby response contains private battle data: %s", response)
		}
		var result struct {
			Room    struct{ ID string }
			Members []map[string]json.RawMessage
		}
		if err := json.Unmarshal(response, &result); err != nil || result.Room.ID == "" || len(result.Members) == 0 {
			t.Fatalf("lobby response lost room or member metadata: %s (%v)", response, err)
		}
		for _, member := range result.Members {
			if len(member["character_id"]) == 0 || len(member["character_name"]) == 0 {
				t.Fatalf("lobby member lost identity: %v", member)
			}
			for _, name := range []string{"hp", "max_hp", "mp", "max_mp"} {
				if _, ok := member[name]; ok {
					t.Fatalf("lobby result exposed %s: %s", name, response)
				}
			}
		}
	}
}

func assertMatchBattleRows(t *testing.T, a *scenarioApp, runID, leader, rival string) {
	t.Helper()
	var data []byte
	if err := a.db.QueryRowContext(t.Context(), `SELECT state_json FROM runs WHERE run_id = ?`, runID).Scan(&data); err != nil {
		t.Fatal(err)
	}
	var r runhost.State
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		id         string
		hp, attack int
	}{{leader, 300, 2000}, {rival, 700, 700}} {
		row := r.Actor(want.id)
		if row == nil || row.HP != want.hp || row.MaxHP != want.hp || row.Attack != want.attack || row.ExperienceReward != 22 || row.GoldReward != 10 {
			t.Fatalf("battle row for %s after start = %+v, want HP %d, attack %d, EXP 22, gold 10", want.id, row, want.hp, want.attack)
		}
	}
}

// Two accounts meet in a Colosseum lobby. Only the leader's first かいし
// hands the match to the run host (vs_player.cgi:75–93); members then act with
// explicit commands, and the winning color's かいし pays the pool once
// (vs_player.cgi:94–216).
func TestGameplayScenario_PvPMatch(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	questRoom := questName("arena")
	leaderPlayer, leaderName, leaderToken, leader := a.registerAccountViaHTTP(true)
	rivalPlayer, _, rivalToken, rival := a.registerAccount(false)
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
	changeCharacters := prepareMatchBattleRows(t, a, leader, rival)

	// ＠とうぎじょう and ＠さんか from the quest list, then ＠ぱーてぃー in the lobby.
	created := a.offered(leaderToken, leader, a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest"), "pvp_create", map[string]any{"name": questRoom, "password": "pw", "bet": 100, "max_members": 2, "target_wins": 2}, http.StatusOK)
	var room pvp.RoomDetail
	if err := json.Unmarshal(created.Result, &room); err != nil {
		t.Fatal(err)
	}
	roomID := room.Room.ID
	joined := a.offered(rivalToken, rival, a.enter(rivalToken, rival, a.context(rivalToken, rival), "quest"), "pvp_join", map[string]any{"room_id": roomID, "password": "pw"}, http.StatusOK)
	assertMatchRowsPrivate(t, created.Result, joined.Result)
	changeCharacters()
	a.elapseActionWait(leader)
	a.elapseActionWait(rival)
	selected := a.offered(leaderToken, leader, a.context(leaderToken, leader), "pvp_team", map[string]any{"room_id": roomID, "team_color": pvp.ColorRed}, http.StatusOK)
	assertMatchRowsPrivate(t, selected.Result)
	a.offered(rivalToken, rival, a.context(rivalToken, rival), "pvp_team", map[string]any{"room_id": roomID, "team_color": pvp.ColorBlue}, http.StatusOK)
	a.elapseActionWait(leader)
	a.elapseActionWait(rival)

	// Every member is offered かいし; a member's first one is rejected unchanged.
	early := a.runCommand(rivalToken, rival, a.runContext(rivalToken, rival), "pvp_start", nil, http.StatusForbidden)
	if early.Error.Code != "PVP_NOT_LEADER" {
		t.Fatalf("member's first かいし: %+v", early.Error)
	}
	lobby := a.runContext(leaderToken, leader)
	if room := lobby.Scene.Data.PvP; lobby.Scene.Title != questRoom+"(2先勝) 0回戦目" || room == nil || len(room.Actors) != 2 || room.Actors[0].ID != leader || !room.Actors[0].Leader || room.Actors[0].TeamID != pvp.ColorRed || room.Actors[1].TeamID != pvp.ColorBlue {
		t.Fatalf("lobby: %+v", lobby.Scene)
	}
	// 見学可 is on by default, and a full room still admits a spectator.
	watcherToken, watcher := a.register()
	a.spectateWaitingMatch(watcherToken, watcher, pvp.DefaultRoomKeyPrefix+roomID, roomID, questRoom+"(2先勝) 0回戦目", 2)
	client := a.valkey
	a.valkey = failPvPRoomDelete{Client: client, key: pvp.DefaultRoomKeyPrefix + roomID}
	a.restart()
	failed := a.runCommand(leaderToken, leader, lobby, "pvp_start", nil, http.StatusInternalServerError)
	a.valkey = client
	a.restart()
	pendingRun := a.runContext(leaderToken, leader).Scene.Data.Run
	if pendingRun == nil {
		t.Fatal("PvP admission did not commit")
	}
	runID := pendingRun.RunID
	members := []struct{ token, id string }{{leaderToken, leader}, {rivalToken, rival}}
	exitMatch := func(token, id string) {
		t.Helper()
		a.expireRunInterval(runID, id)
		if exited := a.runCommand(token, id, a.runContext(token, id), "run_exit", map[string]any{"command_id": "exit-" + id}, http.StatusOK); exited.Result.Disposition != "exit" || exited.Context.Scene.Data.Run != nil {
			t.Fatalf("exit %s: %+v", id, exited.Result)
		}
	}
	for _, member := range members {
		t.Cleanup(func() {
			if !t.Failed() || runID == "" {
				return
			}
			a.resetRateLimits(member.token)
			if run := a.runContext(member.token, member.id).Scene.Data.Run; run != nil && run.RunID == runID {
				exitMatch(member.token, member.id)
			}
		})
	}
	pendingHandoff := true
	t.Cleanup(func() {
		if pendingHandoff {
			a.resetRateLimits(leaderToken)
			a.elapseActionWait(leader)
			a.runCommand(leaderToken, leader, lobby, "pvp_start", nil, http.StatusOK)
		}
	})
	if failed.Error.Code != "EXECUTION_FAILED" {
		t.Fatalf("failed post-commit publication: %+v", failed)
	}
	if foreign := a.command(rivalToken, rival, "pvp_start", map[string]any{"room_id": roomID}, http.StatusConflict); foreign.Error.Code != "ACTION_UNAVAILABLE" || foreign.Result != nil {
		t.Fatalf("foreign replay during pending handoff: %+v", foreign)
	}
	a.assertRowCount("SELECT COUNT(*) FROM pvp_room_transitions WHERE room_id = ? AND pending", roomID, 1)
	a.assertRowCount("SELECT COUNT(*) FROM pvp_character_claims WHERE room_id = ?", roomID, 2)
	deadline := a.holdActionWait(leader)
	started := a.runCommand(leaderToken, leader, lobby, "pvp_start", nil, http.StatusOK)
	if got := a.actionWaitDeadline(leader); got != deadline {
		t.Fatalf("handoff retry changed the current wait deadline from %d to %d", deadline, got)
	}
	a.elapseActionWait(leader)
	pendingHandoff = false
	assertMatchBattleRows(t, a, runID, leader, rival)
	a.assertRowCount("SELECT COUNT(*) FROM pvp_room_transitions WHERE room_id = ? AND pending", roomID, 0)
	a.assertRowCount("SELECT COUNT(*) FROM pvp_character_claims WHERE room_id = ?", roomID, 0)
	run := started.Context.Scene.Data.Run
	if started.Result.Round != 1 || run == nil || run.RunID != started.Result.RunID || run.Round != 1 || run.Version != started.Result.Version || len(run.Actors) != 2 {
		t.Fatalf("handoff: %+v / %+v", started.Result, run)
	}
	if started.Context.Scene.Title != questRoom+"(2先勝) 1回戦目" || run.PvP == nil || run.PvP.RoomName != questRoom || run.PvP.TargetWins != 2 || run.PvP.Wins == nil || len(run.PvP.Wins) != 0 {
		t.Fatalf("match header: %q / %+v", started.Context.Scene.Title, run.PvP)
	}
	// The team choices logged in the waiting room open the run's log (vs_player.cgi:57–61, _battle.cgi:20).
	var logged []string
	for _, row := range started.Context.Scene.PlaceLog {
		logged = append(logged, row.Text)
	}
	if !slices.Contains(logged, "＠ぱーてぃー>レッド レッドパーティーに加わりました。") || !slices.Contains(logged, "＠ぱーてぃー>ブルー ブルーパーティーに加わりました。") {
		t.Fatalf("run log after handoff: %q", logged)
	}
	a.assertSpectatesRun(watcherToken, watcher, runID)
	for _, deletion := range []struct{ token, path, body string }{
		{leaderToken, "/players/me", `{"password":"scenario-pass-1"}`},
		{rivalToken, "/players/me", `{"password":"testpassword123"}`},
	} {
		var rejected apihttp.StructuredErrorResponse
		a.call(deletion.token, http.MethodDelete, deletion.path, deletion.body, http.StatusConflict, &rejected)
		if rejected.Error.Code != "RUN_BUSY" {
			t.Fatalf("delete %s error: %+v", deletion.path, rejected.Error)
		}
	}
	a.assertRowCount(`SELECT COUNT(*) FROM players WHERE id = ?`, leaderPlayer, 1)
	a.assertRowCount(`SELECT COUNT(*) FROM characters WHERE id = ?`, leader, 1)
	a.assertRowCount(`SELECT COUNT(*) FROM characters WHERE id = ?`, rival, 1)
	a.assertRowCount(`SELECT COUNT(*) FROM run_enrollments WHERE run_id = ?`, runID, 2)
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

	// A blow can miss on the hit roll or the target's agility, even on a critical;
	// only weapon 63 exempts the attacker from both (_skill.cgi:8848–8853). The
	// run-state item leaves the leader's stats, and so kill_p, unchanged.
	sureHit := func() {
		a.editRun(runID, func(state map[string]any) {
			for _, raw := range state["battle"].(map[string]any)["actors"].([]any) {
				if actor := raw.(map[string]any); actor["ID"] == leader {
					items, _ := actor["ItemDefinitionIDs"].([]any)
					if !slices.Contains(items, any("weapon-63")) {
						actor["ItemDefinitionIDs"] = append(items, "weapon-63")
					}
				}
			}
		})
	}
	assertRivalFelled := func(step string, got runOutcome) {
		t.Helper()
		for _, actor := range got.Context.Scene.Data.Run.Actors {
			if actor.ID == rival {
				t.Fatalf("%s showed the fallen rival: %+v", step, got.Context.Scene.Data.Run.Actors)
			}
		}
		fallen := a.runContext(rivalToken, rival).Scene.Data.Run
		if fallen.SelfVitality == nil || fallen.SelfVitality.HP != 0 {
			t.Fatalf("%s did not fell the rival: %+v", step, fallen)
		}
	}
	// Winner and loser read the same standing.
	assertStanding := func(want, winner string) {
		t.Helper()
		for _, m := range []struct{ token, id string }{{leaderToken, leader}, {rivalToken, rival}} {
			pvp := a.runContext(m.token, m.id).Scene.Data.Run.PvP
			if pvp == nil || pvp.State != want || (pvp.Winner != nil) != (winner != "") || winner != "" && pvp.Winner.Name != winner {
				t.Fatalf("standing = %+v, want %q %q", pvp, want, winner)
			}
		}
	}
	assertStanding("fighting", "")
	// The leader's first かいし was its action, so the blow waits out its interval.
	a.expireRunInterval(runID, leader)
	sureHit()
	before := a.runContext(leaderToken, leader)
	attacked := a.runCommand(leaderToken, leader, before, "run_operation", map[string]any{"command_id": "blow", "operation": "attack", "target_id": rival}, http.StatusOK)
	assertRivalFelled("round 1 blow", attacked)
	assertStanding("round_won", "レッド")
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

	// A command from before the leader's own blow changes nothing, even under a new ID.
	a.expireRunInterval(runID, leader)
	stale := a.runCommand(leaderToken, leader, before, "run_operation", map[string]any{"command_id": "stale", "operation": "start"}, http.StatusConflict)
	if stale.Error.Code != "RUN_CONFLICT" || stale.Context.Scene.Data.Run.Version != attacked.Result.Version {
		t.Fatalf("stale command: %+v", stale)
	}

	// A fallen rival's かいし counts red's first win and starts round 2.
	counted := a.runCommand(rivalToken, rival, a.runContext(rivalToken, rival), "run_operation", map[string]any{"command_id": "count", "operation": "start"}, http.StatusOK)
	if counted.Result.Round != 2 {
		t.Fatalf("counted round: %+v", counted.Result)
	}
	assertStanding("fighting", "")
	assertMatchBattleRows(t, a, runID, leader, rival)
	// SQL owns the tally and its room-log row across a restart, including for the other member.
	a.restart()
	standing := a.runContext(leaderToken, leader)
	view := standing.Scene.Data.Run.PvP
	if log := standing.Scene.PlaceLog; standing.Scene.Title != questRoom+"(2先勝) 2回戦目" || view == nil || !slices.Equal(view.Wins, []matchWins{{pvp.ColorRed, "レッド", 1}}) ||
		len(log) < 2 || log[0].Name != "＠" || log[0].Text != "レッド 1勝 / 第 2 ラウンド試合開始！" || log[1].Text != "＠かいし" {
		t.Fatalf("round 2 standing: %q / %+v / %+v", standing.Scene.Title, view, standing.Scene.PlaceLog)
	}
	a.expireRunInterval(runID, leader)
	sureHit()
	finalBlow := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "run_operation", map[string]any{"command_id": "final-blow", "operation": "attack", "target_id": rival}, http.StatusOK)
	assertRivalFelled("round 2 blow", finalBlow)
	assertStanding("match_won", "レッド")
	afterRestart := a.runContext(rivalToken, rival)
	pay := map[string]any{"command_id": "pay", "operation": "start"}
	paid := a.runCommand(rivalToken, rival, afterRestart, "run_operation", pay, http.StatusOK)
	if paid.Result.Version != finalBlow.Result.Version+1 || paid.Result.Round != 2 {
		t.Fatalf("payout: %+v", paid.Result)
	}
	wantNotice := "優勝した" + leaderName + "へ賞金200 Gが贈られた！賞金は預かり所に届いている。"
	for _, observed := range []runObserved{paid.Context, a.runContext(leaderToken, leader)} {
		run := observed.Scene.Data.Run
		if log := observed.Scene.PlaceLog; run == nil || run.Version != paid.Result.Version || run.PvP == nil || !slices.Equal(run.PvP.Wins, []matchWins{{pvp.ColorRed, "レッド", 2}}) || len(log) == 0 || log[0].Text != wantNotice {
			t.Fatalf("payout observation: %+v / %+v", run, observed.Scene.PlaceLog)
		}
	}
	assertStanding("finished", "レッド")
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
	if held != 200 || receipts != 1 || kills != 2 {
		t.Fatalf("prize held=%d receipts=%d kill_p=%d; want 200, 1, 2", held, receipts, kills)
	}

	for _, member := range members {
		exitMatch(member.token, member.id)
	}
	a.assertRowCount(`SELECT COUNT(*) FROM run_enrollments WHERE run_id = ?`, runID, 0)
	// Bets stay in the paid pool. The leader collects 10 G from each defeat on exit.
	for _, want := range []struct {
		id    string
		money int
	}{{leader, 920}, {rival, 900}} {
		var money int
		if err := a.db.QueryRowContext(ctx, `SELECT money FROM characters WHERE id = ?`, want.id).Scan(&money); err != nil || money != want.money {
			t.Fatalf("%s money=%d err=%v; want %d", want.id, money, err, want.money)
		}
	}
	a.call(rivalToken, http.MethodDelete, "/players/me", `{"password":"testpassword123"}`, http.StatusOK, nil)
	a.assertRowCount(`SELECT COUNT(*) FROM characters WHERE id = ?`, rival, 0)
	a.assertRowCount(`SELECT COUNT(*) FROM players WHERE id = ?`, rivalPlayer, 0)
}
