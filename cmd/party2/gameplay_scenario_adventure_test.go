package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
)

type matchWins struct {
	TeamID string `json:"team_id"`
	Name   string `json:"name"`
	Wins   int    `json:"wins"`
}

// runObserved is the part of the context a normal-adventure journey reads.
type runObserved struct {
	Character struct {
		Tired int `json:"tired"`
	} `json:"character"`
	Scene struct {
		Kind  string `json:"kind"`
		Title string `json:"title"`
		Data  struct {
			Stages     []apihttp.QuestStage `json:"stages"`
			Activities []struct {
				Kind    string   `json:"kind"`
				ID      string   `json:"id"`
				Actions []string `json:"actions"`
			} `json:"activities"`
			PvP, GvG *struct {
				Actors []struct {
					ID     string `json:"id"`
					TeamID string `json:"team_id"`
					Leader bool   `json:"leader"`
				} `json:"actors"`
			}
			Run *struct {
				RunID        string `json:"run_id"`
				Version      int    `json:"version"`
				Round        int    `json:"round"`
				LeaderID     string `json:"leader_id"`
				SelfVitality *struct {
					HP int `json:"hp"`
				} `json:"self_vitality"`
				PvP *struct {
					RoomName   string      `json:"room_name"`
					TargetWins int         `json:"target_wins"`
					Wins       []matchWins `json:"wins"`
					State      string      `json:"state"`
					Winner     *struct {
						Name string `json:"name"`
					} `json:"winner"`
				} `json:"pvp"`
				Operations []struct {
					Operation   string `json:"operation"`
					Submittable bool   `json:"submittable"`
				} `json:"operations"`
				Actors []struct {
					ID    string `json:"id"`
					Enemy bool   `json:"enemy"`
				} `json:"actors"`
			} `json:"run"`
		} `json:"data"`
		PlaceLog []struct {
			Name string `json:"name"`
			Text string `json:"text"`
		} `json:"place_log"`
	} `json:"scene"`
	AvailableActions []struct {
		Action         string          `json:"action"`
		ParamsTemplate map[string]any  `json:"params_template"`
		ParamsSchema   json.RawMessage `json:"params_schema"`
	} `json:"available_actions"`
}

type runOutcome struct {
	Result struct {
		RunID       string `json:"run_id"`
		CommandID   string `json:"command_id"`
		Version     int    `json:"version"`
		Round       int    `json:"round"`
		Disposition string `json:"disposition"`
		Replay      string `json:"replay"`
		Box         *struct {
			OpenedBy    string `json:"opened_by"`
			ItemID      string `json:"item_id"`
			DeliveredTo string `json:"delivered_to"`
		} `json:"box"`
		Recipient struct {
			Applied struct {
				EXP int `json:"experience"`
			} `json:"applied"`
			Inspected int `json:"inspected"`
		} `json:"recipient"`
	} `json:"result"`
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
	Context runObserved `json:"context"`
}

func (a *scenarioApp) runContext(token, hero string) runObserved {
	a.t.Helper()
	var c runObserved
	a.call(token, http.MethodGet, "/api/v1/characters/"+hero+"/context", "", http.StatusOK, &c)
	return c
}

// runCommand issues an offered run command with its observed identity.
func (a *scenarioApp) runCommand(token, hero string, observed runObserved, action string, inputs map[string]any, wantStatus int) runOutcome {
	a.t.Helper()
	var params map[string]any
	for _, offered := range observed.AvailableActions {
		if offered.Action == action {
			params = map[string]any{}
			for k, v := range offered.ParamsTemplate {
				params[k] = v
			}
		}
	}
	if params == nil {
		a.t.Fatalf("%s is not offered: %+v", action, observed.AvailableActions)
	}
	for k, v := range inputs {
		params[k] = v
	}
	body, err := json.Marshal(map[string]any{"action": action, "params": params})
	if err != nil {
		a.t.Fatal(err)
	}
	var out runOutcome
	a.call(token, http.MethodPost, "/api/v1/characters/"+hero+"/actions", string(body), wantStatus, &out)
	return out
}

// expireRunInterval ends actor's per-actor action interval through the run
// store, so the interval stays under test without a wall-clock wait.
func (a *scenarioApp) expireRunInterval(runID, actor string) {
	a.t.Helper()
	a.editRun(runID, func(state map[string]any) {
		last, _ := state["last_actions"].(map[string]any)
		if last == nil {
			last = map[string]any{}
		}
		last[actor] = time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
		state["last_actions"] = last
	})
}

func requireQuestStageID(t testing.TB, stages []apihttp.QuestStage, wantID string) string {
	t.Helper()
	i := slices.IndexFunc(stages, func(s apihttp.QuestStage) bool { return s.ID == wantID })
	if i < 0 {
		t.Fatalf("required quest stage %q is not offered: %+v", wantID, stages)
	}
	return stages[i].ID
}

func offeredQuestStageID(t testing.TB, observed scenarioContext, wantID string) string {
	t.Helper()
	stages := sceneData[struct {
		Stages []apihttp.QuestStage `json:"stages"`
	}](t, observed).Stages
	return requireQuestStageID(t, stages, wantID)
}

type fatalCaptureTB struct {
	testing.TB
	message string
}

func (f *fatalCaptureTB) Helper() {}

func (f *fatalCaptureTB) Fatalf(format string, args ...any) {
	f.message = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func TestQuestStageSelection(t *testing.T) {
	t.Parallel()

	reordered := []apihttp.QuestStage{
		{ID: "stage-02", Name: "沼"},
		{ID: "stage-01", Name: "森"},
		{ID: "stage-00", Name: "平原"},
	}
	if got := requireQuestStageID(t, reordered, "stage-00"); got != "stage-00" {
		t.Fatalf("requireQuestStageID(stage-00) = %q, want stage-00", got)
	}
	if got := requireQuestStageID(t, reordered, "stage-01"); got != "stage-01" {
		t.Fatalf("requireQuestStageID(stage-01) = %q, want stage-01", got)
	}

	var reorderedCtx scenarioContext
	reorderedCtx.Scene.LocationID = "quest"
	reorderedCtx.Scene.Data = json.RawMessage(`{"stages":[{"id":"stage-01","name":"森"},{"id":"stage-00","name":"平原"}]}`)
	if got := offeredQuestStageID(t, reorderedCtx, "stage-00"); got != "stage-00" {
		t.Fatalf("offeredQuestStageID(stage-00) = %q, want stage-00", got)
	}
	if got := offeredQuestStageID(t, reorderedCtx, "stage-01"); got != "stage-01" {
		t.Fatalf("offeredQuestStageID(stage-01) = %q, want stage-01", got)
	}

	assertMissingFails := func(name string, call func(tb testing.TB)) {
		t.Helper()
		capture := &fatalCaptureTB{TB: t}
		done := make(chan struct{})
		completed := false
		go func() {
			defer close(done)
			call(capture)
			completed = true
		}()
		<-done
		if completed || !strings.Contains(capture.message, "stage-01") {
			t.Fatalf("%s: completed=%v message=%q, want fatal mentioning stage-01", name, completed, capture.message)
		}
	}

	assertMissingFails("requireQuestStageID missing", func(tb testing.TB) {
		requireQuestStageID(tb, []apihttp.QuestStage{{ID: "stage-00", Name: "平原"}}, "stage-01")
	})
	assertMissingFails("requireQuestStageID empty", func(tb testing.TB) {
		requireQuestStageID(tb, nil, "stage-01")
	})
	assertMissingFails("offeredQuestStageID missing", func(tb testing.TB) {
		var missingCtx scenarioContext
		missingCtx.Scene.LocationID = "quest"
		missingCtx.Scene.Data = json.RawMessage(`{"stages":[{"id":"stage-00","name":"平原"}]}`)
		offeredQuestStageID(tb, missingCtx, "stage-01")
	})
}

func submittable(o runObserved, operation string) bool {
	return o.Scene.Data.Run != nil && slices.ContainsFunc(o.Scene.Data.Run.Operations, func(op struct {
		Operation   string `json:"operation"`
		Submittable bool   `json:"submittable"`
	}) bool {
		return op.Operation == operation && op.Submittable
	})
}

// A solo normal run starts at floor 0 without combat, advances one encounter
// per explicit command, enforces the per-actor interval, survives a restart
// and settles one participant's exit; the exit receipt stays replayable.
func TestGameplayScenario_NormalAdventureSoloRun(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, hero := a.register()

	a.enter(token, hero, a.context(token, hero), "quest")
	quest := a.runContext(token, hero)
	started := a.runCommand(token, hero, quest, "adventure_start", map[string]any{"name": questName("solo-quest"), "stage_id": requireQuestStageID(t, quest.Scene.Data.Stages, "stage-00"), "speed": 3, "command_id": "start-1"}, http.StatusOK)
	run := started.Context.Scene.Data.Run
	if started.Result.Version != 1 || started.Result.Round != 0 || run == nil || run.Round != 0 || run.LeaderID != hero ||
		slices.ContainsFunc(run.Actors, func(a struct {
			ID    string `json:"id"`
			Enemy bool   `json:"enemy"`
		}) bool {
			return a.Enemy
		}) || !submittable(started.Context, "advance") {
		t.Fatalf("start resolved more than enrollment: %+v / %+v", started.Result, run)
	}
	runID := started.Result.RunID
	a.elapseActionWait(hero)

	// Round 0 offers ＠さそう into the quest place (_skill.cgi:161-162).
	if !submittable(started.Context, "invite") {
		t.Fatalf("round-0 invite: %+v", run.Operations)
	}
	a.runCommand(token, hero, a.runContext(token, hero), "run_invite", nil, http.StatusOK)

	advanced := a.runCommand(token, hero, a.runContext(token, hero), "run_operation", map[string]any{"command_id": "advance-1", "operation": "advance"}, http.StatusOK)
	if advanced.Result.Round != 1 || advanced.Context.Scene.Data.Run.Round != 1 || !submittable(advanced.Context, "attack") || submittable(advanced.Context, "advance") ||
		slices.ContainsFunc(advanced.Context.AvailableActions, func(o struct {
			Action         string          `json:"action"`
			ParamsTemplate map[string]any  `json:"params_template"`
			ParamsSchema   json.RawMessage `json:"params_schema"`
		}) bool {
			return o.Action == "run_invite"
		}) {
		t.Fatalf("advance: %+v / %+v", advanced.Result, advanced.Context.Scene.Data.Run)
	}

	// The per-actor interval rejects before mutation (_battle.cgi:641–644).
	observed := a.runContext(token, hero)
	foe := ""
	for _, actor := range observed.Scene.Data.Run.Actors {
		if actor.Enemy {
			foe = actor.ID
		}
	}
	early := a.runCommand(token, hero, observed, "run_operation", map[string]any{"command_id": "attack-early", "operation": "attack", "target_id": foe}, http.StatusConflict)
	if early.Error.Code != "RUN_COOLDOWN" || early.Context.Scene.Data.Run.Version != observed.Scene.Data.Run.Version {
		t.Fatalf("interval: %+v", early)
	}
	a.expireRunInterval(runID, hero)
	attacked := a.runCommand(token, hero, observed, "run_operation", map[string]any{"command_id": "attack-1", "operation": "attack", "target_id": foe}, http.StatusOK)
	if attacked.Result.Version != observed.Scene.Data.Run.Version+1 {
		t.Fatalf("attack: %+v", attacked.Result)
	}

	// SQL owns the run: a new process observes the same run without advancing it.
	a.restart()
	for range 2 {
		if again := a.runContext(token, hero); again.Scene.Data.Run == nil || again.Scene.Data.Run.Version != attacked.Result.Version {
			t.Fatalf("after restart: %+v", again.Scene.Data.Run)
		}
	}

	a.expireRunInterval(runID, hero)
	beforeExit := a.runContext(token, hero)
	exitParams := map[string]any{"command_id": "exit-1"}
	exited := a.runCommand(token, hero, beforeExit, "run_exit", exitParams, http.StatusOK)
	// Exit fatigue is round × 3 + 1 (_battle.cgi:1187–1188).
	if exited.Result.Disposition != "exit" || exited.Context.Scene.Data.Run != nil || exited.Context.Character.Tired != beforeExit.Character.Tired+4 {
		t.Fatalf("exit: %+v tired %d→%d", exited.Result, beforeExit.Character.Tired, exited.Context.Character.Tired)
	}
	var stored int
	if err := a.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM run_enrollments WHERE run_id = ? AND character_id = ?`, runID, hero).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Fatalf("exit kept enrollment: %d", stored)
	}

	// The departed actor can still resolve that exit by identical retry.
	replayed := a.runCommand(token, hero, beforeExit, "run_exit", exitParams, http.StatusOK)
	if replayed.Result != exited.Result || replayed.Context.Character.Tired != exited.Context.Character.Tired {
		t.Fatalf("exit replay: %+v / %+v", replayed.Result, exited.Result)
	}

	// The exit's [> Replay window shows its owner the copied run, and nobody else's.
	if exited.Result.Replay != "saved" {
		t.Fatalf("exit saved no replay: %+v", exited.Result)
	}
	type replayData struct {
		CopyID  string `json:"copy_id"`
		Pending bool   `json:"pending"`
		Total   int    `json:"total"`
		Scenes  []struct {
			Title   string `json:"title"`
			Members []struct {
				Name string `json:"name"`
			} `json:"members"`
			Comments []struct {
				Text string `json:"text"`
			} `json:"comments"`
		} `json:"scenes"`
	}
	watch := func(token, actor string) replayData {
		t.Helper()
		a.elapseActionWait(actor)
		return sceneData[replayData](t, a.enter(token, actor, a.context(token, actor), "replay"))
	}
	watched := watch(token, hero)
	if watched.CopyID == "" || watched.Pending || watched.Total != len(watched.Scenes) || watched.Total < 2 {
		t.Fatalf("replay: %+v", watched)
	}
	for _, s := range watched.Scenes {
		if s.Title == "" || len(s.Members) == 0 || len(s.Comments) == 0 || s.Comments[0].Text == "" {
			t.Fatalf("replay scene: %+v", s)
		}
	}
	otherToken, other := a.register()
	a.enter(otherToken, other, a.context(otherToken, other), "quest")
	if got := watch(otherToken, other); got.CopyID != "" || got.Total != 0 || len(got.Scenes) != 0 {
		t.Fatalf("another character's replay: %+v", got)
	}
	a.call(otherToken, http.MethodGet, "/api/v1/characters/"+hero+"/context", "", http.StatusForbidden, nil)
}

// A ready Party enrolls through the leader's Gateway start. Only the leader
// takes the first advance (vs_monster.cgi:37–82); members act on their own
// interval, and one participant's exit leaves the other continuing as leader
// until the last exit disposes the room (_battle.cgi:1184–1227,1330–1345).
func TestGameplayScenario_NormalAdventurePartyRun(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	questRoom := questName("scenario")
	leaderToken, leader := a.register()
	memberToken, member := a.register()

	// Only the creator meets stage-01's gate; a joiner and the start never
	// re-check it (quest.cgi:518–524, add_member, vs_monster.cgi:56–82).
	if _, err := a.db.ExecContext(context.Background(), `UPDATE characters SET level = 3 WHERE id = ?`, leader); err != nil {
		t.Fatal(err)
	}
	// Both meet at 冒険に出る: the leader creates, the member selects the lobby and joins.
	leaderQuest := a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest")
	a.offered(leaderToken, leader, leaderQuest, "party_create", map[string]any{"name": questRoom, "stage_id": offeredQuestStageID(t, leaderQuest, "stage-01"), "speed": 3, "max_members": 4}, http.StatusOK)
	quest := a.enter(memberToken, member, a.context(memberToken, member), "quest")
	parties := sceneData[struct {
		Parties []questPartyRow `json:"parties"`
	}](t, quest).Parties
	i := slices.IndexFunc(parties, func(p questPartyRow) bool { return p.Name == questRoom })
	if i < 0 || len(parties[i].MemberNames) != 1 {
		t.Fatalf("lobby not listed: %+v", parties)
	}
	a.offered(memberToken, member, quest, "party_join", parties[i].JoinParams, http.StatusOK)
	// ＠パーティー and ＠さんか end in reload, which starts the action wait (system.cgi:438–440).
	a.elapseActionWait(leader)
	a.elapseActionWait(member)

	lobby := a.runContext(leaderToken, leader)
	started := a.runCommand(leaderToken, leader, lobby, "party_start", nil, http.StatusOK)
	runID := started.Result.RunID
	if started.Result.Round != 0 || started.Context.Scene.Data.Run == nil || started.Context.Scene.Data.Run.RunID != runID {
		t.Fatalf("party start: %+v", started)
	}
	observed := a.runContext(memberToken, member)
	if observed.Scene.Data.Run == nil || observed.Scene.Data.Run.RunID != runID || len(observed.Scene.Data.Run.Actors) != 2 {
		t.Fatalf("member does not observe the run: %+v", observed.Scene)
	}
	// An outsider at 冒険に出る sees the in-progress run's public row (quest.cgi:151–155).
	watcherToken, watcher := a.register()
	runs := sceneData[struct {
		Runs []struct {
			Name        string   `json:"name"`
			StageName   string   `json:"stage_name"`
			MemberNames []string `json:"member_names"`
			MaxMembers  int      `json:"max_members"`
		} `json:"runs"`
	}](t, a.enter(watcherToken, watcher, a.context(watcherToken, watcher), "quest")).Runs
	if j := slices.IndexFunc(runs, func(r struct {
		Name        string   `json:"name"`
		StageName   string   `json:"stage_name"`
		MemberNames []string `json:"member_names"`
		MaxMembers  int      `json:"max_members"`
	}) bool {
		return r.Name == questRoom
	}); j < 0 || len(runs[j].MemberNames) != 2 || runs[j].MaxMembers != 4 || runs[j].StageName == "" {
		t.Fatalf("run not listed: %+v", runs)
	}
	early := a.runCommand(memberToken, member, observed, "run_operation", map[string]any{"command_id": "m-advance", "operation": "advance"}, http.StatusForbidden)
	if early.Error.Code != "RUN_NOT_LEADER" || early.Context.Scene.Data.Run.Version != observed.Scene.Data.Run.Version {
		t.Fatalf("nonleader first advance: %+v", early)
	}

	a.elapseActionWait(leader)
	advanced := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "run_operation", map[string]any{"command_id": "l-advance", "operation": "advance"}, http.StatusOK)
	if advanced.Result.Round != 1 {
		t.Fatalf("leader advance: %+v", advanced.Result)
	}
	// A lost start response is resolved by resending the identical party_start
	// after later commands; the member can neither read nor reuse it.
	startParams := map[string]any{"party_id": lobby.Scene.Data.Activities[0].ID}
	var resent runOutcome
	body, err := json.Marshal(map[string]any{"action": "party_start", "params": startParams})
	if err != nil {
		t.Fatal(err)
	}
	a.call(leaderToken, http.MethodPost, "/api/v1/characters/"+leader+"/actions", string(body), http.StatusOK, &resent)
	if resent.Result.RunID != runID || resent.Result.Version != started.Result.Version || resent.Result.Round != started.Result.Round {
		t.Fatalf("resent party_start: %+v, want %+v", resent.Result, started.Result)
	}
	a.call(memberToken, http.MethodPost, "/api/v1/characters/"+member+"/actions", string(body), http.StatusConflict, nil)
	observed = a.runContext(memberToken, member)
	foe := ""
	for _, actor := range observed.Scene.Data.Run.Actors {
		if actor.Enemy {
			foe = actor.ID
		}
	}
	acted := a.runCommand(memberToken, member, observed, "run_operation", map[string]any{"command_id": "m-attack", "operation": "attack", "target_id": foe}, http.StatusOK)
	if acted.Result.Version != observed.Scene.Data.Run.Version+1 {
		t.Fatalf("member action: %+v", acted.Result)
	}

	a.expireRunInterval(runID, leader)
	leaderExit := map[string]any{"command_id": "l-exit"}
	beforeExit := a.runContext(leaderToken, leader)
	if exited := a.runCommand(leaderToken, leader, beforeExit, "run_exit", leaderExit, http.StatusOK); exited.Result.Disposition != "exit" || exited.Context.Scene.Data.Run != nil {
		t.Fatalf("leader exit: %+v", exited)
	}
	observed = a.runContext(memberToken, member)
	if observed.Scene.Data.Run == nil || observed.Scene.Data.Run.LeaderID != member || len(observed.Scene.Data.Run.Actors) == 0 ||
		slices.ContainsFunc(observed.Scene.Data.Run.Actors, func(a struct {
			ID    string `json:"id"`
			Enemy bool   `json:"enemy"`
		}) bool {
			return a.ID == leader
		}) {
		t.Fatalf("member did not continue as leader without the exited actor: %+v", observed.Scene.Data.Run)
	}
	// Another participant cannot read or reuse the leader's receipt.
	foreign := a.runCommand(memberToken, member, observed, "run_exit", leaderExit, http.StatusForbidden)
	if foreign.Error.Code != "RUN_FORBIDDEN" || foreign.Context.Scene.Data.Run.Version != observed.Scene.Data.Run.Version {
		t.Fatalf("foreign receipt: %+v", foreign)
	}

	a.expireRunInterval(runID, member)
	if last := a.runCommand(memberToken, member, a.runContext(memberToken, member), "run_exit", map[string]any{"command_id": "m-exit"}, http.StatusOK); last.Result.Disposition != "exit" || last.Context.Scene.Data.Run != nil {
		t.Fatalf("last exit: %+v", last)
	}
	var remaining int
	if err := a.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM run_enrollments WHERE run_id = ?`, runID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("run kept %d enrollments after the last exit", remaining)
	}

	quest = a.context(leaderToken, leader)
	if !quest.offers("party_create") {
		quest = a.enter(leaderToken, leader, quest, "quest")
	}
	a.offered(leaderToken, leader, quest, "party_create", map[string]any{"name": questName("next-lobby"), "stage_id": offeredQuestStageID(t, quest, "stage-00"), "speed": 3, "max_members": 4}, http.StatusOK)
	defer func() {
		a.resetRateLimits(leaderToken)
		a.elapseActionWait(leader)
		a.offered(leaderToken, leader, a.context(leaderToken, leader), "party_leave", nil, http.StatusOK)
	}()
	newLobby := a.runContext(leaderToken, leader).Scene.Data.Activities[0].ID
	deadline := a.holdActionWait(leader)
	if fresh := a.command(leaderToken, leader, "party_start", map[string]any{"party_id": newLobby}, http.StatusConflict); fresh.Error.Code != "ACTION_WAIT" {
		t.Fatalf("fresh lobby start: %+v", fresh.Error)
	}
	late := a.runCommand(leaderToken, leader, lobby, "party_start", nil, http.StatusOK)
	if late.Result != started.Result || late.Context.Scene.Data.Run != nil || len(late.Context.Scene.Data.Activities) != 1 || late.Context.Scene.Data.Activities[0].ID != newLobby {
		t.Fatalf("replay changed the new lobby or result: %+v", late)
	}
	if got := a.actionWaitDeadline(leader); got != deadline {
		t.Fatalf("replay changed the current wait deadline from %d to %d", deadline, got)
	}
}
