package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

// failGvGRoomSave fails every write of one GvG room body.
type failGvGRoomSave struct {
	valkey.Client
	key string
}

func (f failGvGRoomSave) Do(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
	if args := cmd.Commands(); args[0] == "EVALSHA" && args[3] == f.key {
		return valkeytest.MakeErrorResult(errors.New("GvG room save unavailable"))
	}
	return f.Client.Do(ctx, cmd)
}

// Three accounts of two guilds meet in a GvG lobby. The creator's にげる
// commits but its publication fails; the next lobby write removes it once and
// passes the lead on, so only the new leader's first かいし hands the match to
// the run host (vs_guild.cgi:31–58). Members then act with explicit commands,
// and the deciding かいし pays guild GP once (vs_guild.cgi:94–194).
func TestGameplayScenario_GvGMatch(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	questRoom := questName("clanwar")
	leaverToken, leaver := a.register()
	_, leaderName, leaderToken, leader := a.registerAccount(true)
	rivalToken, rival := a.register()
	ctx := context.Background()
	guilds, err := database.NewGuildRepository(a.db)
	if err != nil {
		t.Fatal(err)
	}
	var guildIDs []string
	for _, founder := range []string{leaver, rival} {
		now := time.Now().UTC()
		g, _, _, err := guilds.CreateGuild(ctx, guild.Guild{ID: id.New(), Name: "g" + id.New()[:7], LeaderCharacterID: founder, Color: guild.DefaultColor, CreatedAt: now, UpdatedAt: now},
			guild.Member{CharacterID: founder, Role: guild.RoleLeader, Title: guild.DefaultTitleLeader, JoinedAt: now}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := guilds.UpdateColor(ctx, g.ID, "#"+strings.ToUpper(id.New()[:6])); err != nil {
			t.Fatal(err)
		}
		guildIDs = append(guildIDs, g.ID)
	}
	// Guilds go before their leaders' accounts.
	t.Cleanup(func() {
		for _, gid := range guildIDs {
			if _, err := a.db.ExecContext(context.Background(), "DELETE FROM guilds WHERE id = ?", gid); err != nil {
				t.Error(err)
			}
		}
	})
	if _, err := guilds.AddMember(ctx, guild.Member{GuildID: guildIDs[0], CharacterID: leader, Role: guild.RoleMember, JoinedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"bronze_medal", "silver_medal", guild.GoldMedal} {
		for range 4 {
			if err := guilds.AddDecoration(ctx, guildIDs[0], guild.NewMedalDecoration(kind, time.Now())); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The leader fells the rival in one blow.
	stats := `UPDATE characters SET mp = 0, max_mp = 0, defense = 0, hp = ?, max_hp = ?, attack = ?, agility = ? WHERE id = ?`
	if _, err := a.db.ExecContext(ctx, stats, 300, 300, 2000, 200, leader); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.ExecContext(ctx, stats, 600, 600, 700, 0, rival); err != nil {
		t.Fatal(err)
	}
	changeCharacters := prepareMatchBattleRows(t, a, leader, rival)
	points := func() [2]int64 {
		t.Helper()
		var gp [2]int64
		for i, gid := range guildIDs {
			if err := a.db.QueryRowContext(ctx, `SELECT points FROM guilds WHERE id = ?`, gid).Scan(&gp[i]); err != nil {
				t.Fatal(err)
			}
		}
		return gp
	}
	tired := func(id string) int {
		t.Helper()
		var n int
		if err := a.db.QueryRowContext(ctx, `SELECT tired FROM characters WHERE id = ?`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// ＠ギルドバトル and ＠さんか from the quest list.
	created := a.offered(leaverToken, leaver, a.enter(leaverToken, leaver, a.context(leaverToken, leaver), "quest"), "gvg_create", map[string]any{"name": questRoom, "password": "pw", "target_wins": 1}, http.StatusOK)
	var room gvg.RoomDetail
	if err := json.Unmarshal(created.Result, &room); err != nil {
		t.Fatal(err)
	}
	roomID := room.Room.ID
	assertMatchRowsPrivate(t, created.Result)
	for _, m := range []struct{ token, id string }{{leaderToken, leader}, {rivalToken, rival}} {
		joined := a.offered(m.token, m.id, a.enter(m.token, m.id, a.context(m.token, m.id), "quest"), "gvg_join", map[string]any{"room_id": roomID, "password": "pw"}, http.StatusOK)
		assertMatchRowsPrivate(t, joined.Result)
	}
	changeCharacters()
	// Any lobby member may しらべる before the first round (vs_guild.cgi:31–38).
	a.elapseActionWait(rival)
	if inspected := a.runCommand(rivalToken, rival, a.runContext(rivalToken, rival), "player_inspect", map[string]any{"target_character_name": leaderName}, http.StatusOK); inspected.Error.Code != "" {
		t.Fatalf("lobby しらべる: %+v", inspected.Error)
	}
	for _, id := range []string{leaver, leader, rival} {
		a.elapseActionWait(id)
	}

	// The creator's にげる commits its exit effects, then its publication fails.
	tiredBefore := tired(leaver)
	client := a.valkey
	a.valkey = failGvGRoomSave{Client: client, key: gvg.DefaultRoomKeyPrefix + roomID}
	a.restart()
	if failed := a.command(leaverToken, leaver, "gvg_leave", map[string]any{"room_id": roomID}, http.StatusInternalServerError); failed.Error.Code != "EXECUTION_FAILED" {
		t.Fatalf("interrupted にげる: %+v", failed)
	}
	a.valkey = client
	a.restart()
	if got := tired(leaver); got != tiredBefore+1 {
		t.Fatalf("committed にげる fatigue %d, want %d", got, tiredBefore+1)
	}

	// Every member is offered かいし. The rival's recovers the departure, which
	// passes the lead on, and is rejected as a member's.
	early := a.runCommand(rivalToken, rival, a.runContext(rivalToken, rival), "gvg_start", nil, http.StatusForbidden)
	if early.Error.Code != "GVG_NOT_LEADER" {
		t.Fatalf("member's first かいし: %+v", early.Error)
	}
	lobby := a.runContext(leaderToken, leader).Scene
	if room := lobby.Data.GvG; lobby.Title != questRoom+"(1先勝) 0回戦目" || room == nil || len(room.Actors) != 2 || room.Actors[0].ID != leader || !room.Actors[0].Leader || room.Actors[1].ID != rival || room.Actors[0].TeamID == room.Actors[1].TeamID {
		t.Fatalf("recovered lobby: %+v", lobby)
	}
	if outside := a.runContext(leaverToken, leaver).Scene.Data.GvG; outside != nil {
		t.Fatalf("departed member sees the lobby: %+v", outside)
	}

	// 見学可 is on by default.
	watcherToken, watcher := a.register()
	a.spectateWaitingMatch(watcherToken, watcher, gvg.DefaultRoomKeyPrefix+roomID, roomID, questRoom+"(1先勝) 0回戦目", 2)

	started := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "gvg_start", nil, http.StatusOK)
	run := started.Context.Scene.Data.Run
	if started.Result.Round != 1 || run == nil || run.RunID != started.Result.RunID || len(run.Actors) != 2 || slices.ContainsFunc(run.Actors, func(a struct {
		ID    string `json:"id"`
		Enemy bool   `json:"enemy"`
	}) bool {
		return a.ID == leaver
	}) {
		t.Fatalf("handoff: %+v / %+v", started.Result, run)
	}
	if started.Context.Scene.Title != questRoom+"(1先勝) 1回戦目" {
		t.Fatalf("match header: %q", started.Context.Scene.Title)
	}
	runID := run.RunID
	a.assertSpectatesRun(watcherToken, watcher, runID)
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
			if !t.Failed() {
				return
			}
			a.resetRateLimits(member.token)
			if run := a.runContext(member.token, member.id).Scene.Data.Run; run != nil && run.RunID == runID {
				exitMatch(member.token, member.id)
			}
		})
	}
	assertMatchBattleRows(t, a, runID, leader, rival)
	if got := tired(leaver); got != tiredBefore+1 || a.runContext(leaverToken, leaver).Scene.Data.Run != nil {
		t.Fatalf("departed member: fatigue %d, enrolled %v", got, a.runContext(leaverToken, leaver).Scene.Data.Run)
	}
	a.assertRowCount(`SELECT COUNT(*) FROM run_enrollments WHERE run_id = ?`, runID, 2)
	var rejected apihttp.StructuredErrorResponse
	a.call(rivalToken, http.MethodDelete, "/players/me", `{"password":"testpassword123"}`, http.StatusConflict, &rejected)
	if rejected.Error.Code != "RUN_BUSY" {
		t.Fatalf("delete enrolled character: %+v", rejected.Error)
	}
	// Both guilds stand, so a later かいし changes nothing.
	if undecided := a.runCommand(rivalToken, rival, a.runContext(rivalToken, rival), "run_operation", map[string]any{"command_id": "undecided", "operation": "start"}, http.StatusUnprocessableEntity); undecided.Error.Code != "GVG_NOT_DECIDED" || undecided.Context.Scene.Data.Run.Version != started.Result.Version {
		t.Fatalf("undecided かいし: %+v", undecided)
	}

	// GET never advances the match.
	observed := a.runContext(rivalToken, rival)
	for range 2 {
		if again := a.runContext(rivalToken, rival); again.Scene.Data.Run == nil || again.Scene.Data.Run.Version != observed.Scene.Data.Run.Version {
			t.Fatalf("GET changed the run: %+v", again.Scene.Data.Run)
		}
	}

	// Weapon 63 exempts the blow from both miss rolls (_skill.cgi:8848–8853).
	a.editRun(runID, func(state map[string]any) {
		for _, raw := range state["battle"].(map[string]any)["actors"].([]any) {
			if actor := raw.(map[string]any); actor["ID"] == leader {
				items, _ := actor["ItemDefinitionIDs"].([]any)
				actor["ItemDefinitionIDs"] = append(items, "weapon-63")
			}
		}
	})
	a.expireRunInterval(runID, leader)
	observedByLeader := a.runContext(leaderToken, leader)
	attacked := a.runCommand(leaderToken, leader, observedByLeader, "run_operation", map[string]any{"command_id": "blow", "operation": "attack", "target_id": rival}, http.StatusOK)
	for _, actor := range attacked.Context.Scene.Data.Run.Actors {
		if actor.ID == rival {
			t.Fatalf("showed the fallen rival: %+v", attacked.Context.Scene.Data.Run.Actors)
		}
	}
	if fallen := a.runContext(rivalToken, rival).Scene.Data.Run.SelfVitality; fallen == nil || fallen.HP != 0 {
		t.Fatalf("blow did not fell the rival: %+v", fallen)
	}
	// Resending the identical gvg_start returns the original receipt.
	startParams := map[string]any{"room_id": roomID}
	resent := a.command(leaderToken, leader, "gvg_start", startParams, http.StatusOK)
	var r struct {
		RunID   string `json:"run_id"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal(resent.Result, &r); err != nil {
		t.Fatal(err)
	}
	if r.RunID != runID || r.Version != started.Result.Version {
		t.Fatalf("resent gvg_start: %+v, want %+v", r, started.Result)
	}
	if foreign := a.command(rivalToken, rival, "gvg_start", startParams, http.StatusConflict); foreign.Error.Code != "ACTION_UNAVAILABLE" {
		t.Fatalf("foreign gvg_start: %+v", foreign.Error)
	}
	// A command from before the leader's own blow changes nothing, even under a new ID.
	a.expireRunInterval(runID, leader)
	if stale := a.runCommand(leaderToken, leader, observedByLeader, "run_operation", map[string]any{"command_id": "stale", "operation": "start"}, http.StatusConflict); stale.Error.Code != "RUN_CONFLICT" || stale.Context.Scene.Data.Run.Version != attacked.Result.Version {
		t.Fatalf("stale command: %+v", stale)
	}

	// The fallen rival's かいし decides the match: the winning guild takes the
	// pool and 4 GP per member, the other 4 GP per member, each once.
	before := points()
	afterBlow := a.runContext(rivalToken, rival)
	pay := map[string]any{"command_id": "pay", "operation": "start"}
	paid := a.runCommand(rivalToken, rival, afterBlow, "run_operation", pay, http.StatusOK)
	pool := int64(gvg.InitialPrizeGP + 2*gvg.JoinPrizeGP - gvg.LeavePrizeGP)
	want := [2]int64{before[0] + pool + gvg.MatchParticipantGP, before[1] + gvg.MatchParticipantGP}
	if got := points(); got != want {
		t.Fatalf("guild GP %v, want %v", got, want)
	}
	a.restart()
	if replay := a.runCommand(rivalToken, rival, afterBlow, "run_operation", pay, http.StatusOK); replay.Result != paid.Result || points() != want {
		t.Fatalf("payout replay: %+v / %+v, GP %v", replay.Result, paid.Result, points())
	}
	for _, member := range members {
		exitMatch(member.token, member.id)
	}
	if got := points(); got != want {
		t.Fatalf("exits changed guild GP: %v", got)
	}
	a.resetRateLimits(leaverToken)
	a.elapseActionWait(leaver)
	observer := a.context(leaverToken, leaver)
	if observer.Scene.LocationID == "quest" {
		observer = a.offered(leaverToken, leaver, observer, "scene_back", nil, http.StatusOK).Context
	}
	roomScene := a.enter(leaverToken, leaver, observer, "guild")
	detail := sceneData[apihttp.GuildRoomSceneData](t, roomScene).View
	if len(detail.Decorations) != 1 || detail.Decorations[0].Kind != "order" || detail.Decorations[0].Icon != "medal_order" || detail.Decorations[0].Ordinal != 1 || !slices.ContainsFunc(roomScene.Scene.Members, func(m apihttp.PlaceMember) bool {
		return m.Kind == "npc" && m.Name == "勲章1"
	}) {
		t.Fatalf("guild room after promotion and restart: %+v / %+v", detail.Decorations, roomScene.Scene.Members)
	}
}
