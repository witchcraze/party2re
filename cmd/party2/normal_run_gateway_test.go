package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/adventure"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

func TestGatewayReplaysSoloStart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ action, stage, initialTitle, advancedTitle string }{
		{"adventure_start", "stage-00", "プニプニ平原 0階", "プニプニ平原 1階"},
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
		if actor.Enemy {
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

	// Move only this test's just-published exit Replay copy back to pending and
	// clear its latest slot so the Gateway receipt path must recover it.
	var exitCopyID string
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT id FROM replay_archive_copies WHERE run_id = ? AND command_id = ?`, runID, "exit").Scan(&exitCopyID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE replay_archive_copies SET status = 'pending' WHERE id = ?`, exitCopyID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM replay_latest_slots WHERE recipient_id = ? AND copy_id = ?`, actor, exitCopyID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	replayState := func() (status, slotCopyID string) {
		t.Helper()
		if err := a.db.QueryRowContext(ctx, `SELECT status FROM replay_archive_copies WHERE id = ?`, exitCopyID).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if err := a.db.QueryRowContext(ctx, `SELECT copy_id FROM replay_latest_slots WHERE recipient_id = ?`, actor).Scan(&slotCopyID); err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		return status, slotCopyID
	}
	if status, slot := replayState(); status != "pending" || slot != "" {
		t.Fatalf("pending replay fixture: status=%q slot=%q", status, slot)
	}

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
		if changed := a.command(token, actor, tc.action, tc.changed, http.StatusConflict); changed.Error.Code != "RUN_CONFLICT" {
			t.Fatalf("%s changed input: %+v", tc.action, changed.Error)
		}
		if tc.action == "run_exit" {
			if status, slot := replayState(); status != "pending" || slot != "" {
				t.Fatalf("conflicting run_exit published replay: status=%q slot=%q", status, slot)
			}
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
		replayed := postRunCommand(a, token, actor, tc.action, tc.params, http.StatusOK)
		if !reflect.DeepEqual(replayed.Result, tc.want.Result) {
			t.Fatalf("%s replay: got %+v, want %+v", tc.action, replayed.Result, tc.want.Result)
		}
		if tc.action == "run_exit" {
			if status, slot := replayState(); status != "published" || slot != exitCopyID {
				t.Fatalf("exact run_exit retry did not publish replay: status=%q slot=%q want %q", status, slot, exitCopyID)
			}
		}
		if replayed.Context.Scene.Data.Run != nil || len(replayed.Context.Scene.Data.Activities) != 1 || replayed.Context.Scene.Data.Activities[0].ID != newLobby {
			t.Fatalf("%s replay altered lobby/run context: %+v", tc.action, replayed.Context.Scene.Data)
		}
		if got := a.actionWaitDeadline(actor); got != deadline {
			t.Fatalf("%s replay altered wait deadline from %d to %d", tc.action, deadline, got)
		}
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

func (a *scenarioApp) readNormalRun(runID string) (int, *adventure.NormalRun) {
	a.t.Helper()
	var version int
	var raw sql.NullString
	if err := a.db.QueryRowContext(context.Background(), `SELECT version, state_json FROM runs WHERE run_id = ?`, runID).Scan(&version, &raw); err != nil {
		a.t.Fatal(err)
	}
	if !raw.Valid || raw.String == "" {
		return version, nil
	}
	var run adventure.NormalRun
	if err := json.Unmarshal([]byte(raw.String), &run); err != nil {
		a.t.Fatal(err)
	}
	return version, &run
}

func (a *scenarioApp) readRecipient(runID, actor string) runhost.Recipient {
	a.t.Helper()
	var raw []byte
	if err := a.db.QueryRowContext(context.Background(), `SELECT recipient_json FROM run_recipients WHERE run_id = ? AND character_id = ?`, runID, actor).Scan(&raw); err != nil {
		a.t.Fatal(err)
	}
	var p runhost.Recipient
	if err := json.Unmarshal(raw, &p); err != nil {
		a.t.Fatal(err)
	}
	return p
}

func (a *scenarioApp) queryItemDefs(table, actor string) []string {
	a.t.Helper()
	var query string
	switch table {
	case "inventory_items":
		query = `SELECT definition_id FROM inventory_items WHERE character_id = ? ORDER BY definition_id`
	case "depot_items":
		query = `SELECT definition_id FROM depot_items WHERE character_id = ? ORDER BY definition_id`
	default:
		a.t.Fatalf("unsupported item table %q", table)
	}
	rows, err := a.db.QueryContext(context.Background(), query, actor)
	if err != nil {
		a.t.Fatal(err)
	}
	defer rows.Close()
	var defs []string
	for rows.Next() {
		var def string
		if err := rows.Scan(&def); err != nil {
			a.t.Fatal(err)
		}
		defs = append(defs, def)
	}
	if err := rows.Err(); err != nil {
		a.t.Fatal(err)
	}
	return defs
}

func (a *scenarioApp) insertInventoryItem(actor, defID string, qty int) {
	a.t.Helper()
	if _, err := a.db.ExecContext(context.Background(),
		`INSERT INTO inventory_items (id, character_id, definition_id, quantity) VALUES (?, ?, ?, ?)`,
		id.New(), actor, defID, qty,
	); err != nil {
		a.t.Fatal(err)
	}
}

func normalRunEnemy(enemyID string, hp, attack, hit int) map[string]any {
	return map[string]any{
		"ID":        enemyID,
		"Name":      enemyID,
		"TeamID":    "enemies",
		"HP":        hp,
		"MaxHP":     hp,
		"Attack":    attack,
		"BaseStats": map[string]any{"Attack": attack},
		"Gear":      map[string]any{},
		"npc":       true,
		"tension":   1,
		"hit":       hit,
		"jobs":      map[string]any{"JobID": "starter", "OldJobID": "starter"},
	}
}

func (a *scenarioApp) exitRunCleanup(token, actor, runID string) {
	a.t.Helper()
	a.t.Cleanup(func() {
		var enrolled int
		if err := a.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?`, actor).Scan(&enrolled); err != nil {
			a.t.Errorf("cleanup check enrollments for %s: %v", actor, err)
			return
		}
		if enrolled == 0 {
			return
		}
		a.resetRateLimits(token)
		a.elapseActionWait(actor)
		a.expireRunInterval(runID, actor)
		a.runCommand(token, actor, a.runContext(token, actor), "run_exit", map[string]any{"command_id": "cleanup-exit-" + actor}, http.StatusOK)
	})
}

func TestNormalRunGatewayIdleCleanupAndWakeRecovery(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, actor := a.register()
	ctx := context.Background()
	sleepKey := timer.PrefixTimer + timer.CategorySleep + ":" + actor
	t.Cleanup(func() {
		_ = a.valkey.Do(context.Background(), a.valkey.B().Del().Key(sleepKey).Build()).Error()
	})

	a.enter(token, actor, a.context(token, actor), "quest")
	started := a.runCommand(token, actor, a.runContext(token, actor), "adventure_start", map[string]any{"name": "idle-recover", "stage_id": "stage-00", "speed": 3, "command_id": "start"}, http.StatusOK)
	runID := started.Result.RunID
	a.exitRunCleanup(token, actor, runID)
	a.elapseActionWait(actor)

	if _, err := a.db.ExecContext(ctx, `UPDATE characters SET hp = 1, max_hp = 30, mp = 1, max_mp = 6, tired = 20 WHERE id = ?`, actor); err != nil {
		t.Fatal(err)
	}
	var initMoney, initExp, initCrystal int
	if err := a.db.QueryRowContext(ctx, `SELECT money, experience, crystal FROM characters WHERE id = ?`, actor).Scan(&initMoney, &initExp, &initCrystal); err != nil {
		t.Fatal(err)
	}

	stock := runhost.Earnings{EXP: 3, Gold: 5, Crystals: 1}
	a.editRun(runID, func(state map[string]any) {
		state["last_activity"] = time.Now().UTC().Add(-29 * time.Minute).Format(time.RFC3339Nano)
		state["recipients"].(map[string]any)[actor].(map[string]any)["pending"] = stock
	})

	// Before the 30-minute threshold (quest.cgi:80–91), run_recover is neither offered nor accepted.
	obs := a.runContext(token, actor)
	for _, act := range obs.AvailableActions {
		if act.Action == "run_recover" {
			t.Fatalf("run_recover offered before 30-minute threshold: %+v", obs.AvailableActions)
		}
	}
	beforeVer := obs.Scene.Data.Run.Version
	early := a.command(token, actor, "run_recover", map[string]any{"run_id": runID, "version": beforeVer, "command_id": "recover-early"}, http.StatusConflict)
	if early.Error.Code != "ACTION_UNAVAILABLE" {
		t.Fatalf("pre-threshold run_recover = %+v, want ACTION_UNAVAILABLE", early.Error)
	}
	gotVer, _ := a.readNormalRun(runID)
	if gotVer != beforeVer {
		t.Fatalf("pre-threshold rejection changed version %d -> %d", beforeVer, gotVer)
	}
	a.assertRowCount(`SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?`, actor, 1)
	a.assertRowCount(`SELECT COUNT(*) FROM run_receipts WHERE run_id = ?`, runID, 1)
	if rem, err := timer.NewService(a.valkey).GetRemainingLock(ctx, timer.CategorySleep, actor); err != nil || rem != 0 {
		t.Fatalf("sleep timer set on pre-threshold rejection: rem=%v err=%v", rem, err)
	}

	// Past 30 minutes, inject a Valkey failure during penalty projection; a second run_recover resumes it.
	a.editRun(runID, func(state map[string]any) {
		state["last_activity"] = time.Now().UTC().Add(-31 * time.Minute).Format(time.RFC3339Nano)
	})
	obs = a.runContext(token, actor)
	client := a.valkey
	a.valkey = failValkeySet{Client: client, key: sleepKey}
	a.restart()
	beforeRecover := time.Now().UTC()
	failed := a.runCommand(token, actor, obs, "run_recover", map[string]any{"command_id": "recover-1"}, http.StatusInternalServerError)
	a.valkey = client
	a.restart()
	if failed.Error.Code != "EXECUTION_FAILED" {
		t.Fatalf("failed penalty projection = %+v, want EXECUTION_FAILED", failed.Error)
	}
	a.assertRowCount(`SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?`, actor, 1)
	pendingRec := a.readRecipient(runID, actor)
	if pendingRec.Disposition != "timeout" || !pendingRec.TimerPending || pendingRec.Pending != stock || pendingRec.Applied != (runhost.Earnings{}) ||
		pendingRec.PenaltyUntil.Before(beforeRecover.Add(59*time.Minute)) || pendingRec.PenaltyUntil.After(time.Now().UTC().Add(61*time.Minute)) {
		t.Fatalf("unexpected phase-1 recipient state: %+v", pendingRec)
	}
	var hp, mp, tired, money, exp, crystal int
	var pendingWake bool
	if err := a.db.QueryRowContext(ctx, `SELECT hp, mp, tired, pending_wake, money, experience, crystal FROM characters WHERE id = ?`, actor).
		Scan(&hp, &mp, &tired, &pendingWake, &money, &exp, &crystal); err != nil {
		t.Fatal(err)
	}
	if !pendingWake || money != initMoney || exp != initExp || crystal != initCrystal {
		t.Fatalf("unexpected character state after phase-1 timeout: pendingWake=%t money=%d exp=%d crystal=%d", pendingWake, money, exp, crystal)
	}
	if rem, err := timer.NewService(a.valkey).GetRemainingLock(ctx, timer.CategorySleep, actor); err != nil || rem != 0 {
		t.Fatalf("sleep penalty projected despite failure: rem=%v err=%v", rem, err)
	}

	pendingObs := a.runContext(token, actor)
	for _, act := range pendingObs.AvailableActions {
		if act.Action == "home_wake" {
			t.Fatalf("home_wake offered while penalty projection pending: %+v", pendingObs.AvailableActions)
		}
	}
	a.runCommand(token, actor, pendingObs, "run_recover", map[string]any{"command_id": "recover-2"}, http.StatusOK)

	a.assertRowCount(`SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?`, actor, 0)
	if _, disposed := a.readNormalRun(runID); disposed != nil {
		t.Fatalf("disposed run still retained state_json: %+v", disposed)
	}
	settledRec := a.readRecipient(runID, actor)
	if settledRec.TimerPending || settledRec.Disposition != "timeout" || !settledRec.PenaltyUntil.Equal(pendingRec.PenaltyUntil) ||
		settledRec.Pending != stock || settledRec.Applied != (runhost.Earnings{}) {
		t.Fatalf("unexpected resumed recipient state: %+v vs %+v", settledRec, pendingRec)
	}
	deadlineMs, err := a.valkey.Do(ctx, a.valkey.B().Pexpiretime().Key(sleepKey).Build()).AsInt64()
	if err != nil || deadlineMs != settledRec.PenaltyUntil.UnixMilli() {
		t.Fatalf("Valkey sleep deadline = %d, want %d; err=%v", deadlineMs, settledRec.PenaltyUntil.UnixMilli(), err)
	}

	// During the 1-hour penalty, home_wake is rejected and vitality/assets stay unchanged.
	sleeping := a.context(token, actor)
	if !sleeping.Character.IsSleeping || sleeping.offers("home_wake") || sleeping.offers("adventure_start") ||
		len(sleeping.OngoingActions) != 1 || sleeping.OngoingActions[0].IsReady {
		t.Fatalf("unexpected sleeping context: %+v", sleeping)
	}
	earlyWake := a.command(token, actor, "home_wake", map[string]any{}, http.StatusConflict)
	if earlyWake.Error.Code != "HOME_STILL_SLEEPING" {
		t.Fatalf("early home_wake = %+v, want HOME_STILL_SLEEPING", earlyWake.Error)
	}
	if err := a.db.QueryRowContext(ctx, `SELECT hp, mp, tired, pending_wake, money, experience, crystal FROM characters WHERE id = ?`, actor).
		Scan(&hp, &mp, &tired, &pendingWake, &money, &exp, &crystal); err != nil {
		t.Fatal(err)
	}
	if !pendingWake || hp != 1 || mp != 1 || tired != 20 || money != initMoney || exp != initExp || crystal != initCrystal {
		t.Fatalf("early wake mutated state: hp=%d mp=%d tired=%d pending=%t money=%d exp=%d crystal=%d", hp, mp, tired, pendingWake, money, exp, crystal)
	}

	// Expire the sleep timer and durable penalty deadline, then complete Wake recovery; retained earnings remain pending.
	if err := timer.NewService(a.valkey).ReleaseLock(ctx, timer.CategorySleep, actor); err != nil {
		t.Fatal(err)
	}
	expiredRec := settledRec
	expiredRec.PenaltyUntil = time.Now().UTC().Add(-time.Second)
	rawRec, err := json.Marshal(expiredRec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.ExecContext(ctx, `UPDATE run_recipients SET recipient_json = ? WHERE run_id = ? AND character_id = ?`, rawRec, runID, actor); err != nil {
		t.Fatal(err)
	}
	a.restart()
	ready := a.context(token, actor)
	if !ready.Character.IsSleeping || !ready.offers("home_wake") || len(ready.OngoingActions) != 1 || !ready.OngoingActions[0].IsReady {
		t.Fatalf("ready wake not offered: %+v", ready)
	}
	woke := a.offered(token, actor, ready, "home_wake", nil, http.StatusOK)
	if woke.Context.Character.IsSleeping || woke.Context.offers("home_wake") {
		t.Fatalf("wake left character sleeping: %+v", woke.Context)
	}
	if err := a.db.QueryRowContext(ctx, `SELECT hp, mp, tired, pending_wake, money, experience, crystal FROM characters WHERE id = ?`, actor).
		Scan(&hp, &mp, &tired, &pendingWake, &money, &exp, &crystal); err != nil {
		t.Fatal(err)
	}
	if pendingWake || hp != 30 || mp != 6 || tired != 0 || money != initMoney || exp != initExp || crystal != initCrystal {
		t.Fatalf("wake did not restore vitality or leaked retained stock: hp=%d mp=%d tired=%d pending=%t money=%d exp=%d crystal=%d", hp, mp, tired, pendingWake, money, exp, crystal)
	}
	if afterWakeRec := a.readRecipient(runID, actor); afterWakeRec.Pending != stock || afterWakeRec.Applied != (runhost.Earnings{}) {
		t.Fatalf("wake released retained stock prematurely: %+v", afterWakeRec)
	}
	a.elapseActionWait(actor)
	quest := a.context(token, actor)
	if !quest.offers("adventure_start") {
		quest = a.enter(token, actor, quest, "quest")
	}
	if !quest.offers("adventure_start") {
		t.Fatalf("adventure_start still withheld after wake: %+v", quest.AvailableActions)
	}
}

func TestNormalRunGatewayDarknessContinuationAndGuaranteedHit(t *testing.T) {
	t.Parallel()
	setupDarkness := func(t *testing.T, enemyAttack int, extra bool) (a *scenarioApp, token, actor, runID string, obs runObserved) {
		t.Helper()
		a = newScenarioApp(t)
		token, actor = a.register()
		a.enter(token, actor, a.context(token, actor), "quest")
		started := a.runCommand(token, actor, a.runContext(token, actor), "adventure_start", map[string]any{"name": "darkness-run", "stage_id": "stage-00", "speed": 3, "command_id": "start"}, http.StatusOK)
		runID = started.Result.RunID
		a.exitRunCleanup(token, actor, runID)
		a.elapseActionWait(actor)
		a.runCommand(token, actor, a.runContext(token, actor), "run_operation", map[string]any{"command_id": "advance", "operation": "advance"}, http.StatusOK)

		a.editRun(runID, func(state map[string]any) {
			battle := state["battle"].(map[string]any)
			var kept []any
			for _, raw := range battle["actors"].([]any) {
				entry := raw.(map[string]any)
				if entry["ID"] != actor {
					continue
				}
				entry["HP"], entry["MaxHP"] = 500, 500
				entry["MP"], entry["MaxMP"] = 39, 39
				entry["Attack"], entry["Defense"], entry["Agility"] = 20, 10, 8
				entry["BaseStats"] = map[string]any{"Attack": 20, "Defense": 10, "Agility": 8}
				entry["Gear"] = map[string]any{}
				entry["jobs"] = map[string]any{"JobID": "job-22", "SP": 140}
				entry["ItemDefinitionIDs"] = []string{"item-240"}
				if extra {
					entry["extended"] = corebattle.ExtendedAdditional
					entry["extended_turns"] = 2
				}
				kept = append(kept, entry)
			}
			// hit=-1 guarantees normal physical attacks miss, isolating $is_hit=1 from RNG.
			kept = append(kept, normalRunEnemy("foe", 900, enemyAttack, -1))
			battle["actors"] = kept
			state["enemies"] = []string{"foe"}
			if last, _ := state["last_actions"].(map[string]any); last != nil {
				delete(last, "foe")
			}
		})
		a.expireRunInterval(runID, actor)
		obs = a.runContext(token, actor)
		if !slices.Contains(offeredEnum(t, obs, "run_operation", "operation"), "job-22-entry-5") {
			t.Fatalf("darkness entry not offered: %+v", obs.Scene.Data.Run.Operations)
		}
		return a, token, actor, runID, obs
	}

	t.Run("field_only", func(t *testing.T) {
		t.Parallel()
		a, token, actor, runID, obs := setupDarkness(t, 60, false)
		res := a.runCommand(token, actor, obs, "run_operation", map[string]any{
			"command_id": "dark-field",
			"operation":  "job-22-entry-5",
		}, http.StatusOK)
		if res.Result.Version != obs.Scene.Data.Run.Version+1 {
			t.Fatalf("unexpected version: %+v", res.Result)
		}
		_, run := a.readNormalRun(runID)
		me := run.Actor(actor)
		if run.Battle.Fields.Current() != "darkness" || me.MP != 32 || me.Attack != 30 || me.HP != 500 || run.LastActions["foe"].IsZero() {
			t.Fatalf("field-only outcome: field=%q mp=%d atk=%d hp=%d foeLast=%v", run.Battle.Fields.Current(), me.MP, me.Attack, me.HP, run.LastActions["foe"])
		}
	})

	t.Run("typed_follow_up", func(t *testing.T) {
		t.Parallel()
		a, token, actor, runID, obs := setupDarkness(t, 60, false)
		if !slices.Contains(offeredEnum(t, obs, "run_operation", "follow_up_operation"), "job-22-entry-1") ||
			!slices.Contains(offeredEnum(t, obs, "run_operation", "follow_up_target_id"), "foe") {
			t.Fatalf("darkness follow-up or target not offered: %+v", obs.AvailableActions)
		}
		a.runCommand(token, actor, obs, "run_operation", map[string]any{
			"command_id":          "dark-follow",
			"operation":           "job-22-entry-5",
			"follow_up_operation": "job-22-entry-1",
			"follow_up_target_id": "foe",
		}, http.StatusOK)
		_, run := a.readNormalRun(runID)
		me := run.Actor(actor)
		if run.Battle.Fields.Current() != "darkness" || me.MP != 32 || me.HP >= 250 || run.LastActions["foe"].IsZero() {
			t.Fatalf("follow-up guaranteed-hit outcome: field=%q mp=%d hp=%d foeLast=%v", run.Battle.Fields.Current(), me.MP, me.HP, run.LastActions["foe"])
		}
		if n := len(run.Log); n < 2 || run.Log[n-2].Operation == nil ||
			run.Log[n-2].Operation.First.Name != "インヴァイトダーク" ||
			run.Log[n-2].Operation.FollowUp == nil || run.Log[n-2].Operation.FollowUp.Name != "めいやく" ||
			run.Log[n-2].Operation.FollowUp.Target == nil || run.Log[n-2].Operation.FollowUp.Target.Name != "foe" ||
			run.Log[n-1].Name != "foe" {
			t.Fatalf("unexpected log rows: %+v", run.Log)
		}

		// $is_hit expires before the next command: foe's hit=-1 attack misses again.
		afterHitHP := me.HP
		a.editRun(runID, func(state map[string]any) {
			delete(state["last_actions"].(map[string]any), "foe")
		})
		a.expireRunInterval(runID, actor)
		a.runCommand(token, actor, a.runContext(token, actor), "run_operation", map[string]any{
			"command_id": "after-defend",
			"operation":  "defend",
		}, http.StatusOK)
		_, nextRun := a.readNormalRun(runID)
		if nextRun.Actor(actor).HP != afterHitHP || nextRun.LastActions["foe"].IsZero() {
			t.Fatalf("next command did not clear hit flag: hp=%d want=%d foeLast=%v", nextRun.Actor(actor).HP, afterHitHP, nextRun.LastActions["foe"])
		}
	})

	t.Run("follow_up_with_kaigo", func(t *testing.T) {
		t.Parallel()
		a, token, actor, runID, obs := setupDarkness(t, 120, true)
		if !slices.Contains(offeredEnum(t, obs, "run_operation", "follow_up_operation"), "job-22-entry-1") ||
			!slices.Contains(offeredEnum(t, obs, "run_operation", "second_operation"), "defend") {
			t.Fatalf("kaigo follow-up or second operation not offered: %+v", obs.AvailableActions)
		}
		a.runCommand(token, actor, obs, "run_operation", map[string]any{
			"command_id":          "dark-kaigo",
			"operation":           "job-22-entry-5",
			"follow_up_operation": "job-22-entry-1",
			"second_operation":    "defend",
		}, http.StatusOK)
		_, run := a.readNormalRun(runID)
		me := run.Actor(actor)
		// Neither インヴァイトダーク nor ぼうぎょ is in the 7-skill whitelist (_battle.cgi:780–785),
		// so defend is logged and passed as $3 without executing.
		if run.Battle.Fields.Current() != "darkness" || me.MP != 32 || me.Temporary != "" ||
			me.ExtendedTurns != 2 || me.HP >= 250 || run.LastActions["foe"].IsZero() {
			t.Fatalf("kaigo outcome: field=%q mp=%d temp=%q ext=%d hp=%d foeLast=%v",
				run.Battle.Fields.Current(), me.MP, me.Temporary, me.ExtendedTurns, me.HP, run.LastActions["foe"])
		}
		if n := len(run.Log); n < 2 || run.Log[n-2].Operation == nil ||
			run.Log[n-2].Operation.First.Name != "インヴァイトダーク" ||
			run.Log[n-2].Operation.FollowUp == nil || run.Log[n-2].Operation.FollowUp.Name != "めいやく" ||
			run.Log[n-2].Operation.Second == nil || run.Log[n-2].Operation.Second.Name != "ぼうぎょ" ||
			run.Log[n-1].Name != "foe" {
			t.Fatalf("unexpected kaigo log rows: %+v", run.Log)
		}
	})

	t.Run("rejection_conserves_state", func(t *testing.T) {
		t.Parallel()
		a, token, actor, runID, obs := setupDarkness(t, 60, false)
		beforeVer, _ := a.readNormalRun(runID)
		rejected := a.runCommand(token, actor, obs, "run_operation", map[string]any{
			"command_id":          "dark-reject",
			"operation":           "job-22-entry-5",
			"follow_up_operation": "job-22-entry-4",
			"follow_up_target_id": "foe",
		}, http.StatusUnprocessableEntity)
		if rejected.Error.Code != "RUN_OPERATION_UNAVAILABLE" {
			t.Fatalf("unaffordable follow-up error = %+v, want RUN_OPERATION_UNAVAILABLE", rejected.Error)
		}
		gotVer, run := a.readNormalRun(runID)
		me := run.Actor(actor)
		if gotVer != beforeVer || run.Battle.Fields.Current() != "" || me.MP != 39 || me.HP != 500 || !run.LastActions["foe"].IsZero() {
			t.Fatalf("rejected follow-up mutated state: ver=%d->%d field=%q mp=%d hp=%d foeLast=%v",
				beforeVer, gotVer, run.Battle.Fields.Current(), me.MP, me.HP, run.LastActions["foe"])
		}
		a.assertRowCount(`SELECT COUNT(*) FROM run_receipts WHERE run_id = ? AND command_id = 'dark-reject'`, runID, 0)
	})
}

func TestNormalRunGatewayExtraTreasureBoxes(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, actor := a.register()
	a.insertInventoryItem(actor, runhost.ItemTreasurePocket, 1)

	a.enter(token, actor, a.context(token, actor), "quest")
	started := a.runCommand(token, actor, a.runContext(token, actor), "adventure_start", map[string]any{"name": "extra-boxes", "stage_id": "stage-00", "speed": 3, "command_id": "start"}, http.StatusOK)
	runID := started.Result.RunID
	a.exitRunCleanup(token, actor, runID)
	a.elapseActionWait(actor)

	a.editRun(runID, func(state map[string]any) {
		state["round"], state["enemies"] = 11, []any{}
		state["boxes"] = []any{
			map[string]any{"id": "box-1", "name": "宝箱A", "item_id": "item-001"},
			map[string]any{"id": "box-2", "name": "宝箱B", "item_id": "item-002"},
			map[string]any{"id": "box-3", "name": "宝箱C", "item_id": "item-003"},
		}
	})

	// First box is free; because the hand holds item-215, box-1 delivers to the depot.
	a.expireRunInterval(runID, actor)
	obs := a.runContext(token, actor)
	if boxes := offeredEnum(t, obs, "run_chest", "box_id"); !slices.Equal(boxes, []string{"box-1", "box-2", "box-3"}) {
		t.Fatalf("offered boxes before first open: %v", boxes)
	}
	first := a.runCommand(token, actor, obs, "run_chest", map[string]any{"command_id": "open-1", "box_id": "box-1"}, http.StatusOK)
	if first.Result.Box == nil || first.Result.Box.OpenedBy != actor || first.Result.Box.ItemID != "item-001" ||
		first.Result.Box.DeliveredTo != "depot" || first.Result.Recipient.Inspected != 1 {
		t.Fatalf("first box result: %+v", first.Result)
	}
	if inv := a.queryItemDefs("inventory_items", actor); !slices.Equal(inv, []string{runhost.ItemTreasurePocket}) {
		t.Fatalf("first box consumed pocket or changed hand: %v", inv)
	}
	if dep := a.queryItemDefs("depot_items", actor); !slices.Equal(dep, []string{"item-001"}) {
		t.Fatalf("first box depot contents: %v", dep)
	}

	// Second box consumes item-215 first, freeing the hand to receive item-002.
	a.expireRunInterval(runID, actor)
	obs = a.runContext(token, actor)
	if boxes := offeredEnum(t, obs, "run_chest", "box_id"); !slices.Equal(boxes, []string{"box-2", "box-3"}) {
		t.Fatalf("offered boxes before second open: %v", boxes)
	}
	second := a.runCommand(token, actor, obs, "run_chest", map[string]any{"command_id": "open-2", "box_id": "box-2"}, http.StatusOK)
	if second.Result.Box == nil || second.Result.Box.OpenedBy != actor || second.Result.Box.ItemID != "item-002" ||
		second.Result.Box.DeliveredTo != "inventory" || second.Result.Recipient.Inspected != 2 {
		t.Fatalf("second box result: %+v", second.Result)
	}
	if inv := a.queryItemDefs("inventory_items", actor); !slices.Equal(inv, []string{"item-002"}) {
		t.Fatalf("second box hand contents: %v", inv)
	}
	if dep := a.queryItemDefs("depot_items", actor); !slices.Equal(dep, []string{"item-001"}) {
		t.Fatalf("second box depot contents: %v", dep)
	}

	// Third box is rejected without item-215 and conserves run version, hand, depot and receipts.
	a.expireRunInterval(runID, actor)
	obs = a.runContext(token, actor)
	if boxes := offeredEnum(t, obs, "run_chest", "box_id"); !slices.Equal(boxes, []string{"box-3"}) {
		t.Fatalf("offered boxes before third open: %v", boxes)
	}
	beforeVer := obs.Scene.Data.Run.Version
	rejected := a.runCommand(token, actor, obs, "run_chest", map[string]any{"command_id": "open-3", "box_id": "box-3"}, http.StatusUnprocessableEntity)
	if rejected.Error.Code != "RUN_TREASURE_LIMIT" {
		t.Fatalf("third box error = %+v, want RUN_TREASURE_LIMIT", rejected.Error)
	}
	gotVer, run := a.readNormalRun(runID)
	if gotVer != beforeVer || run.Boxes[2].OpenedBy != "" || run.Recipients[actor].Inspected != 2 {
		t.Fatalf("rejected third box mutated run: ver=%d->%d box=%+v rec=%+v", beforeVer, gotVer, run.Boxes[2], run.Recipients[actor])
	}
	if inv := a.queryItemDefs("inventory_items", actor); !slices.Equal(inv, []string{"item-002"}) {
		t.Fatalf("rejected third box altered hand: %v", inv)
	}
	if dep := a.queryItemDefs("depot_items", actor); !slices.Equal(dep, []string{"item-001"}) {
		t.Fatalf("rejected third box altered depot: %v", dep)
	}
	a.assertRowCount(`SELECT COUNT(*) FROM run_receipts WHERE run_id = ? AND command_id = 'open-3'`, runID, 0)
}

func TestNormalRunGatewayCombatTravelWithInput(t *testing.T) {
	t.Parallel()
	t.Run("explicit_floor_item150", func(t *testing.T) {
		t.Parallel()
		a := newScenarioApp(t)
		token, actor := a.register()
		a.insertInventoryItem(actor, "item-150", 1)

		a.enter(token, actor, a.context(token, actor), "quest")
		started := a.runCommand(token, actor, a.runContext(token, actor), "adventure_start", map[string]any{"name": "travel-floor", "stage_id": "stage-00", "speed": 3, "command_id": "start"}, http.StatusOK)
		runID := started.Result.RunID
		a.exitRunCleanup(token, actor, runID)
		a.elapseActionWait(actor)
		a.runCommand(token, actor, a.runContext(token, actor), "run_operation", map[string]any{"command_id": "advance", "operation": "advance"}, http.StatusOK)

		// Put round-1 enemies on cooldown so the replaced floor-10 encounter is retained.
		a.editRun(runID, func(state map[string]any) {
			last, _ := state["last_actions"].(map[string]any)
			if last == nil {
				last = map[string]any{}
			}
			future := time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)
			for _, id := range state["enemies"].([]any) {
				last[id.(string)] = future
			}
			state["last_actions"] = last
		})
		a.expireRunInterval(runID, actor)
		obs := a.runContext(token, actor)
		if !slices.Contains(offeredEnum(t, obs, "run_operation", "operation"), "tool") {
			t.Fatalf("tool operation not offered for item-150: %+v", obs.Scene.Data.Run.Operations)
		}
		beforeVer, beforeRun := a.readNormalRun(runID)

		bad := a.runCommand(token, actor, obs, "run_operation", map[string]any{
			"command_id": "floor-bad",
			"operation":  "tool",
			"input":      `{"floor":11}`,
		}, http.StatusUnprocessableEntity)
		if bad.Error.Code != "RUN_OPERATION_UNAVAILABLE" {
			t.Fatalf("invalid floor error = %+v, want RUN_OPERATION_UNAVAILABLE", bad.Error)
		}
		gotVer, afterBad := a.readNormalRun(runID)
		if gotVer != beforeVer || afterBad.Round != 1 {
			t.Fatalf("rejected floor travel mutated run: ver=%d->%d round=%d", beforeVer, gotVer, afterBad.Round)
		}
		if inv := a.queryItemDefs("inventory_items", actor); !slices.Equal(inv, []string{"item-150"}) {
			t.Fatalf("rejected floor travel consumed tool: %v", inv)
		}
		a.assertRowCount(`SELECT COUNT(*) FROM run_receipts WHERE run_id = ? AND command_id = 'floor-bad'`, runID, 0)

		ok := a.runCommand(token, actor, obs, "run_operation", map[string]any{
			"command_id": "floor-10",
			"operation":  "tool",
			"input":      `{"floor":10}`,
		}, http.StatusOK)
		if ok.Result.Version != beforeVer+1 || ok.Result.Round != 10 {
			t.Fatalf("accepted floor travel result = %+v", ok.Result)
		}
		_, afterOK := a.readNormalRun(runID)
		if afterOK.Round != 10 || !afterOK.ClearPending || len(afterOK.Enemies) == 0 || afterOK.Enemies[0] == beforeRun.Enemies[0] || len(afterOK.EncounterPool) == 0 {
			t.Fatalf("floor-10 travel state: round=%d clearPending=%t enemies=%v pool=%d", afterOK.Round, afterOK.ClearPending, afterOK.Enemies, len(afterOK.EncounterPool))
		}
		if inv := a.queryItemDefs("inventory_items", actor); len(inv) != 0 {
			t.Fatalf("floor-10 travel did not consume item-150: %v", inv)
		}
	})

	t.Run("explicit_stage_item184", func(t *testing.T) {
		t.Parallel()
		a := newScenarioApp(t)
		token, actor := a.register()
		a.insertInventoryItem(actor, "item-184", 1)

		a.enter(token, actor, a.context(token, actor), "quest")
		started := a.runCommand(token, actor, a.runContext(token, actor), "adventure_start", map[string]any{"name": "travel-stage", "stage_id": "stage-00", "speed": 3, "command_id": "start"}, http.StatusOK)
		runID := started.Result.RunID
		a.exitRunCleanup(token, actor, runID)
		a.elapseActionWait(actor)
		a.runCommand(token, actor, a.runContext(token, actor), "run_operation", map[string]any{"command_id": "advance", "operation": "advance"}, http.StatusOK)

		a.expireRunInterval(runID, actor)
		obs := a.runContext(token, actor)
		if !slices.Contains(offeredEnum(t, obs, "run_operation", "operation"), "tool") {
			t.Fatalf("tool operation not offered for item-184: %+v", obs.Scene.Data.Run.Operations)
		}
		beforeVer, _ := a.readNormalRun(runID)

		bad := a.runCommand(token, actor, obs, "run_operation", map[string]any{
			"command_id": "stage-bad",
			"operation":  "tool",
			"input":      `{"destination_stage_id":"stage-01"}`,
		}, http.StatusConflict)
		if bad.Error.Code != "RUN_CONFLICT" {
			t.Fatalf("invalid stage error = %+v, want RUN_CONFLICT", bad.Error)
		}
		gotVer, afterBad := a.readNormalRun(runID)
		if gotVer != beforeVer || afterBad.Stage.ID != "stage-00" {
			t.Fatalf("rejected stage travel mutated run: ver=%d->%d stage=%s", beforeVer, gotVer, afterBad.Stage.ID)
		}
		if inv := a.queryItemDefs("inventory_items", actor); !slices.Equal(inv, []string{"item-184"}) {
			t.Fatalf("rejected stage travel consumed tool: %v", inv)
		}
		a.assertRowCount(`SELECT COUNT(*) FROM run_receipts WHERE run_id = ? AND command_id = 'stage-bad'`, runID, 0)

		ok := a.runCommand(token, actor, obs, "run_operation", map[string]any{
			"command_id": "stage-23",
			"operation":  "tool",
			"input":      `{"destination_stage_id":"stage-23"}`,
		}, http.StatusOK)
		if ok.Result.Version != beforeVer+1 {
			t.Fatalf("accepted stage travel result = %+v", ok.Result)
		}
		_, afterOK := a.readNormalRun(runID)
		if afterOK.Stage.ID != "stage-23" || afterOK.EncounterStageID != "stage-00" || afterOK.Round != 1 {
			t.Fatalf("stage-23 travel coordinates: stage=%s encounter=%s round=%d", afterOK.Stage.ID, afterOK.EncounterStageID, afterOK.Round)
		}
		if inv := a.queryItemDefs("inventory_items", actor); len(inv) != 0 {
			t.Fatalf("stage-23 travel did not consume item-184: %v", inv)
		}
	})
}

func TestNormalRunGatewayBoundedNPCResponse(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, actor := a.register()

	a.enter(token, actor, a.context(token, actor), "quest")
	started := a.runCommand(token, actor, a.runContext(token, actor), "adventure_start", map[string]any{"name": "bounded-npc", "stage_id": "stage-00", "speed": 3, "command_id": "start"}, http.StatusOK)
	runID := started.Result.RunID
	a.exitRunCleanup(token, actor, runID)
	a.elapseActionWait(actor)
	a.runCommand(token, actor, a.runContext(token, actor), "run_operation", map[string]any{"command_id": "advance", "operation": "advance"}, http.StatusOK)

	headTime := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	a.editRun(runID, func(state map[string]any) {
		battle := state["battle"].(map[string]any)
		var kept []any
		for _, raw := range battle["actors"].([]any) {
			entry := raw.(map[string]any)
			if entry["ID"] != actor {
				continue
			}
			entry["HP"], entry["MaxHP"] = 500, 500
			kept = append(kept, entry)
		}
		for _, enemyID := range []string{"foe-a", "foe-b", "foe-c"} {
			kept = append(kept, normalRunEnemy(enemyID, 900, 10, 95))
		}
		battle["actors"] = kept
		state["enemies"] = []string{"foe-a", "foe-b", "foe-c"}
		last, _ := state["last_actions"].(map[string]any)
		if last == nil {
			last = map[string]any{}
		}
		last["foe-a"] = headTime.Format(time.RFC3339Nano)
		delete(last, "foe-b")
		delete(last, "foe-c")
		state["last_actions"] = last
	})
	a.expireRunInterval(runID, actor)

	// Observation never advances NPC responses or roster order (_npc_action.cgi:89–100).
	obs := a.runContext(token, actor)
	again := a.runContext(token, actor)
	beforeVer, beforeRun := a.readNormalRun(runID)
	if again.Scene.Data.Run.Version != beforeVer || !slices.Equal(beforeRun.Enemies, []string{"foe-a", "foe-b", "foe-c"}) ||
		!beforeRun.LastActions["foe-b"].IsZero() || !beforeRun.LastActions["foe-c"].IsZero() {
		t.Fatalf("observation mutated NPC state: ver=%d enemies=%v last=%v", beforeVer, beforeRun.Enemies, beforeRun.LastActions)
	}
	if !slices.Contains(offeredEnum(t, obs, "run_operation", "operation"), "defend") {
		t.Fatalf("defend not offered: %+v", obs.Scene.Data.Run.Operations)
	}

	acted := a.runCommand(token, actor, obs, "run_operation", map[string]any{"command_id": "defend-1", "operation": "defend"}, http.StatusOK)
	if acted.Result.Version != beforeVer+1 {
		t.Fatalf("unexpected version after defend: %+v", acted.Result)
	}
	_, run := a.readNormalRun(runID)
	if run.Actor(actor).Temporary != corebattle.TemporaryDefense {
		t.Fatalf("defend temporary effect not persisted: %q", run.Actor(actor).Temporary)
	}
	if !run.LastActions["foe-a"].Equal(headTime) || run.LastActions["foe-b"].IsZero() || !run.LastActions["foe-c"].IsZero() {
		t.Fatalf("expected only first ready NPC (foe-b) to answer: %v", run.LastActions)
	}
	if !slices.Equal(run.Enemies, []string{"foe-b", "foe-c", "foe-a"}) {
		t.Fatalf("expected source head rotation [foe-b foe-c foe-a], got %v", run.Enemies)
	}
	if n := len(run.Log); n < 2 || run.Log[n-2].Operation == nil || run.Log[n-2].Operation.First.Name != "ぼうぎょ" ||
		run.Log[n-1].Name != "foe-b" {
		t.Fatalf("expected actor row followed by single foe-b NPC row, got %+v", run.Log)
	}
}

func TestGatewaySoloStartReuseRejectsRetiredCommandsAndIsolatesReplay(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	playerID, _, token, actor := a.registerAccount(true)
	ctx := context.Background()
	countRows := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := a.db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	var initialGold int
	if err := a.db.QueryRowContext(ctx, `SELECT money FROM characters WHERE id = ?`, actor).Scan(&initialGold); err != nil {
		t.Fatal(err)
	}

	// 1. Enter quest lobby, start Room 1 with solo start key, record a room-1 Replay scene (keeping version 1), and exit.
	a.command(token, actor, "scene_enter", map[string]any{"destination": "quest"}, http.StatusOK)
	a.elapseActionWait(actor)
	startParams := map[string]any{
		"name":       "solo-reuse-room",
		"stage_id":   "stage-00",
		"speed":      3,
		"command_id": "solo-reuse-key",
	}
	start1 := postRunCommand(a, token, actor, "adventure_start", startParams, http.StatusOK)
	runID1 := start1.Result.RunID
	if runID1 == "" || start1.Result.Version != 1 {
		t.Fatalf("room 1 start = %+v", start1.Result)
	}

	// Speak writes a room log row and stages a Replay scene without advancing run version.
	a.command(token, actor, "place_say", map[string]any{"text": "room1-unique-scene"}, http.StatusOK)
	a.elapseActionWait(actor)

	exit1Params := map[string]any{"run_id": runID1, "version": 1, "command_id": "exit-cmd-1"}
	exit1 := postRunCommand(a, token, actor, "run_exit", exit1Params, http.StatusOK)
	if exit1.Result.RunID != runID1 || exit1.Result.Disposition != "exit" || exit1.Result.Replay != "saved" {
		t.Fatalf("room 1 exit = %+v", exit1.Result)
	}

	// Exact retry of run_exit and adventure_start before retirement both recover saved receipts.
	exit1Replay := postRunCommand(a, token, actor, "run_exit", exit1Params, http.StatusOK)
	if exit1Replay.Result != exit1.Result {
		t.Fatalf("room 1 exit replay = %+v, want %+v", exit1Replay.Result, exit1.Result)
	}
	start1Replay := postRunCommand(a, token, actor, "adventure_start", startParams, http.StatusOK)
	if start1Replay.Result != start1.Result {
		t.Fatalf("room 1 start replay = %+v, want %+v", start1Replay.Result, start1.Result)
	}

	// Snapshot room 1's Replay archive copy before retirement.
	var copy1ID string
	var copy1Prefix int
	if err := a.db.QueryRowContext(ctx, `SELECT id, prefix_len FROM replay_archive_copies WHERE run_id = ? AND recipient_id = ?`, runID1, actor).Scan(&copy1ID, &copy1Prefix); err != nil {
		t.Fatalf("room 1 replay copy: %v", err)
	}
	if copy1Prefix != 1 {
		t.Fatalf("room 1 replay prefix_len = %d, want 1", copy1Prefix)
	}

	// Seed surviving unpaid stock from a retired pre-migration solo run ID and from room 1.
	legacySum := sha256.Sum256([]byte("normal-adventure:solo:" + actor + ":solo-reuse-key"))
	legacyRetiredRunID := hex.EncodeToString(legacySum[:16])
	unpaidLegacy, err := json.Marshal(runhost.Recipient{
		PlayerID:    playerID,
		Disposition: "timeout",
		Pending:     runhost.Earnings{Gold: 13},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.ExecContext(ctx,
		`INSERT INTO run_recipients (run_id, character_id, roster_order, disposition, recipient_json) VALUES (?, ?, 0, 'timeout', ?)`,
		legacyRetiredRunID, actor, unpaidLegacy); err != nil {
		t.Fatal(err)
	}
	unpaidRoom1, err := json.Marshal(runhost.Recipient{
		PlayerID:    playerID,
		Disposition: "timeout",
		Pending:     runhost.Earnings{Gold: 17},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.ExecContext(ctx,
		`UPDATE run_recipients SET disposition = 'timeout', recipient_json = ? WHERE run_id = ? AND character_id = ?`,
		unpaidRoom1, runID1, actor); err != nil {
		t.Fatal(err)
	}

	// 2. Age room 1 past 24h retention and retire it via the real RetireDisposedRuns.
	if _, err := a.db.ExecContext(ctx, `UPDATE runs SET disposed_at = UTC_TIMESTAMP(6) - INTERVAL 25 HOUR WHERE run_id = ?`, runID1); err != nil {
		t.Fatal(err)
	}
	repo, err := database.NewRunRepository[adventure.NormalRun](a.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.RetireDisposedRuns(ctx, 24*time.Hour, 100); err != nil {
		t.Fatalf("RetireDisposedRuns: %v", err)
	}
	a.assertRowCount(`SELECT COUNT(*) FROM run_receipts WHERE run_id = ?`, runID1, 0)
	a.assertRowCount(`SELECT COUNT(*) FROM runs WHERE run_id = ?`, runID1, 0)
	if n := countRows(`SELECT COUNT(*) FROM run_recipients WHERE character_id = ? AND run_id IN (?, ?)`, actor, runID1, legacyRetiredRunID); n != 2 {
		t.Fatalf("surviving unpaid recipients = %d, want 2", n)
	}

	// 3. Reuse the exact same solo start key; a new room with a distinct run_id opens at version 1.
	a.elapseActionWait(actor)
	start2 := postRunCommand(a, token, actor, "adventure_start", startParams, http.StatusOK)
	runID2 := start2.Result.RunID
	if runID2 == "" || runID2 == runID1 || start2.Result.Version != 1 {
		t.Fatalf("room 2 start = %+v (room 1 was %q)", start2.Result, runID1)
	}
	if n := countRows(`SELECT COUNT(*) FROM run_enrollments WHERE character_id = ? AND run_id = ?`, actor, runID2); n != 1 {
		t.Fatalf("room 2 enrollment count = %d, want 1", n)
	}

	// 4. Resending room 1's retired run_exit is rejected and cannot touch room 2 or its enrollment.
	a.elapseActionWait(actor)
	retired := a.command(token, actor, "run_exit", exit1Params, http.StatusNotFound)
	if retired.Error.Code != "RUN_NOT_FOUND" {
		t.Fatalf("retired run_exit = %+v, want 404 RUN_NOT_FOUND", retired.Error)
	}
	if n := countRows(`SELECT COUNT(*) FROM run_enrollments WHERE character_id = ? AND run_id = ?`, actor, runID2); n != 1 {
		t.Fatalf("room 2 enrollment count = %d, want 1", n)
	}
	var ver2 int
	if err := a.db.QueryRowContext(ctx, `SELECT version FROM runs WHERE run_id = ? AND state_json IS NOT NULL`, runID2).Scan(&ver2); err != nil || ver2 != 1 {
		t.Fatalf("room 2 after retired command: ver=%d err=%v", ver2, err)
	}

	// 5. Room 2 records its own Replay scene and exits cleanly with a fresh command, paying surviving stock once.
	a.command(token, actor, "place_say", map[string]any{"text": "room2-unique-scene"}, http.StatusOK)
	a.elapseActionWait(actor)
	exit2 := postRunCommand(a, token, actor, "run_exit", map[string]any{"run_id": runID2, "version": 1, "command_id": "exit-cmd-2"}, http.StatusOK)
	if exit2.Result.RunID != runID2 || exit2.Result.Version != 2 || exit2.Result.Disposition != "exit" || exit2.Result.Replay != "saved" {
		t.Fatalf("room 2 exit = %+v", exit2.Result)
	}
	a.assertRowCount(`SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?`, actor, 0)
	if n := countRows(`SELECT COUNT(*) FROM run_recipients WHERE character_id = ? AND run_id IN (?, ?)`, actor, runID1, legacyRetiredRunID); n != 0 {
		t.Fatalf("unpaid recipients left after claim = %d, want 0", n)
	}

	var afterGold int
	if err := a.db.QueryRowContext(ctx, `SELECT money FROM characters WHERE id = ?`, actor).Scan(&afterGold); err != nil {
		t.Fatal(err)
	}
	if gotGain := afterGold - initialGold; gotGain != 30 {
		t.Fatalf("surviving unpaid stock gold gain = %d, want 30 (13 legacy + 17 room1)", gotGain)
	}

	// 6. Verify Replay isolation: room 1 copy stays unchanged, room 2 holds only its own scene.
	var copy1PrefixAfter int
	if err := a.db.QueryRowContext(ctx, `SELECT prefix_len FROM replay_archive_copies WHERE id = ?`, copy1ID).Scan(&copy1PrefixAfter); err != nil || copy1PrefixAfter != copy1Prefix {
		t.Fatalf("room 1 replay copy mutated: prefix=%d want %d err=%v", copy1PrefixAfter, copy1Prefix, err)
	}
	var copy2ID string
	var copy2Prefix int
	if err := a.db.QueryRowContext(ctx, `SELECT id, prefix_len FROM replay_archive_copies WHERE run_id = ? AND recipient_id = ?`, runID2, actor).Scan(&copy2ID, &copy2Prefix); err != nil {
		t.Fatalf("room 2 replay copy: %v", err)
	}
	if copy2ID == copy1ID || copy2Prefix != 1 {
		t.Fatalf("room 2 replay copy = (%q, %d), want distinct copy with prefix_len=1", copy2ID, copy2Prefix)
	}
	var room2Scene string
	if err := a.db.QueryRowContext(ctx, `SELECT scene_json FROM replay_scenes WHERE run_id = ? AND seq = 1`, runID2).Scan(&room2Scene); err != nil {
		t.Fatalf("room 2 scene: %v", err)
	}
	if !strings.Contains(room2Scene, "room2-unique-scene") || strings.Contains(room2Scene, "room1-unique-scene") {
		t.Fatalf("room 2 replay scene contaminated: %s", room2Scene)
	}
	var latestCopyID string
	if err := a.db.QueryRowContext(ctx, `SELECT copy_id FROM replay_latest_slots WHERE recipient_id = ?`, actor).Scan(&latestCopyID); err != nil || latestCopyID != copy2ID {
		t.Fatalf("replay_latest_slots copy_id = %q, want %q (err=%v)", latestCopyID, copy2ID, err)
	}
}
