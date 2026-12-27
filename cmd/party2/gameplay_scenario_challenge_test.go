package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/challenge"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/party"
)

// A Challenge room (quest.cgi challenge) is a stage-fixed lobby: only the
// creator passes the stage gates, the stage file fixes the cap and join
// condition, and only its own start takes it.
func TestGameplayScenario_ChallengeRoomLobby(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	questRoom := questName("trial")
	leaderToken, leader := a.register()
	memberToken, member := a.register()
	thirdToken, third := a.register()
	ctx := context.Background()

	// Stage 1 needs one job change from its creator (quest.cgi:710–712).
	create := map[string]any{"name": questRoom, "stage_id": "1", "speed": 3}
	quest := a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest")
	if out := a.offered(leaderToken, leader, quest, "challenge_create", create, http.StatusUnprocessableEntity); out.Error.Code != "PARTY_STAGE_UNAVAILABLE" {
		t.Fatalf("job-level gate: %+v", out.Error)
	}
	if _, err := a.db.ExecContext(ctx, `UPDATE characters SET job_level = 1 WHERE id = ?`, leader); err != nil {
		t.Fatal(err)
	}
	a.offered(leaderToken, leader, a.context(leaderToken, leader), "challenge_create", create, http.StatusOK)

	find := func(token, id string) (scenarioContext, questPartyRow) {
		t.Helper()
		quest := a.enter(token, id, a.context(token, id), "quest")
		parties := sceneData[struct {
			Parties []questPartyRow `json:"parties"`
		}](t, quest).Parties
		i := slices.IndexFunc(parties, func(p questPartyRow) bool { return p.Name == questRoom })
		if i < 0 {
			t.Fatalf("room not listed: %+v", parties)
		}
		return quest, parties[i]
	}
	quest, row := find(memberToken, member)
	if row.Kind != "challenge" || row.StageName != "怒羊牧場" || row.MaxMembers != 2 || row.NeedJoin != "hp_400_u" {
		t.Fatalf("room row: %+v", row)
	}
	// A joiner needs no job change (add_member).
	a.offered(memberToken, member, quest, "scene_select", row.SelectParams, http.StatusOK)
	a.offered(memberToken, member, a.context(memberToken, member), "party_join", nil, http.StatusOK)
	quest, row = find(thirdToken, third)
	if row.SelectParams != nil {
		t.Fatalf("a room full at the stage cap offers select_params: %+v", row)
	}
	a.offered(thirdToken, third, quest, "scene_select", map[string]any{"target_id": row.ID}, http.StatusOK)
	if a.context(thirdToken, third).offers("party_join") {
		t.Fatal("a room full at the stage cap offers party_join")
	}

	// The room offers its own start, never the Adventure Party's.
	a.elapseActionWait(leader)
	lobby := a.runContext(leaderToken, leader)
	offers := func(action string) bool {
		return slices.ContainsFunc(lobby.AvailableActions, func(o struct {
			Action         string          `json:"action"`
			ParamsTemplate map[string]any  `json:"params_template"`
			ParamsSchema   json.RawMessage `json:"params_schema"`
		}) bool {
			return o.Action == action
		})
	}
	if !offers("challenge_party_start") || offers("party_start") {
		t.Fatalf("lobby start offers: %+v", lobby.AvailableActions)
	}
	body := `{"action":"party_start","params":{"party_id":"` + lobby.Scene.Data.Activities[0].ID + `"}}`
	a.call(leaderToken, http.MethodPost, "/api/v1/characters/"+leader+"/actions", body, http.StatusConflict, nil)
	var runs int
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs WHERE JSON_VALUE(state_json, '$.leader_id') = ?`, leader).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	list := sceneData[struct {
		Parties []questPartyRow `json:"parties"`
	}](t, a.command(thirdToken, third, "scene_back", map[string]any{}, http.StatusOK).Context).Parties
	if i := slices.IndexFunc(list, func(p questPartyRow) bool { return p.Name == questRoom }); runs != 0 || i < 0 || len(list[i].MemberNames) != 2 {
		t.Fatalf("rejected start changed state: runs=%d rooms=%+v", runs, list)
	}
}

func TestGameplayScenario_ChallengeLobbyRecord(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		prior, want int
		legacy      bool
		solo        bool
	}{
		{name: "zero", want: 0},
		{name: "nonzero", prior: 2, want: 2},
		{name: "pre-upgrade", want: 4, legacy: true},
		{name: "solo", want: 4, solo: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := newIsolatedScenarioApp(t)
			ctx := context.Background()
			hof, err := database.NewChallengeRepository(a.db)
			if err != nil {
				t.Fatal(err)
			}
			raise := func(round int) {
				t.Helper()
				if raised, err := hof.RaiseHallOfFame(ctx, challenge.HallOfFameEntry{TierID: "0", HighestRound: round, PartyName: "rival", ClearedAt: time.Now()}); err != nil || !raised {
					t.Fatalf("raise record to %d: %v, %v", round, raised, err)
				}
			}
			if tc.prior != 0 {
				raise(tc.prior)
			}
			token, actor := a.register()
			quest := a.enter(token, actor, a.context(token, actor), "quest")
			params := map[string]any{"name": "trial", "stage_id": "0", "speed": 3}
			if !tc.solo {
				a.offered(token, actor, quest, "challenge_create", params, http.StatusOK)
				if tc.legacy {
					partyID := a.runContext(token, actor).Scene.Data.Activities[0].ID
					key := party.DefaultLobbyKeyPrefix + partyID
					var lobby map[string]json.RawMessage
					if err := a.valkey.Do(ctx, a.valkey.B().Get().Key(key).Build()).DecodeJSON(&lobby); err != nil {
						t.Fatal(err)
					}
					var storedParty map[string]json.RawMessage
					if err := json.Unmarshal(lobby["party"], &storedParty); err != nil {
						t.Fatal(err)
					}
					delete(storedParty, "challenge_record")
					storedPartyJSON, err := json.Marshal(storedParty)
					if err != nil {
						t.Fatal(err)
					}
					lobby["party"] = storedPartyJSON
					raw, err := json.Marshal(lobby)
					if err != nil {
						t.Fatal(err)
					}
					if err := a.valkey.Do(ctx, a.valkey.B().Set().Key(key).Value(string(raw)).Keepttl().Build()).Error(); err != nil {
						t.Fatal(err)
					}
				}
			}
			raise(4)
			a.restart()
			a.elapseActionWait(actor)
			var start runOutcome
			if tc.solo {
				params["command_id"] = "solo"
				start = a.runCommand(token, actor, a.runContext(token, actor), "challenge_start", params, http.StatusOK)
			} else {
				start = a.runCommand(token, actor, a.runContext(token, actor), "challenge_party_start", nil, http.StatusOK)
			}
			runID := start.Result.RunID
			defer func() {
				a.resetRateLimits(token)
				a.elapseActionWait(actor)
				a.expireRunInterval(runID, actor)
				a.runCommand(token, actor, a.runContext(token, actor), "run_exit", map[string]any{"command_id": "exit"}, http.StatusOK)
			}()
			a.assertChallengeRecord(runID, tc.want)
			if tc.legacy || tc.solo {
				return
			}

			a.expireRunInterval(runID, actor)
			a.runCommand(token, actor, a.runContext(token, actor), "run_operation", map[string]any{"command_id": "advance", "operation": "advance"}, http.StatusOK)
			a.weakenWave(runID)
			a.editRun(runID, func(state map[string]any) {
				for _, raw := range state["battle"].(map[string]any)["actors"].([]any) {
					if foe := raw.(map[string]any); foe["npc"] == true {
						foe["MaxHP"] = 10000
					}
				}
			})
			a.clearWave(runID, map[string]string{actor: token})
			var monsterKills, pvpWins int
			if err := a.db.QueryRowContext(ctx, `SELECT monster_kills, pvp_wins FROM characters WHERE id = ?`, actor).Scan(&monsterKills, &pvpWins); err != nil {
				t.Fatal(err)
			}
			if tc.want == 0 && (monsterKills == 0 || pvpWins != 0) || tc.want != 0 && (pvpWins == 0 || monsterKills != 0) {
				t.Fatalf("strong kill with room record %d: monster_kills=%d, pvp_wins=%d", tc.want, monsterKills, pvpWins)
			}
			if tc.want == 0 {
				// Beating the room's record without beating the world record leaves both as they were.
				a.expireRunInterval(runID, actor)
				a.resetRateLimits(token)
				a.runCommand(token, actor, a.runContext(token, actor), "run_operation", map[string]any{"command_id": "advance-again", "operation": "advance"}, http.StatusOK)
				a.assertChallengeRecord(runID, 0)
				entry, err := hof.GetHallOfFame(ctx, "0")
				if err != nil || entry == nil || entry.HighestRound != 4 {
					t.Fatalf("world record after a lower clear: %+v, %v", entry, err)
				}
			}
		})
	}
}

func (a *scenarioApp) assertChallengeRecord(runID string, want int) {
	a.t.Helper()
	store, err := database.NewRunRepository[challenge.Run](a.db)
	if err != nil {
		a.t.Fatal(err)
	}
	run, err := store.FindRun(context.Background(), runID)
	if err != nil || run == nil {
		a.t.Fatalf("load run %s: found=%t err=%v", runID, run != nil, err)
	}
	if run.Record != want {
		a.t.Fatalf("run %s record = %d, want %d", runID, run.Record, want)
	}
}

// weakenWave leaves the wave's enemies at 1 HP with zeroed stats/skills and
// gives players sure-hit (weapon-63) at full HP so clearWave finishes reliably.
func (a *scenarioApp) weakenWave(runID string) {
	a.t.Helper()
	a.editRun(runID, func(state map[string]any) {
		for _, x := range state["battle"].(map[string]any)["actors"].([]any) {
			actor := x.(map[string]any)
			if actor["npc"] == true {
				actor["HP"], actor["Attack"], actor["MP"], actor["Defense"], actor["Agility"] = 1, 0, 0, 0, 0
				actor["Skills"], actor["Abilities"] = []any{}, []any{}
				// Enemies choose skills by both jobs, and a healer restores a share of its maximum HP.
				for _, key := range []string{"jobs", "original_jobs"} {
					jobs := actor[key].(map[string]any)
					jobs["JobID"], jobs["OldJobID"] = "starter", "starter"
				}
				delete(actor, "temporary")
			} else {
				actor["HP"], actor["Status"] = actor["MaxHP"], ""
				items, _ := actor["ItemDefinitionIDs"].([]any)
				if !slices.Contains(items, any("weapon-63")) {
					actor["ItemDefinitionIDs"] = append(items, "weapon-63")
				}
			}
		}
	})
}

// clearWave attacks the living enemies with explicit commands until none remain.
func (a *scenarioApp) clearWave(runID string, actors map[string]string) {
	a.t.Helper()
	for i := 0; i < 40; i++ {
		for actor, token := range actors {
			a.expireRunInterval(runID, actor)
			a.resetRateLimits(token)
			observed := a.runContext(token, actor)
			foe := ""
			for _, x := range observed.Scene.Data.Run.Actors {
				if x.Enemy {
					foe = x.ID
				}
			}
			if foe == "" {
				return
			}
			a.runCommand(token, actor, observed, "run_operation", map[string]any{"command_id": fmt.Sprintf("attack-%s-v%d", actor[:8], observed.Scene.Data.Run.Version), "operation": "attack", "target_id": foe}, http.StatusOK)
		}
	}
	a.t.Fatal("enemies survived every attack")
}

// A Challenge room runs on the run host through Gateway commands
// (vs_challenge.cgi): the lobby start enrolls round 0, only the leader's first
// すすむ spawns a wave, members fight with their own commands, the lobby name
// enters the hall of fame with the first record (update_record), treasure opens
// per member, and each member leaves on their own (_battle.cgi:1184–1222).
func TestGameplayScenario_ChallengeRun(t *testing.T) {
	t.Parallel()
	// A dedicated database: the hall of fame is one row per shipped stage.
	a := newIsolatedScenarioApp(t)
	leaderToken, leader := a.register()
	memberToken, member := a.register()
	outsiderToken, outsider := a.register()
	ctx := context.Background()
	if _, err := a.db.ExecContext(ctx, `UPDATE characters SET job_level = 1 WHERE id = ?`, leader); err != nil {
		t.Fatal(err)
	}
	a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest")
	a.offered(leaderToken, leader, a.context(leaderToken, leader), "challenge_create", map[string]any{"name": "trial", "stage_id": "1", "speed": 3}, http.StatusOK)
	quest := a.enter(memberToken, member, a.context(memberToken, member), "quest")
	parties := sceneData[struct {
		Parties []questPartyRow `json:"parties"`
	}](t, quest).Parties
	i := slices.IndexFunc(parties, func(p questPartyRow) bool { return p.Name == "trial" })
	if i < 0 {
		t.Fatalf("room not listed: %+v", parties)
	}
	a.offered(memberToken, member, quest, "scene_select", parties[i].SelectParams, http.StatusOK)
	a.offered(memberToken, member, a.context(memberToken, member), "party_join", nil, http.StatusOK)
	a.elapseActionWait(leader)
	a.elapseActionWait(member)

	lobby := a.runContext(leaderToken, leader)
	started := a.runCommand(leaderToken, leader, lobby, "challenge_party_start", nil, http.StatusOK)
	runID, run := started.Result.RunID, started.Context.Scene.Data.Run
	if started.Result.Round != 0 || run == nil || run.RunID != runID || len(run.Actors) != 2 || !submittable(started.Context, "advance") {
		t.Fatalf("lobby start resolved more than enrollment: %+v / %+v", started.Result, run)
	}
	if title := started.Context.Scene.Title; title != "怒羊牧場 Lv.0" {
		t.Fatalf("enrolled leader title = %q, want 怒羊牧場 Lv.0", title)
	}
	// Observation and refresh never advance the run.
	for range 2 {
		got := a.runContext(memberToken, member)
		if run := got.Scene.Data.Run; run == nil || run.Version != started.Result.Version || run.Round != 0 || got.Scene.Title != "怒羊牧場 Lv.0" {
			t.Fatalf("enrolled member title = %q, want 怒羊牧場 Lv.0 at version %d, run = %+v", got.Scene.Title, started.Result.Version, run)
		}
	}
	// Only the leader takes the first すすむ (vs_challenge.cgi:38–40).
	observed := a.runContext(memberToken, member)
	if early := a.runCommand(memberToken, member, observed, "run_operation", map[string]any{"command_id": "m-advance", "operation": "advance"}, http.StatusForbidden); early.Error.Code != "RUN_NOT_LEADER" || early.Context.Scene.Data.Run.Version != observed.Scene.Data.Run.Version {
		t.Fatalf("nonleader first advance: %+v", early)
	}
	both := map[string]string{leader: leaderToken, member: memberToken}
	advance := func(token, actor, key string, round int) runOutcome {
		t.Helper()
		a.expireRunInterval(runID, actor)
		a.resetRateLimits(token)
		out := a.runCommand(token, actor, a.runContext(token, actor), "run_operation", map[string]any{"command_id": key, "operation": "advance"}, http.StatusOK)
		if out.Result.Round != round || submittable(out.Context, "advance") {
			t.Fatalf("advance to round %d: %+v", round, out.Result)
		}
		return out
	}
	first := advance(leaderToken, leader, "wave-1", 1)
	if title := first.Context.Scene.Title; title != "怒羊牧場 Lv.1" {
		t.Fatalf("advanced leader title = %q, want 怒羊牧場 Lv.1", title)
	}
	got := a.runContext(memberToken, member)
	if run := got.Scene.Data.Run; run == nil || run.Version != first.Result.Version || run.Round != 1 || got.Scene.Title != "怒羊牧場 Lv.1" {
		t.Fatalf("advanced member title = %q, want 怒羊牧場 Lv.1 at version %d, run = %+v", got.Scene.Title, first.Result.Version, run)
	}
	a.weakenWave(runID)
	a.clearWave(runID, both)
	// The record (0 on a fresh stage) is beaten on the next すすむ.
	advance(memberToken, member, "wave-2", 2)
	a.assertChallengeRecord(runID, 1)
	var hof struct {
		HighestRound int    `json:"highest_round"`
		PartyName    string `json:"party_name"`
	}
	a.call("", http.MethodGet, "/challenges/hall-of-fame/1", "", http.StatusOK, &hof)
	if hof.HighestRound != 1 || hof.PartyName != "trial" {
		t.Fatalf("hall of fame: %+v", hof)
	}
	a.weakenWave(runID)
	a.clearWave(runID, both)

	// A treasure wave: one box per living member, each opened with しらべる.
	a.editRun(runID, func(state map[string]any) {
		state["boxes"] = []any{map[string]any{"id": "box-1", "name": "宝箱", "item_id": "item-004"}, map[string]any{"id": "box-2", "name": "宝箱", "item_id": "item-005"}}
	})
	a.expireRunInterval(runID, member)
	a.resetRateLimits(leaderToken, memberToken, outsiderToken)
	before := a.runContext(memberToken, member)
	chest := map[string]any{"command_id": "m-chest", "box_id": "box-1"}
	opened := a.runCommand(memberToken, member, before, "run_chest", chest, http.StatusOK)
	if opened.Result.Box == nil || opened.Result.Box.OpenedBy != member {
		t.Fatalf("chest: %+v", opened.Result)
	}
	// An identical retry replays the receipt; the same identity with other input,
	// or a stale version, is rejected without mutation.
	if again := a.runCommand(memberToken, member, before, "run_chest", chest, http.StatusOK); again.Result.Version != opened.Result.Version || again.Result.Box == nil || *again.Result.Box != *opened.Result.Box {
		t.Fatalf("chest replay: %+v / %+v", again.Result, opened.Result)
	}
	if reused := a.runCommand(memberToken, member, before, "run_chest", map[string]any{"command_id": "m-chest", "box_id": "box-2"}, http.StatusConflict); reused.Error.Code != "RUN_CONFLICT" || reused.Context.Scene.Data.Run.Version != opened.Result.Version {
		t.Fatalf("reused identity: %+v", reused)
	}
	a.expireRunInterval(runID, leader)
	stale := a.runContext(leaderToken, leader)
	stale.AvailableActions[slices.IndexFunc(stale.AvailableActions, func(o struct {
		Action         string          `json:"action"`
		ParamsTemplate map[string]any  `json:"params_template"`
		ParamsSchema   json.RawMessage `json:"params_schema"`
	}) bool {
		return o.Action == "run_chest"
	})].ParamsTemplate["version"] = before.Scene.Data.Run.Version
	if out := a.runCommand(leaderToken, leader, stale, "run_chest", map[string]any{"command_id": "l-stale", "box_id": "box-2"}, http.StatusConflict); out.Error.Code != "RUN_CONFLICT" || out.Context.Scene.Data.Run.Version != opened.Result.Version {
		t.Fatalf("stale command: %+v", out)
	}
	// An outsider cannot command the run.
	body, err := json.Marshal(map[string]any{"action": "run_exit", "params": map[string]any{"run_id": runID, "version": opened.Result.Version, "command_id": "o-exit"}})
	if err != nil {
		t.Fatal(err)
	}
	a.call(outsiderToken, http.MethodPost, "/api/v1/characters/"+outsider+"/actions", string(body), http.StatusConflict, nil)
	if v := a.runContext(leaderToken, leader).Scene.Data.Run.Version; v != opened.Result.Version {
		t.Fatalf("foreign command mutated the run: %d", v)
	}

	// Individual exit: the member continues as leader until the last exit.
	a.expireRunInterval(runID, leader)
	if exited := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "run_exit", map[string]any{"command_id": "l-exit"}, http.StatusOK); exited.Result.Disposition != "exit" || exited.Context.Scene.Data.Run != nil {
		t.Fatalf("leader exit: %+v", exited)
	}
	if rest := a.runContext(memberToken, member); rest.Scene.Data.Run == nil || rest.Scene.Data.Run.LeaderID != member {
		t.Fatalf("member did not continue as leader: %+v", rest.Scene.Data.Run)
	}
	a.expireRunInterval(runID, member)
	if last := a.runCommand(memberToken, member, a.runContext(memberToken, member), "run_exit", map[string]any{"command_id": "m-exit"}, http.StatusOK); last.Result.Disposition != "exit" || last.Context.Scene.Data.Run != nil {
		t.Fatalf("last exit: %+v", last)
	}
	var remaining int
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_enrollments WHERE run_id = ?`, runID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("run kept %d enrollments", remaining)
	}
	deadline := a.holdActionWait(leader)
	defer a.elapseActionWait(leader)
	if late := a.runCommand(leaderToken, leader, lobby, "challenge_party_start", nil, http.StatusOK); late.Result != started.Result || late.Context.Scene.Data.Run != nil {
		t.Fatalf("replay after exit: %+v", late)
	}
	if got := a.actionWaitDeadline(leader); got != deadline {
		t.Fatalf("replay changed the current wait deadline from %d to %d", deadline, got)
	}
}
