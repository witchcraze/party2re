package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/runhost"
)

func TestChallengeIdleSweepProductionWiring(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	start := func(name string) (token, actor, runID string) {
		t.Helper()
		_, _, token, actor = a.registerAccount(false)
		a.enter(token, actor, a.context(token, actor), "quest")
		out := a.runCommand(token, actor, a.runContext(token, actor), "challenge_start", map[string]any{
			"name": name, "stage_id": "0", "speed": 3, "command_id": "start",
		}, http.StatusOK)
		return token, actor, out.Result.RunID
	}
	token, actor, idle := start(questName("idle-trial"))
	_, liveActor, live := start(questName("live-trial"))
	stock := runhost.Earnings{EXP: 17, Gold: 23}
	a.editRun(idle, func(state map[string]any) {
		state["last_activity"] = time.Now().UTC().Add(-31 * time.Minute)
		state["recipients"].(map[string]any)[actor].(map[string]any)["pending"] = stock
	})

	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	var projectionFailed atomic.Bool
	readRecipient := func() runhost.Recipient {
		t.Helper()
		var raw []byte
		if err := a.db.QueryRowContext(ctx, `SELECT recipient_json FROM run_recipients WHERE run_id = ? AND character_id = ?`, idle, actor).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var p runhost.Recipient
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	waitForPenalty := func(pending bool) runhost.Recipient {
		t.Helper()
		workerCtx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		worker := a.worker
		go func() {
			defer close(done)
			worker.Run(workerCtx)
		}()
		defer func() {
			stop()
			<-done
		}()
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for {
			p := readRecipient()
			if p.Disposition == "timeout" && p.TimerPending == pending && (!pending || projectionFailed.Load()) {
				return p
			}
			select {
			case <-ctx.Done():
				t.Fatalf("worker did not finish timeout phase (pending=%t): %+v", pending, p)
			case <-tick.C:
			}
		}
	}

	// Both worker phases finish without an observation or command for either run.
	client := a.valkey
	sleepKey := timer.PrefixTimer + timer.CategorySleep + ":" + actor
	a.valkey = &valkeyCommandFault{Client: client, before: func(_ context.Context, command []string) error {
		if len(command) >= 2 && command[0] == "SET" && command[1] == sleepKey {
			projectionFailed.Store(true)
			return errors.New("challenge sleep timer write failed")
		}
		return nil
	}}
	var lastSaveSec int64
	if err := a.db.QueryRowContext(ctx, `SELECT last_gameplay_at FROM character_activity WHERE character_id = ? AND NOT is_baseline`, actor).Scan(&lastSaveSec); err != nil {
		t.Fatalf("read character_activity: %v", err)
	}
	wantUntil := time.Unix(lastSaveSec, 0).UTC().Add(time.Hour)
	a.restart()
	pending := waitForPenalty(true)
	if pending.Pending != stock || pending.Applied != (runhost.Earnings{}) || !pending.PenaltyUntil.Equal(wantUntil) {
		t.Fatalf("committed timeout: %+v, want PenaltyUntil=%s", pending, wantUntil)
	}
	a.assertRowCount("SELECT COUNT(*) FROM run_enrollments WHERE run_id = ?", idle, 1)

	a.valkey = client
	a.restart()
	settled := waitForPenalty(false)
	pending.TimerPending = false
	if settled != pending {
		t.Fatalf("worker retry changed the deadline or settlement: %+v, want %+v", settled, pending)
	}
	a.assertRowCount("SELECT COUNT(*) FROM run_enrollments WHERE run_id = ?", idle, 0)
	a.assertRowCount("SELECT COUNT(*) FROM runs WHERE run_id = ? AND state_json IS NULL", idle, 1)
	a.assertRowCount("SELECT COUNT(*) FROM run_enrollments WHERE run_id = ?", live, 1)
	deadline, err := client.Do(ctx, client.B().Pexpiretime().Key(sleepKey).Build()).ToInt64()
	if err != nil || deadline != settled.PenaltyUntil.UnixMilli() {
		t.Fatalf("Valkey sleep deadline=%d, want %d; err=%v", deadline, settled.PenaltyUntil.UnixMilli(), err)
	}
	if active, err := timer.NewService(client).IsLocked(ctx, timer.CategorySleep, liveActor); err != nil || active {
		t.Fatalf("live participant sleep: %t %v", active, err)
	}
	if view := a.context(token, actor); !view.Character.IsSleeping || view.offers("home_wake") {
		t.Fatalf("post-timeout sleep: sleeping=%t wake=%t", view.Character.IsSleeping, view.offers("home_wake"))
	}
}
