package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
)

// dungeonRoom is the run scene's Dungeon view and its chests.
type dungeonRoom struct {
	Scene struct {
		Title string `json:"title"`
		Data  struct {
			Run *struct {
				Version int `json:"version"`
				Actors  []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
					Face string `json:"face"`
				} `json:"actors"`
				Boxes []struct {
					ID       string `json:"id"`
					OpenedBy string `json:"opened_by"`
				} `json:"boxes"`
				Dungeon *struct {
					DungeonID string `json:"dungeon_id"`
					Round     int    `json:"round"`
					Map       *struct {
						Tiles [][]string `json:"tiles"`
					} `json:"map"`
				} `json:"dungeon"`
			} `json:"run"`
		} `json:"data"`
		PlaceLog []struct {
			Name string `json:"name"`
			Text string `json:"text"`
		} `json:"place_log"`
	} `json:"scene"`
}

func (a *scenarioApp) dungeonRoom(token, actor string) dungeonRoom {
	a.t.Helper()
	var o dungeonRoom
	a.call(token, http.MethodGet, "/api/v1/characters/"+actor+"/context", "", http.StatusOK, &o)
	return o
}

// dungeonParty creates a Dungeon lobby on stageID through the quest scene,
// lets member join it and hands it to the run host; it returns the run ID.
func (a *scenarioApp) dungeonParty(leaderToken, leader, memberToken, member, stageID, name string) string {
	a.t.Helper()
	a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest")
	a.offered(leaderToken, leader, a.context(leaderToken, leader), "dungeon_create", map[string]any{"name": name, "stage_id": stageID, "speed": 3, "max_members": 4}, http.StatusOK)
	quest := a.enter(memberToken, member, a.context(memberToken, member), "quest")
	parties := sceneData[struct {
		Parties []questPartyRow `json:"parties"`
	}](a.t, quest).Parties
	i := slices.IndexFunc(parties, func(p questPartyRow) bool { return p.Name == name })
	if i < 0 || parties[i].Kind != "dungeon" {
		a.t.Fatalf("Dungeon lobby not listed: %+v", parties)
	}
	a.offered(memberToken, member, quest, "scene_select", parties[i].SelectParams, http.StatusOK)
	a.offered(memberToken, member, a.context(memberToken, member), "party_join", nil, http.StatusOK)
	a.elapseActionWait(leader)
	a.elapseActionWait(member)
	started := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "dungeon_party_start", nil, http.StatusOK)
	if started.Result.Round != 0 || !submittable(started.Context, "advance") {
		a.t.Fatalf("lobby start resolved more than enrollment: %+v", started.Result)
	}
	return started.Result.RunID
}

// placeDungeonParty puts the run on floor variant at (x, y), as walking there would.
func (a *scenarioApp) placeDungeonParty(runID string, variant, x, y int) {
	a.t.Helper()
	a.editRun(runID, func(state map[string]any) {
		state["map_variant"], state["pos_x"], state["pos_y"] = variant, x, y
	})
}

// moveDungeon issues one direction for actor through run_operation.
func (a *scenarioApp) moveDungeon(token, actor, runID, key, dir string, want int) runOutcome {
	a.t.Helper()
	a.expireRunInterval(runID, actor)
	a.resetRateLimits(token)
	return a.runCommand(token, actor, a.runContext(token, actor), "run_operation", map[string]any{"command_id": key, "operation": dir}, want)
}

var errRaceLost = errors.New("racing command lost with RUN_CONFLICT")

// post issues a POST and returns its status and error code without asserting them, for races.
func (a *scenarioApp) post(token, path, body string) (int, string) {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if a.remoteAddr != "" {
		r.RemoteAddr = a.remoteAddr
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, r)
	var out struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	//lint:ignore error-swallow a non-JSON body leaves the code empty, which the caller reports
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out.Error.Code
}

func (a *scenarioApp) money(actor string) int64 {
	a.t.Helper()
	var m int64
	if err := a.db.QueryRowContext(context.Background(), `SELECT money FROM characters WHERE id = ?`, actor).Scan(&m); err != nil {
		a.t.Fatal(err)
	}
	return m
}

// A Dungeon room is played only through Gateway commands on the run host
// (vs_dungeon.cgi): the lobby start enrolls round 0, only the leader's first
// すすむ advances it, a boss event spawns enemies that members fight with
// their own commands, a chest opens per member, and each member leaves on
// their own. Observations never advance the room; stale, foreign and
// spectator commands are rejected, and an exact replay returns its receipt.
func TestGameplayScenario_DungeonRun(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	leaderToken, leader := a.register()
	memberToken, member := a.register()
	outsiderToken, outsider := a.register()
	if _, err := a.db.ExecContext(context.Background(), `UPDATE characters SET job_level = 1 WHERE id = ?`, leader); err != nil {
		t.Fatal(err)
	}
	roomName := "delve" + id.New()[:6]
	runID := a.dungeonParty(leaderToken, leader, memberToken, member, "native-map-0", roomName)

	// GET and refresh never advance the room.
	before := a.runContext(memberToken, member).Scene.Data.Run.Version
	for range 2 {
		if run := a.runContext(memberToken, member).Scene.Data.Run; run == nil || run.Version != before || run.Round != 0 {
			t.Fatalf("observation advanced the room: %+v", run)
		}
	}
	// Only the leader takes the first すすむ (vs_dungeon.cgi:57–65).
	if early := a.runCommand(memberToken, member, a.runContext(memberToken, member), "run_operation", map[string]any{"command_id": "m-adv", "operation": "advance"}, http.StatusForbidden); early.Error.Code != "RUN_NOT_LEADER" {
		t.Fatalf("nonleader first advance: %+v", early)
	}
	advanced := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "run_operation", map[string]any{"command_id": "adv", "operation": "advance"}, http.StatusOK)
	if advanced.Result.Round != 1 || !submittable(advanced.Context, "north") {
		t.Fatalf("first advance: %+v", advanced.Result)
	}
	room := a.dungeonRoom(memberToken, member)
	if d := room.Scene.Data.Run.Dungeon; d == nil || d.DungeonID != "native-map-0" || d.Round != 1 || d.Map == nil || room.Scene.Title != "地下迷路 限界ターン 1/20" {
		t.Fatalf("member's ちず view: %q %+v", room.Scene.Title, room.Scene.Data.Run)
	}

	a.placeDungeonParty(runID, 1, 3, 0)
	bump := a.moveDungeon(leaderToken, leader, runID, "bump", "north", http.StatusOK)
	observed := a.dungeonRoom(memberToken, member).Scene
	var name, notice string
	for _, actor := range observed.Data.Run.Actors {
		if actor.ID == leader && actor.Face != "" {
			name, notice = actor.Name, "＠きた "+actor.Name+" は壁にぶつかった！"+actor.Face
		} else if actor.Face != "" {
			t.Fatalf("another actor showed the bump: %+v", actor)
		}
	}
	if bump.Result.Round != 1 || notice == "" || len(observed.PlaceLog) == 0 || observed.PlaceLog[0].Name != name || observed.PlaceLog[0].Text != notice {
		t.Fatalf("wall bump: %+v, member's view %+v", bump.Result, observed)
	}

	// Map0 variant 1: the boss B sits north of (2,2), the chest C east of (3,0).
	a.placeDungeonParty(runID, 1, 2, 2)
	boss := a.moveDungeon(leaderToken, leader, runID, "to-boss", "north", http.StatusOK)
	if !slices.ContainsFunc(boss.Context.Scene.Data.Run.Actors, func(x struct {
		ID    string `json:"id"`
		Enemy bool   `json:"enemy"`
	}) bool {
		return x.Enemy
	}) {
		t.Fatalf("boss event spawned nothing: %+v", boss.Context.Scene.Data.Run.Actors)
	}
	// Stale and foreign commands change nothing; the exact replay returns its receipt.
	version := boss.Result.Version
	stale := a.command(leaderToken, leader, "run_operation", map[string]any{"run_id": runID, "version": version - 1, "command_id": "stale", "operation": "south"}, http.StatusConflict)
	if stale.Error.Code != "RUN_CONFLICT" {
		t.Fatalf("stale command: %+v", stale)
	}
	a.command(outsiderToken, outsider, "run_operation", map[string]any{"run_id": runID, "version": version, "command_id": "foreign", "operation": "south"}, http.StatusConflict)
	a.spectateQuestRow(outsiderToken, outsider, roomName, "")
	a.command(outsiderToken, outsider, "run_operation", map[string]any{"run_id": runID, "version": version, "command_id": "spectator", "operation": "south"}, http.StatusConflict)
	a.resetRateLimits(leaderToken)
	replay := a.command(leaderToken, leader, "run_operation", map[string]any{"run_id": runID, "version": version - 1, "command_id": "to-boss", "operation": "north"}, http.StatusOK)
	var receipt struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(replay.Result, &receipt); err != nil || receipt.Version != version {
		t.Fatalf("replay receipt %s err=%v", replay.Result, err)
	}
	if got := a.runContext(leaderToken, leader).Scene.Data.Run.Version; got != version {
		t.Fatalf("rejections or replay changed the room: version %d, want %d", got, version)
	}
	a.weakenWave(runID)
	both := map[string]string{leader: leaderToken, member: memberToken}
	a.clearWave(runID, both)

	// A chest per living member, each opened by its own しらべる.
	a.placeDungeonParty(runID, 1, 3, 0)
	a.moveDungeon(leaderToken, leader, runID, "to-chest", "east", http.StatusOK)
	for _, actor := range []string{leader, member} {
		token := both[actor]
		a.expireRunInterval(runID, actor)
		a.resetRateLimits(token)
		boxes := a.dungeonRoom(token, actor).Scene.Data.Run.Boxes
		i := slices.IndexFunc(boxes, func(b struct {
			ID       string `json:"id"`
			OpenedBy string `json:"opened_by"`
		}) bool {
			return b.OpenedBy == ""
		})
		if len(boxes) != 2 || i < 0 {
			t.Fatalf("chests for %s: %+v", actor, boxes)
		}
		if opened := a.runCommand(token, actor, a.runContext(token, actor), "run_chest", map[string]any{"command_id": "chest-" + actor[:8], "box_id": boxes[i].ID}, http.StatusOK); opened.Result.Box == nil || opened.Result.Box.OpenedBy != actor {
			t.Fatalf("chest for %s: %+v", actor, opened.Result)
		}
	}

	// A member departs; the leader stays until the last departure ends the room.
	for _, actor := range []string{member, leader} {
		token := both[actor]
		a.expireRunInterval(runID, actor)
		a.resetRateLimits(token)
		a.runCommand(token, actor, a.runContext(token, actor), "run_exit", map[string]any{"command_id": "exit-" + actor[:8]}, http.StatusOK)
		if run := a.runContext(token, actor).Scene.Data.Run; run != nil {
			t.Fatalf("%s still observes the room after exit", actor)
		}
	}
}

// Map6 F (variant 5) is a gold pickup or loss either way, applied to the
// mover's wallet in the move's transaction (map/6/5.cgi). Through the Gateway,
// two members racing the same observed version commit one move, the other
// member's wallet never changes, and an exact replay leaves the wallets and
// version as committed.
func TestGameplayScenario_DungeonMap6Gold(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	leaderToken, leader := a.register()
	memberToken, member := a.register()
	ctx := context.Background()
	if _, err := a.db.ExecContext(ctx, `UPDATE characters SET job_level = 13, money = 1000 WHERE id IN (?, ?)`, leader, member); err != nil {
		t.Fatal(err)
	}
	runID := a.dungeonParty(leaderToken, leader, memberToken, member, "native-map-6", "gold"+id.New()[:6])
	a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "run_operation", map[string]any{"command_id": "adv", "operation": "advance"}, http.StatusOK)
	a.placeDungeonParty(runID, 5, 2, 13)
	wallets := map[string]int64{leader: a.money(leader), member: a.money(member)}
	both := map[string]string{leader: leaderToken, member: memberToken}
	for actor, token := range both {
		a.expireRunInterval(runID, actor)
		a.resetRateLimits(token)
	}
	version := a.runContext(leaderToken, leader).Scene.Data.Run.Version
	move := func(actor string) error {
		body, err := json.Marshal(map[string]any{"action": "run_operation", "params": map[string]any{"run_id": runID, "version": version, "command_id": "f-" + actor[:8], "operation": "south"}})
		if err != nil {
			return err
		}
		switch status, code := a.post(both[actor], "/api/v1/characters/"+actor+"/actions", string(body)); {
		case status == http.StatusOK:
			return nil
		case status == http.StatusConflict && code == "RUN_CONFLICT":
			return errRaceLost
		default:
			return fmt.Errorf("racing move: status %d code %q", status, code)
		}
	}
	first, second := testutil.RunRace2(func() error { return move(leader) }, func() error { return move(member) })
	if (first == nil) == (second == nil) || first != nil && !errors.Is(first, errRaceLost) || second != nil && !errors.Is(second, errRaceLost) {
		t.Fatalf("racing moves: %v / %v", first, second)
	}
	mover, other := leader, member
	if first != nil {
		mover, other = member, leader
	}
	// The amount is int(rand(2000)) and may be 0; TestRunMap6GoldChangesMoverWallet
	// fixes the draw and checks it. Here only the mover's wallet may change.
	changed := a.money(mover)
	if a.money(other) != wallets[other] {
		t.Fatalf("other member's wallet %d→%d", wallets[other], a.money(other))
	}
	committed := a.runContext(both[mover], mover).Scene.Data.Run.Version
	if committed != version+1 {
		t.Fatalf("racing moves committed version %d, want %d", committed, version+1)
	}
	a.resetRateLimits(both[mover])
	a.command(both[mover], mover, "run_operation", map[string]any{"run_id": runID, "version": version, "command_id": "f-" + mover[:8], "operation": "south"}, http.StatusOK)
	if a.money(mover) != changed || a.money(other) != wallets[other] || a.runContext(both[mover], mover).Scene.Data.Run.Version != committed {
		t.Fatal("replay repeated the wallet change")
	}
	a.exitDungeon(runID, both)
}

// The silver harp (item 78) summons into an empty room after the first
// advance, and any surviving summoned opponent persists across a restart
// (save/restart continuation).
func TestGameplayScenario_DungeonHarpSummon(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, hero := a.register()
	ctx := context.Background()
	inventories, err := database.NewInventoryRepository(a.db)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := inventories.FindByCharacterID(ctx, hero)
	if err != nil {
		inv, err = coreinventory.New(hero)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := inv.Add(item.Instance{ID: id.New(), DefinitionID: "item-078", Quantity: 1}); err != nil {
		t.Fatal(err)
	}
	if err := inventories.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.ExecContext(ctx, `UPDATE characters SET job_level = 1 WHERE id = ?`, hero); err != nil {
		t.Fatal(err)
	}
	a.enter(token, hero, a.context(token, hero), "quest")
	harp := "harp" + id.New()[:6]
	started := a.runCommand(token, hero, a.runContext(token, hero), "dungeon_start", map[string]any{"name": harp, "stage_id": "native-map-0", "speed": 3, "command_id": "start", "allow_spectators": false}, http.StatusOK)
	runID := started.Result.RunID
	a.exitRunCleanup(token, hero, runID)
	watcherToken, watcher := a.register()
	a.refuseQuestRow(watcherToken, watcher, harp)
	a.elapseActionWait(hero)
	a.expireRunInterval(runID, hero)
	a.runCommand(token, hero, a.runContext(token, hero), "run_operation", map[string]any{"command_id": "adv", "operation": "advance"}, http.StatusOK)
	enemies := func() []string {
		var ids []string
		for _, x := range a.runContext(token, hero).Scene.Data.Run.Actors {
			if x.Enemy {
				ids = append(ids, x.ID)
			}
		}
		return ids
	}
	if len(enemies()) != 0 {
		t.Fatal("room not empty before the harp")
	}
	a.expireRunInterval(runID, hero)
	a.resetRateLimits(token)
	a.runCommand(token, hero, a.runContext(token, hero), "run_operation", map[string]any{"command_id": "harp", "operation": "tool"}, http.StatusOK)
	var data []byte
	if err := a.db.QueryRowContext(ctx, `SELECT state_json FROM runs WHERE run_id = ?`, runID).Scan(&data); err != nil {
		t.Fatal(err)
	}
	var state runhost.State
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(state.Log, func(row runhost.LogRow) bool {
		return row.SpeakerCharacterID == hero && slices.ContainsFunc(row.Narration, func(n runhost.LoggedNarration) bool {
			return n.Kind == corebattle.NarrateEnemyAppeared
		})
	}) {
		t.Fatalf("harp summoned nothing: %+v", state.Log)
	}
	beforeRestart := enemies()
	a.restart()
	if afterRestart := enemies(); !slices.Equal(afterRestart, beforeRestart) {
		t.Fatalf("summoned opponents changed across restart: got %v, want %v", afterRestart, beforeRestart)
	}
	a.exitDungeon(runID, map[string]string{hero: token})
}

// exitDungeon has every actor leave the room with run_exit.
func (a *scenarioApp) exitDungeon(runID string, actors map[string]string) {
	a.t.Helper()
	for actor, token := range actors {
		a.expireRunInterval(runID, actor)
		a.resetRateLimits(token)
		a.runCommand(token, actor, a.runContext(token, actor), "run_exit", map[string]any{"command_id": "exit-" + actor[:8]}, http.StatusOK)
	}
}
