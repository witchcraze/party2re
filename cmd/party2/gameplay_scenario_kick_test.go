package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/database"
)

// The leader's round-0 ＠きっく sends a member back to the quest place under
// the configured wait with a private notice (_skill.cgi:163–164,796–837).
func TestGameplayScenario_RoundZeroRunKick(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	questRoom := questName("kickers")
	a.kickWait = 90 * time.Second
	a.restart()
	leaderToken, leader := a.register()
	memberToken, member := a.register()

	a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest")
	a.offered(leaderToken, leader, a.context(leaderToken, leader), "party_create", map[string]any{"name": questRoom, "stage_id": "stage-00", "speed": 3, "max_members": 4}, http.StatusOK)
	quest := a.enter(memberToken, member, a.context(memberToken, member), "quest")
	parties := sceneData[struct {
		Parties []questPartyRow `json:"parties"`
	}](t, quest).Parties
	i := slices.IndexFunc(parties, func(p questPartyRow) bool { return p.Name == questRoom })
	if i < 0 {
		t.Fatalf("lobby not listed: %+v", parties)
	}
	a.offered(memberToken, member, quest, "scene_select", parties[i].SelectParams, http.StatusOK)
	a.offered(memberToken, member, a.context(memberToken, member), "party_join", nil, http.StatusOK)
	a.elapseActionWait(leader)
	a.elapseActionWait(member)
	started := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "party_start", nil, http.StatusOK)
	if started.Result.Round != 0 || !submittable(started.Context, "kick") || submittable(a.runContext(memberToken, member), "kick") {
		t.Fatalf("round-0 kick offer: %+v", started.Context.Scene.Data.Run)
	}

	a.elapseActionWait(leader)
	a.expireRunInterval(started.Result.RunID, leader)
	kicked := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "run_operation", map[string]any{"command_id": "kick-1", "operation": "kick", "target_id": member}, http.StatusOK)
	if run := kicked.Context.Scene.Data.Run; run == nil || len(run.Actors) != 1 || len(kicked.Context.Scene.PlaceLog) == 0 || !strings.HasSuffix(kicked.Context.Scene.PlaceLog[0].Text, "を部屋から外しました。") {
		t.Fatalf("leader after kick: %+v", kicked.Context.Scene)
	}
	if wait := time.UnixMilli(a.actionWaitDeadline(member)); time.Until(wait) <= time.Minute {
		t.Fatalf("kicked member wait ends at %v", wait)
	}
	// The started lobby the member had selected is gone; going back lands in the quest place.
	if stale := a.runContext(memberToken, member); stale.Scene.Kind != "selection_unavailable" || stale.Scene.Data.Run != nil {
		t.Fatalf("kicked member scene: %+v", stale.Scene)
	}
	a.elapseActionWait(member)
	a.command(memberToken, member, "scene_back", map[string]any{}, http.StatusOK)
	back := a.runContext(memberToken, member)
	if back.Scene.Data.Run != nil || !slices.ContainsFunc(back.Scene.PlaceLog, func(row struct {
		Name string `json:"name"`
		Text string `json:"text"`
	}) bool {
		return strings.HasPrefix(row.Text, questRoom+"のリーダー") && strings.HasSuffix(row.Text, "により部屋から外されました。")
	}) {
		t.Fatalf("quest place after kick: %+v", back.Scene)
	}

	a.elapseActionWait(leader)
	a.expireRunInterval(started.Result.RunID, leader)
	a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "run_exit", map[string]any{"command_id": "exit-1"}, http.StatusOK)
}

type kickOverlapValkeyClient struct {
	valkeygo.Client
	suffix  string
	armed   atomic.Bool
	paused  chan struct{}
	release chan struct{}
}

func (c *kickOverlapValkeyClient) Do(ctx context.Context, cmd valkeygo.Completed) valkeygo.ValkeyResult {
	if args := cmd.Commands(); len(args) >= 2 && strings.EqualFold(args[0], "EXISTS") && strings.HasSuffix(args[1], c.suffix) {
		if c.armed.CompareAndSwap(true, false) {
			close(c.paused)
			select {
			case <-c.release:
			case <-ctx.Done():
			}
		}
	}
	return c.Client.Do(ctx, cmd)
}

// Overlapping submissions of the same round-0 ＠きっく must leave one private
// quest-place notice, one SQL receipt and the original target wait deadline.
func TestGameplayScenario_RoundZeroRunKickOverlappingReplay(t *testing.T) {
	t.Parallel()
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("requires MariaDB and Valkey")
	}
	tables, err := scenarioBaseTables()
	if err != nil {
		t.Fatal(err)
	}
	db := database.CreateTestDatabase(t, tables...)
	baseClient := newIsolatedValkeyClient(t)
	hook := &kickOverlapValkeyClient{
		Client:  baseClient,
		paused:  make(chan struct{}),
		release: make(chan struct{}),
	}
	a := newScenarioAppWithDB(t, db, hook)

	leaderToken, leader := a.register()
	memberToken, member := a.register()

	a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest")
	a.offered(leaderToken, leader, a.context(leaderToken, leader), "party_create", map[string]any{"name": "kickers", "stage_id": "stage-00", "speed": 3, "max_members": 4}, http.StatusOK)
	quest := a.enter(memberToken, member, a.context(memberToken, member), "quest")
	parties := sceneData[struct {
		Parties []questPartyRow `json:"parties"`
	}](t, quest).Parties
	i := slices.IndexFunc(parties, func(p questPartyRow) bool { return p.Name == "kickers" })
	if i < 0 {
		t.Fatalf("lobby not listed: %+v", parties)
	}
	a.offered(memberToken, member, quest, "scene_select", parties[i].SelectParams, http.StatusOK)
	a.offered(memberToken, member, a.context(memberToken, member), "party_join", nil, http.StatusOK)
	a.elapseActionWait(leader)
	a.elapseActionWait(member)
	started := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "party_start", nil, http.StatusOK)

	a.elapseActionWait(leader)
	a.expireRunInterval(started.Result.RunID, leader)
	before := a.runContext(leaderToken, leader)
	if before.Scene.Data.Run == nil {
		t.Fatalf("leader run context missing: %+v", before.Scene)
	}
	payload, err := json.Marshal(map[string]any{
		"action": "run_operation",
		"params": map[string]any{
			"run_id":     before.Scene.Data.Run.RunID,
			"version":    before.Scene.Data.Run.Version,
			"command_id": "kick-overlap-1",
			"operation":  "kick",
			"target_id":  member,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	postKick := func() (int, []byte) {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/characters/"+leader+"/actions", strings.NewReader(string(payload)))
		if a.remoteAddr != "" {
			r.RemoteAddr = a.remoteAddr
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+leaderToken)
		w := httptest.NewRecorder()
		a.router.ServeHTTP(w, r)
		return w.Code, w.Body.Bytes()
	}

	hook.suffix = ":asleep:" + leader
	hook.armed.Store(true)
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(hook.release) }) }
	t.Cleanup(release)

	type kickResp struct {
		status int
		body   []byte
	}
	firstDone := make(chan kickResp, 1)
	go func() {
		status, body := postKick()
		firstDone <- kickResp{status: status, body: body}
	}()

	select {
	case <-hook.paused:
	case <-time.After(5 * time.Second):
		release()
		t.Fatal("timed out waiting for first kick to pause after receipt lookup")
	}

	secondStatus, secondBody := postKick()
	if secondStatus != http.StatusOK {
		release()
		t.Fatalf("second overlapping kick status = %d, body = %s", secondStatus, secondBody)
	}
	waitAfterSecond := a.actionWaitDeadline(member)
	if wait := time.UnixMilli(waitAfterSecond); time.Until(wait) < 50*time.Second {
		release()
		t.Fatalf("kicked member wait ends at %v", wait)
	}

	release()
	var first kickResp
	select {
	case first = <-firstDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for paused first kick to complete")
	}
	if first.status != http.StatusOK {
		t.Fatalf("first overlapping kick status = %d, body = %s", first.status, first.body)
	}

	decodeResult := func(body []byte) string {
		t.Helper()
		var env struct {
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			t.Fatalf("decode response: %v (%s)", err, body)
		}
		return string(env.Result)
	}
	firstResult := decodeResult(first.body)
	secondResult := decodeResult(secondBody)
	if firstResult != secondResult {
		t.Fatalf("overlapping kick results differ:\nfirst:  %s\nsecond: %s", firstResult, secondResult)
	}
	if gotWait := a.actionWaitDeadline(member); gotWait != waitAfterSecond {
		t.Fatalf("member wait deadline changed across overlapping kick: got %d, want %d", gotWait, waitAfterSecond)
	}

	// Sequential replay must also return the original result without adding another notice.
	replayStatus, replayBody := postKick()
	if replayStatus != http.StatusOK {
		t.Fatalf("sequential replay status = %d, body = %s", replayStatus, replayBody)
	}
	if got := decodeResult(replayBody); got != secondResult {
		t.Fatalf("sequential replay result = %s, want %s", got, secondResult)
	}

	var receiptCount int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM run_receipts WHERE run_id=? AND command_id=?`, before.Scene.Data.Run.RunID, "kick-overlap-1").Scan(&receiptCount); err != nil {
		t.Fatalf("count run_receipts: %v", err)
	}
	if receiptCount != 1 {
		t.Fatalf("run_receipts count = %d, want 1", receiptCount)
	}

	a.elapseActionWait(member)
	a.command(memberToken, member, "scene_back", map[string]any{}, http.StatusOK)
	back := a.runContext(memberToken, member)
	notices := 0
	for _, row := range back.Scene.PlaceLog {
		if strings.HasPrefix(row.Text, "kickersのリーダー") && strings.HasSuffix(row.Text, "により部屋から外されました。") {
			notices++
		}
	}
	if notices != 1 {
		t.Fatalf("private kick notices = %d, want 1 (log=%+v)", notices, back.Scene.PlaceLog)
	}

	a.elapseActionWait(leader)
	a.expireRunInterval(started.Result.RunID, leader)
	a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "run_exit", map[string]any{"command_id": "exit-overlap-1"}, http.StatusOK)
}
