package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

func TestGatewayReplaysSoloStart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ action, stage, initialTitle, advancedTitle string }{
		{"adventure_start", "stage-00", "冒険", "冒険"},
		{"challenge_start", "0", "最弱逆襲 Lv.0", "最弱逆襲 Lv.1"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			a := newScenarioApp(t)
			token, actor := a.register()
			foreignToken, foreign := a.register()
			ctx := context.Background()
			quest := a.enter(token, actor, a.context(token, actor), "quest")
			params := map[string]any{"command_id": "start", "name": "solo-quest", "stage_id": tc.stage, "speed": 3}
			first := a.offered(token, actor, quest, tc.action, params, http.StatusOK)
			exited := false
			t.Cleanup(func() {
				if !exited {
					a.resetRateLimits(token)
					a.elapseActionWait(actor)
					a.runCommand(token, actor, a.runContext(token, actor), "run_exit", map[string]any{"command_id": "exit"}, http.StatusOK)
				}
			})
			if first.Context.offers(tc.action) {
				t.Fatal("solo start still offered after enrollment")
			}
			waits := timer.NewService(a.valkey)
			if err := waits.ImposeLockUntil(ctx, timer.CategoryActionWait, actor, time.Now().Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
			if again := a.command(token, actor, tc.action, params, http.StatusOK); string(again.Result) != string(first.Result) {
				t.Fatalf("replay result %s, want %s", again.Result, first.Result)
			}
			params["stage_id"] = "unknown-stage"
			if changed := a.command(token, actor, tc.action, params, http.StatusConflict); changed.Error.Code != "RUN_CONFLICT" {
				t.Fatalf("changed input: %s", changed.Error.Code)
			}
			params["stage_id"], params["command_id"] = tc.stage, "new-start"
			if fresh := a.command(token, actor, tc.action, params, http.StatusConflict); fresh.Error.Code != "ACTION_WAIT" {
				t.Fatalf("fresh identity during action wait: %s", fresh.Error.Code)
			}
			params["command_id"] = "start"
			if other := a.command(foreignToken, foreign, tc.action, params, http.StatusConflict); other.Error.Code != "ACTION_UNAVAILABLE" || other.Result != nil {
				t.Fatalf("foreign replay: %+v", other)
			}
			body, err := json.Marshal(map[string]any{"action": tc.action, "params": params})
			if err != nil {
				t.Fatal(err)
			}
			a.call(foreignToken, http.MethodPost, "/api/v1/characters/"+actor+"/actions", string(body), http.StatusForbidden, nil)
			a.elapseActionWait(actor)
			if again := a.command(token, actor, tc.action, params, http.StatusOK); string(again.Result) != string(first.Result) {
				t.Fatalf("retry after the wait: %s, want %s", again.Result, first.Result)
			}
			if remaining, err := waits.GetRemainingLock(ctx, timer.CategoryActionWait, actor); err != nil || remaining > 0 {
				t.Fatalf("retry started a wait: %v, %v", remaining, err)
			}
			observed := a.runContext(token, actor)
			if run := observed.Scene.Data.Run; run == nil || run.Version != 1 || run.Round != 0 || len(run.Actors) != 1 || run.Actors[0].ID != actor {
				t.Fatalf("retries changed enrollment: %+v", run)
			}
			if observed.Scene.Title != tc.initialTitle {
				t.Fatalf("enrolled title = %q, want %q", observed.Scene.Title, tc.initialTitle)
			}
			advanced := a.runCommand(token, actor, observed, "run_operation", map[string]any{"command_id": "advance", "operation": "advance"}, http.StatusOK)
			a.expireRunInterval(advanced.Result.RunID, actor)
			a.resetRateLimits(token)
			observed = a.runContext(token, actor)
			if run := observed.Scene.Data.Run; run == nil || run.Version != advanced.Result.Version || run.Round != 1 || observed.Scene.Title != tc.advancedTitle {
				t.Fatalf("advanced title = %q, want %q at round 1 and version %d, run = %+v", observed.Scene.Title, tc.advancedTitle, advanced.Result.Version, run)
			}
			a.runCommand(token, actor, observed, "run_exit", map[string]any{"command_id": "exit"}, http.StatusOK)
			exited = true
			if late := a.command(token, actor, tc.action, params, http.StatusOK); string(late.Result) != string(first.Result) {
				t.Fatalf("replay after exit: %s, want %s", late.Result, first.Result)
			}
			if run := a.runContext(token, actor).Scene.Data.Run; run != nil {
				t.Fatalf("replay enrolled a new run: %+v", run)
			}
		})
	}
}

// editRun rewrites a run's stored snapshot: explicit setup for states that
// would take many commands to reach.
func (a *scenarioApp) editRun(runID string, edit func(state map[string]any)) {
	a.t.Helper()
	ctx := context.Background()
	var raw []byte
	if err := a.db.QueryRowContext(ctx, `SELECT state_json FROM runs WHERE run_id = ?`, runID).Scan(&raw); err != nil {
		a.t.Fatal(err)
	}
	var state map[string]any
	var verbatim struct {
		Admission json.RawMessage `json:"admission"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		a.t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &verbatim); err != nil {
		a.t.Fatal(err)
	}
	edit(state)
	// A save requires the admission to match admission_json byte for byte.
	if verbatim.Admission != nil {
		state["admission"] = verbatim.Admission
	}
	raw, err := json.Marshal(state)
	if err != nil {
		a.t.Fatal(err)
	}
	if _, err := a.db.ExecContext(ctx, `UPDATE runs SET state_json = ? WHERE run_id = ?`, raw, runID); err != nil {
		a.t.Fatal(err)
	}
}

func offeredEnum(t *testing.T, o runObserved, action, field string) []string {
	t.Helper()
	var raw json.RawMessage
	for _, a := range o.AvailableActions {
		if a.Action == action {
			raw = a.ParamsSchema
		}
	}
	if raw == nil {
		t.Fatalf("%s is not offered: %+v", action, o.Scene.Data.Run)
	}
	var schema struct {
		Properties map[string]struct{ Enum []string } `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	return schema.Properties[field].Enum
}

// The production observation offers what the run host executes: an asset
// callback needs the requester's asset view (#1359) and しらべる needs an
// unopened box target (vs_monster.cgi:37–41; _npc_action.cgi:5–85).
func TestNormalRunGatewayObservationMatchesExecution(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, hero := a.register()
	a.enter(token, hero, a.context(token, hero), "quest")
	started := a.runCommand(token, hero, a.runContext(token, hero), "adventure_start", map[string]any{"name": "solo-quest", "stage_id": "stage-00", "speed": 3, "command_id": "start"}, http.StatusOK)
	runID := started.Result.RunID
	a.elapseActionWait(hero)
	a.runCommand(token, hero, a.runContext(token, hero), "run_operation", map[string]any{"command_id": "advance", "operation": "advance"}, http.StatusOK)

	// job7's coin strike spends the wallet, so it executes only in an asset session.
	a.editRun(runID, func(state map[string]any) {
		for _, raw := range state["battle"].(map[string]any)["actors"].([]any) {
			if actor := raw.(map[string]any); actor["ID"] == hero {
				actor["jobs"] = map[string]any{"JobID": "job-07", "SP": 7}
				actor["MP"], actor["MaxMP"] = 10, 10
			}
		}
	})
	a.expireRunInterval(runID, hero)
	observed := a.runContext(token, hero)
	if !slices.Contains(offeredEnum(t, observed, "run_operation", "operation"), "job-7-entry-2") {
		t.Fatalf("asset callback not submittable: %+v", observed.Scene.Data.Run.Operations)
	}
	foe := ""
	for _, actor := range observed.Scene.Data.Run.Actors {
		if actor.Enemy && actor.HP > 0 {
			foe = actor.ID
		}
	}
	struck := a.runCommand(token, hero, observed, "run_operation", map[string]any{"command_id": "coin", "operation": "job-7-entry-2", "target_id": foe}, http.StatusOK)
	if struck.Result.Version != observed.Scene.Data.Run.Version+1 {
		t.Fatalf("coin strike: %+v", struck.Result)
	}

	a.editRun(runID, func(state map[string]any) {
		state["round"], state["enemies"] = 11, []any{}
		state["boxes"] = []any{map[string]any{"id": "box-1", "name": "宝箱", "item_id": "item-001"}}
	})
	a.expireRunInterval(runID, hero)
	observed = a.runContext(token, hero)
	if boxes := offeredEnum(t, observed, "run_chest", "box_id"); !slices.Equal(boxes, []string{"box-1"}) {
		t.Fatalf("offered boxes: %v", boxes)
	}
	opened := a.runCommand(token, hero, observed, "run_chest", map[string]any{"command_id": "open", "box_id": "box-1"}, http.StatusOK)
	if opened.Result.Box == nil || opened.Result.Box.OpenedBy != hero || opened.Result.Box.ItemID != "item-001" {
		t.Fatalf("chest: %+v", opened.Result)
	}
	a.expireRunInterval(runID, hero)
	a.runCommand(token, hero, a.runContext(token, hero), "run_exit", map[string]any{"command_id": "exit"}, http.StatusOK)
}

type failValkeySet struct {
	valkey.Client
	key string
}

func (f failValkeySet) Do(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
	cmds := cmd.Commands()
	if len(cmds) >= 2 && cmds[0] == "SET" && cmds[1] == f.key {
		return valkeytest.MakeErrorResult(errors.New("sleep penalty projection unavailable"))
	}
	return f.Client.Do(ctx, cmd)
}

func postRunCommand(a *scenarioApp, token, actor, action string, params any, wantStatus int) runOutcome {
	a.t.Helper()
	body, err := json.Marshal(map[string]any{"action": action, "params": params})
	if err != nil {
		a.t.Fatal(err)
	}
	var out runOutcome
	a.call(token, http.MethodPost, "/api/v1/characters/"+actor+"/actions", string(body), wantStatus, &out)
	return out
}

func TestGatewayReplaysInRunCommandsDuringActionWait(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, actor := a.register()
	foreignToken, foreign := a.register()
	ctx := context.Background()

	a.enter(token, actor, a.context(token, actor), "quest")
	started := a.runCommand(token, actor, a.runContext(token, actor), "adventure_start", map[string]any{"name": "replay-run", "stage_id": "stage-00", "speed": 3, "command_id": "start"}, http.StatusOK)
	runID := started.Result.RunID
	a.elapseActionWait(actor)

	opObs := a.runContext(token, actor)
	opParams := map[string]any{"run_id": runID, "version": opObs.Scene.Data.Run.Version, "command_id": "advance", "operation": "advance"}
	opFirst := a.runCommand(token, actor, opObs, "run_operation", map[string]any{"command_id": "advance", "operation": "advance"}, http.StatusOK)

	a.editRun(runID, func(state map[string]any) {
		state["round"], state["enemies"] = 11, []any{}
		state["boxes"] = []any{map[string]any{"id": "box-1", "name": "宝箱", "item_id": "item-001"}}
	})
	a.expireRunInterval(runID, actor)
	chestObs := a.runContext(token, actor)
	chestParams := map[string]any{"run_id": runID, "version": chestObs.Scene.Data.Run.Version, "command_id": "open", "box_id": "box-1"}
	chestFirst := a.runCommand(token, actor, chestObs, "run_chest", map[string]any{"command_id": "open", "box_id": "box-1"}, http.StatusOK)

	a.expireRunInterval(runID, actor)
	exitObs := a.runContext(token, actor)
	exitParams := map[string]any{"run_id": runID, "version": exitObs.Scene.Data.Run.Version, "command_id": "exit"}
	exitFirst := a.runCommand(token, actor, exitObs, "run_exit", map[string]any{"command_id": "exit"}, http.StatusOK)

	quest := a.context(token, actor)
	if !quest.offers("party_create") {
		quest = a.enter(token, actor, quest, "quest")
	}
	a.offered(token, actor, quest, "party_create", map[string]any{"name": "next-lobby", "stage_id": "stage-00", "speed": 3, "max_members": 4}, http.StatusOK)
	t.Cleanup(func() {
		a.resetRateLimits(token)
		a.elapseActionWait(actor)
		a.offered(token, actor, a.context(token, actor), "party_leave", nil, http.StatusOK)
	})
	newLobby := a.runContext(token, actor).Scene.Data.Activities[0].ID
	deadline := a.holdActionWait(actor)

	var goldBefore, expBefore, tiredBefore, itemsBefore int
	if err := a.db.QueryRowContext(ctx, `SELECT money, experience, tired FROM characters WHERE id = ?`, actor).Scan(&goldBefore, &expBefore, &tiredBefore); err != nil {
		t.Fatal(err)
	}
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM inventory_items WHERE character_id = ?`, actor).Scan(&itemsBefore); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		action  string
		params  map[string]any
		want    runOutcome
		changed map[string]any
		fresh   map[string]any
	}{
		{
			action:  "run_exit",
			params:  exitParams,
			want:    exitFirst,
			changed: map[string]any{"run_id": runID, "version": exitFirst.Result.Version, "command_id": "exit"},
			fresh:   map[string]any{"run_id": runID, "version": exitFirst.Result.Version, "command_id": "fresh-exit"},
		},
		{
			action:  "run_operation",
			params:  opParams,
			want:    opFirst,
			changed: map[string]any{"run_id": runID, "version": opObs.Scene.Data.Run.Version, "command_id": "advance", "operation": "attack"},
			fresh:   map[string]any{"run_id": runID, "version": opObs.Scene.Data.Run.Version, "command_id": "fresh-op", "operation": "advance"},
		},
		{
			action:  "run_chest",
			params:  chestParams,
			want:    chestFirst,
			changed: map[string]any{"run_id": runID, "version": chestObs.Scene.Data.Run.Version, "command_id": "open", "box_id": "box-2"},
			fresh:   map[string]any{"run_id": runID, "version": chestObs.Scene.Data.Run.Version, "command_id": "fresh-chest", "box_id": "box-1"},
		},
	} {
		replayed := postRunCommand(a, token, actor, tc.action, tc.params, http.StatusOK)
		if !reflect.DeepEqual(replayed.Result, tc.want.Result) {
			t.Fatalf("%s replay: got %+v, want %+v", tc.action, replayed.Result, tc.want.Result)
		}
		if replayed.Context.Scene.Data.Run != nil || len(replayed.Context.Scene.Data.Activities) != 1 || replayed.Context.Scene.Data.Activities[0].ID != newLobby {
			t.Fatalf("%s replay altered lobby/run context: %+v", tc.action, replayed.Context.Scene.Data)
		}
		if got := a.actionWaitDeadline(actor); got != deadline {
			t.Fatalf("%s replay altered wait deadline from %d to %d", tc.action, deadline, got)
		}
		if changed := a.command(token, actor, tc.action, tc.changed, http.StatusConflict); changed.Error.Code != "RUN_CONFLICT" {
			t.Fatalf("%s changed input: %+v", tc.action, changed.Error)
		}
		if fresh := a.command(token, actor, tc.action, tc.fresh, http.StatusConflict); fresh.Error.Code != "ACTION_WAIT" {
			t.Fatalf("%s fresh during wait: %+v", tc.action, fresh.Error)
		}
		if other := a.command(foreignToken, foreign, tc.action, tc.params, http.StatusConflict); other.Error.Code != "ACTION_UNAVAILABLE" || other.Result != nil {
			t.Fatalf("%s foreign replay: %+v", tc.action, other)
		}
		body, err := json.Marshal(map[string]any{"action": tc.action, "params": tc.params})
		if err != nil {
			t.Fatal(err)
		}
		a.call(foreignToken, http.MethodPost, "/api/v1/characters/"+actor+"/actions", string(body), http.StatusForbidden, nil)
	}

	var goldAfter, expAfter, tiredAfter, itemsAfter int
	if err := a.db.QueryRowContext(ctx, `SELECT money, experience, tired FROM characters WHERE id = ?`, actor).Scan(&goldAfter, &expAfter, &tiredAfter); err != nil {
		t.Fatal(err)
	}
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM inventory_items WHERE character_id = ?`, actor).Scan(&itemsAfter); err != nil {
		t.Fatal(err)
	}
	if goldAfter != goldBefore || expAfter != expBefore || tiredAfter != tiredBefore || itemsAfter != itemsBefore {
		t.Fatalf("replay altered settled assets: gold %d->%d exp %d->%d tired %d->%d items %d->%d", goldBefore, goldAfter, expBefore, expAfter, tiredBefore, tiredAfter, itemsBefore, itemsAfter)
	}
}

func TestGatewayReplaysRecoverAndResumesPendingPenaltyDuringActionWait(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, actor := a.register()
	foreignToken, foreign := a.register()
	ctx := context.Background()
	sleepKey := timer.PrefixTimer + timer.CategorySleep + ":" + actor
	t.Cleanup(func() {
		_ = a.valkey.Do(context.Background(), a.valkey.B().Del().Key(sleepKey).Build()).Error()
	})

	a.enter(token, actor, a.context(token, actor), "quest")
	started := a.runCommand(token, actor, a.runContext(token, actor), "adventure_start", map[string]any{"name": "recover-run", "stage_id": "stage-00", "speed": 3, "command_id": "start"}, http.StatusOK)
	runID := started.Result.RunID
	a.elapseActionWait(actor)

	a.editRun(runID, func(state map[string]any) {
		state["last_activity"] = time.Now().UTC().Add(-31 * time.Minute).Format(time.RFC3339Nano)
	})
	obs := a.runContext(token, actor)
	recoverParams := map[string]any{"run_id": runID, "version": obs.Scene.Data.Run.Version, "command_id": "recover-1"}

	client := a.valkey
	a.valkey = failValkeySet{Client: client, key: sleepKey}
	a.restart()
	failed := a.runCommand(token, actor, obs, "run_recover", map[string]any{"command_id": "recover-1"}, http.StatusInternalServerError)
	a.valkey = client
	a.restart()
	if failed.Error.Code != "EXECUTION_FAILED" {
		t.Fatalf("failed penalty projection: %+v", failed.Error)
	}
	a.assertRowCount("SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?", actor, 1)
	if rem, err := timer.NewService(a.valkey).GetRemainingLock(ctx, timer.CategorySleep, actor); err != nil || rem != 0 {
		t.Fatalf("sleep penalty projected despite failure: rem=%v err=%v", rem, err)
	}

	deadline := a.holdActionWait(actor)
	if changed := a.command(token, actor, "run_recover", map[string]any{"run_id": runID, "version": obs.Scene.Data.Run.Version + 1, "command_id": "recover-1"}, http.StatusConflict); changed.Error.Code != "RUN_CONFLICT" {
		t.Fatalf("changed recover version: %+v", changed.Error)
	}
	if fresh := a.command(token, actor, "run_recover", map[string]any{"run_id": runID, "version": obs.Scene.Data.Run.Version + 1, "command_id": "recover-fresh"}, http.StatusConflict); fresh.Error.Code != "ACTION_WAIT" {
		t.Fatalf("fresh recover during wait: %+v", fresh.Error)
	}
	if other := a.command(foreignToken, foreign, "run_recover", recoverParams, http.StatusConflict); other.Error.Code != "ACTION_UNAVAILABLE" || other.Result != nil {
		t.Fatalf("foreign recover replay: %+v", other)
	}
	a.assertRowCount("SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?", actor, 1)

	resumed := postRunCommand(a, token, actor, "run_recover", recoverParams, http.StatusOK)
	if got := a.actionWaitDeadline(actor); got != deadline {
		t.Fatalf("recover replay altered wait deadline from %d to %d", deadline, got)
	}
	a.assertRowCount("SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?", actor, 0)
	if rem, err := timer.NewService(a.valkey).GetRemainingLock(ctx, timer.CategorySleep, actor); err != nil || rem <= 50*time.Minute {
		t.Fatalf("sleep penalty not projected on replay: rem=%v err=%v", rem, err)
	}
	if resumed.Result.RunID != runID || resumed.Result.CommandID != "recover-1" || resumed.Result.Disposition != "timeout" {
		t.Fatalf("resumed receipt: %+v", resumed.Result)
	}
	if resumed.Context.Scene.Data.Run != nil {
		t.Fatalf("run still present after resumed recovery: %+v", resumed.Context.Scene.Data.Run)
	}

	// Replaying the committed cleanup receipt after disposal still returns it during a later wait.
	again := postRunCommand(a, token, actor, "run_recover", recoverParams, http.StatusOK)
	if again.Result != resumed.Result || a.actionWaitDeadline(actor) != deadline {
		t.Fatalf("post-disposal recover replay: %+v vs %+v", again.Result, resumed.Result)
	}
	a.elapseActionWait(actor)
}

func TestGatewayReplaysPreSpectatorAndFlaggedSoloStarts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ action, kind, stage, mode string }{
		{"adventure_start", "normal-adventure", "stage-00", "normal"},
		{"challenge_start", "challenge", "0", ""},
		{"dungeon_start", "dungeon", "native-map-0", ""},
	} {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			a := newScenarioApp(t)
			playerID, _, token, actor := a.registerAccount(true)
			foreignToken, foreign := a.register()
			ctx := context.Background()
			if tc.action == "dungeon_start" {
				if _, err := a.db.ExecContext(ctx, `UPDATE characters SET job_level = 1 WHERE id = ?`, actor); err != nil {
					t.Fatal(err)
				}
			}

			// Seed an owned pre-#3212 exited solo receipt without allow_spectators.
			key := "before-spectating"
			generation := "solo:" + actor + ":" + key
			sum := sha256.Sum256([]byte(tc.kind + ":" + generation))
			runID := hex.EncodeToString(sum[:16])
			legacyAdmission, err := json.Marshal(struct {
				Generation   string   `json:"generation"`
				PartyID      string   `json:"party_id"`
				ActorID      string   `json:"actor_id"`
				CharacterIDs []string `json:"character_ids"`
				StageID      string   `json:"stage_id"`
				Season       string   `json:"season"`
				Mode         string   `json:"mode"`
				Speed        int      `json:"speed"`
				Name         string   `json:"name,omitempty"`
				MaxMembers   int      `json:"max_members,omitempty"`
			}{
				Generation:   generation,
				PartyID:      "",
				ActorID:      actor,
				CharacterIDs: []string{actor},
				StageID:      tc.stage,
				Season:       "",
				Mode:         tc.mode,
				Speed:        3,
				Name:         "receipt-review",
				MaxMembers:   1,
			})
			if err != nil {
				t.Fatal(err)
			}
			seeded := runhost.Receipt{
				Command: runhost.Command{
					PlayerID: playerID,
					ActorID:  actor,
					RunID:    runID,
					ID:       "enroll",
					Action:   "enroll",
					Input:    string(legacyAdmission),
				},
				Version:     1,
				Round:       0,
				Disposition: "",
				Recipient:   runhost.Recipient{PlayerID: playerID},
			}
			receiptJSON, err := json.Marshal(seeded)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_, _ = a.db.ExecContext(context.Background(), `DELETE FROM run_receipts WHERE run_id = ?`, runID)
				_, _ = a.db.ExecContext(context.Background(), `DELETE FROM runs WHERE run_id = ?`, runID)
			})
			if _, err := a.db.ExecContext(ctx, `INSERT INTO runs (run_id, version, admission_json, state_json) VALUES (?, 2, ?, NULL)`, runID, legacyAdmission); err != nil {
				t.Fatal(err)
			}
			if _, err := a.db.ExecContext(ctx, `INSERT INTO run_receipts (run_id, command_id, actor_id, player_id, receipt_json) VALUES (?, 'enroll', ?, ?, ?)`, runID, actor, playerID, receiptJSON); err != nil {
				t.Fatal(err)
			}

			origParams := map[string]any{"name": "receipt-review", "stage_id": tc.stage, "speed": 3, "command_id": key}
			replayed := a.command(token, actor, tc.action, origParams, http.StatusOK)
			var gotReceipt struct {
				RunID     string `json:"run_id"`
				CommandID string `json:"command_id"`
				Version   int    `json:"version"`
				Round     int    `json:"round"`
			}
			if err := json.Unmarshal(replayed.Result, &gotReceipt); err != nil {
				t.Fatal(err)
			}
			if gotReceipt.RunID != runID || gotReceipt.CommandID != "enroll" || gotReceipt.Version != 1 || gotReceipt.Round != 0 {
				t.Fatalf("unexpected pre-#3212 replay receipt: %+v", gotReceipt)
			}

			// Replay performed no second enrollment and left stored admission/version unchanged.
			a.assertRowCount(`SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?`, actor, 0)
			a.assertRowCount(`SELECT COUNT(*) FROM run_receipts WHERE run_id = ?`, runID, 1)
			var storedVersion int
			var storedAdm string
			if err := a.db.QueryRowContext(ctx, `SELECT version, admission_json FROM runs WHERE run_id = ?`, runID).Scan(&storedVersion, &storedAdm); err != nil {
				t.Fatal(err)
			}
			if storedVersion != 2 || storedAdm != string(legacyAdmission) {
				t.Fatalf("stored run mutated: version=%d admission=%s", storedVersion, storedAdm)
			}
			if obs := a.runContext(token, actor); obs.Scene.Data.Run != nil {
				t.Fatalf("replay enrolled a run: %+v", obs.Scene.Data.Run)
			}

			// Explicit false matches the omitted-false pre-#3212 representation; explicit true and changed inputs conflict.
			falseParams := map[string]any{"name": "receipt-review", "stage_id": tc.stage, "speed": 3, "command_id": key, "allow_spectators": false}
			if againFalse := a.command(token, actor, tc.action, falseParams, http.StatusOK); string(againFalse.Result) != string(replayed.Result) {
				t.Fatalf("explicit false against pre-#3212 receipt: %s, want %s", againFalse.Result, replayed.Result)
			}
			for _, bad := range []map[string]any{
				{"name": "other-name", "stage_id": tc.stage, "speed": 3, "command_id": key},
				{"name": "receipt-review", "stage_id": tc.stage, "speed": 18, "command_id": key},
				{"name": "receipt-review", "stage_id": tc.stage, "speed": 3, "command_id": key, "allow_spectators": true},
			} {
				if conflict := a.command(token, actor, tc.action, bad, http.StatusConflict); conflict.Error.Code != "RUN_CONFLICT" {
					t.Fatalf("expected RUN_CONFLICT for %v, got %+v", bad, conflict)
				}
			}

			// Foreign owner cannot replay the actor's receipt or claim it under their own character.
			body, err := json.Marshal(map[string]any{"action": tc.action, "params": origParams})
			if err != nil {
				t.Fatal(err)
			}
			a.call(foreignToken, http.MethodPost, "/api/v1/characters/"+actor+"/actions", string(body), http.StatusForbidden, nil)
			if other := a.command(foreignToken, foreign, tc.action, origParams, http.StatusConflict); other.Error.Code != "ACTION_UNAVAILABLE" || other.Result != nil {
				t.Fatalf("foreign character replay: %+v", other)
			}

			// New receipts preserve explicit false vs true strictly.
			for _, flag := range []bool{false, true} {
				cmdID := "flagged-false"
				if flag {
					cmdID = "flagged-true"
				}
				quest := a.context(token, actor)
				if !quest.offers(tc.action) {
					quest = a.enter(token, actor, quest, "quest")
				}
				startParams := map[string]any{"name": "flagged", "stage_id": tc.stage, "speed": 3, "command_id": cmdID, "allow_spectators": flag}
				started := a.offered(token, actor, quest, tc.action, startParams, http.StatusOK)
				a.elapseActionWait(actor)
				a.resetRateLimits(token)

				if same := a.command(token, actor, tc.action, startParams, http.StatusOK); string(same.Result) != string(started.Result) {
					t.Fatalf("flag=%t replay mismatch: %s vs %s", flag, same.Result, started.Result)
				}
				omitted := map[string]any{"name": "flagged", "stage_id": tc.stage, "speed": 3, "command_id": cmdID}
				opposite := map[string]any{"name": "flagged", "stage_id": tc.stage, "speed": 3, "command_id": cmdID, "allow_spectators": !flag}
				if flag {
					if same := a.command(token, actor, tc.action, omitted, http.StatusOK); string(same.Result) != string(started.Result) {
						t.Fatalf("flag=true omitted replay mismatch: %s vs %s", same.Result, started.Result)
					}
				} else {
					if conflict := a.command(token, actor, tc.action, omitted, http.StatusConflict); conflict.Error.Code != "RUN_CONFLICT" {
						t.Fatalf("flag=false omitted expected RUN_CONFLICT, got %+v", conflict)
					}
				}
				if conflict := a.command(token, actor, tc.action, opposite, http.StatusConflict); conflict.Error.Code != "RUN_CONFLICT" {
					t.Fatalf("flag=%t opposite expected RUN_CONFLICT, got %+v", flag, conflict)
				}

				a.runCommand(token, actor, a.runContext(token, actor), "run_exit", map[string]any{"command_id": "exit-" + cmdID}, http.StatusOK)
				a.assertRowCount(`SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?`, actor, 0)
				if sameAfterExit := a.command(token, actor, tc.action, startParams, http.StatusOK); string(sameAfterExit.Result) != string(started.Result) {
					t.Fatalf("flag=%t post-exit replay mismatch: %s vs %s", flag, sameAfterExit.Result, started.Result)
				}
				a.assertRowCount(`SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?`, actor, 0)
				if !flag {
					if conflict := a.command(token, actor, tc.action, omitted, http.StatusConflict); conflict.Error.Code != "RUN_CONFLICT" {
						t.Fatalf("flag=false post-exit omitted expected RUN_CONFLICT, got %+v", conflict)
					}
				}
			}
		})
	}
}
