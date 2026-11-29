package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
)

func TestGatewayReplaysSoloStart(t *testing.T) {
	for _, tc := range []struct{ action, stage string }{
		{"adventure_start", "stage-00"},
		{"challenge_start", "1"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			a := newScenarioApp(t)
			token, actor := a.register()
			foreignToken, foreign := a.register()
			ctx := context.Background()
			if tc.action == "challenge_start" {
				if _, err := a.db.ExecContext(ctx, `UPDATE characters SET job_level = 1 WHERE id = ?`, actor); err != nil {
					t.Fatal(err)
				}
			}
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
	if err := json.Unmarshal(raw, &state); err != nil {
		a.t.Fatal(err)
	}
	edit(state)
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
