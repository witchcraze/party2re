package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	jobapp "github.com/witchcraze/party2re/internal/job"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type jobTempleFixture struct {
	*gatewayFixture
	JobService
	log       fakePlaceLog
	status    jobapp.TempleStatus
	statusErr error
	calls     []string
}

func (f *jobTempleFixture) ListDefinitions() []corejob.Definition {
	return []corejob.Definition{{ID: "starter", Name: "----"}, {ID: "job-01", Name: "戦士"}, {ID: "job-05", Name: "僧侶"}, {ID: "job-33", Name: "賢者"}}
}

func (f *jobTempleFixture) TempleStatus(context.Context, string) (jobapp.TempleStatus, error) {
	return f.status, f.statusErr
}

func (f *jobTempleFixture) done(ctx context.Context, actor, call string) (corecharacter.Character, corejob.CharacterJob, error) {
	f.calls = append(f.calls, call)
	_, err := f.execute(ctx, actor, 0)
	return corecharacter.Character{ID: actor, Name: "勇者", JobID: "job-05"}, corejob.CharacterJob{CurrentJobID: "job-05"}, err
}

func (f *jobTempleFixture) ChangeJob(ctx context.Context, actor, target string) (corecharacter.Character, jobapp.ChangeResult, error) {
	char, job, err := f.done(ctx, actor, "change "+target)
	char.JobID, job.CurrentJobID = target, target
	res := jobapp.ChangeResult{CharacterJob: job}
	if target == "job-33" {
		res.ConsumedItemID = "item-027"
		res.MasteredJobID = "job-01"
		res.CompletedAll = true
	}
	return char, res, err
}

func (f *jobTempleFixture) ExchangeJob(ctx context.Context, actor, job, old string) (corecharacter.Character, corejob.CharacterJob, error) {
	char, state, err := f.done(ctx, actor, "exchange "+job+" "+old)
	char.JobID, char.OldJobID = job, old
	return char, state, err
}

func (f *jobTempleFixture) RestoreJobMemory(ctx context.Context, actor string) (corecharacter.Character, corejob.CharacterJob, error) {
	return f.done(ctx, actor, "restore")
}

func (f *jobTempleFixture) RecallFutureMemory(ctx context.Context, actor, memory string) (corecharacter.Character, jobapp.FutureRecallResult, error) {
	char, job, err := f.done(ctx, actor, "future "+memory)
	return char, jobapp.FutureRecallResult{CharacterJob: job, MemoryNumber: 2}, err
}

func newJobTempleFixture(t *testing.T) (*jobTempleFixture, *gatewayNavigationStore, http.Handler) {
	t.Helper()
	f := &jobTempleFixture{gatewayFixture: newGatewayFixture(t), status: jobapp.TempleStatus{
		Changeable:      []corejob.Definition{{ID: "job-01", Name: "戦士"}},
		Recallable:      []corejob.Definition{{ID: "job-01", Name: "戦士"}, {ID: "job-05", Name: "僧侶"}},
		RecallOld:       []corejob.Definition{{ID: "job-01", Name: "戦士"}, {ID: "job-05", Name: "僧侶"}, {ID: "job-14", Name: "踊り子"}},
		RecallItem:      "item-168",
		FutureMemories:  []corecharacter.FutureMemory{{ID: "fm1", JobID: "job-05", OldJobID: "job-01", Level: 40, MaxHP: 300}},
		CanRecall:       true,
		CanRecallFuture: true,
	}}
	f.char.Name, f.char.MonsterKills, f.char.CasinoWins = "勇者", 12, 3
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "job"}}
	pc := contexttest.NewService(f.gatewayFixture, f.gatewayFixture, timertest.NewMemoryService(), testNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true}, playercontext.SceneDefinition{ID: "job", Parent: "town"}))
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
		WithJob(f), WithPlayerContext(pc), WithPlaceLog(&f.log), func(h *Handler) { h.homes = f.gatewayFixture })
	if err != nil {
		t.Fatal(err)
	}
	return f, store, h.Router()
}

func TestJobTempleSceneObservesChoices(t *testing.T) {
	f, store, router := newJobTempleFixture(t)
	f.char.SP, f.char.Stats.Attack, f.char.Stats.Defense, f.char.Stats.Agility = 7, 11, 12, 13
	status, observation := navigationGET(t, router)
	data := decodeSceneData[JobTempleSceneData](t, observation)
	if data.PreviousJob != nil || data.StoredStats != (StoredStats{SP: 7, Attack: 11, Defense: 12, Agility: 13}) {
		t.Fatalf("own values: %+v", data)
	}
	f.char.OldJobID, f.char.OldSP = "job-05", 0
	_, changed := navigationGET(t, router)
	if got := decodeSceneData[JobTempleSceneData](t, changed).PreviousJob; got == nil || *got != (PreviousJob{JobOption: JobOption{JobID: "job-05", Name: "僧侶"}}) {
		t.Fatalf("previous job: %+v", got)
	}
	if status != 200 || observation.Scene.Title != "転職の神殿" || len(data.Jobs) != 1 || data.Jobs[0] != (JobOption{JobID: "job-01", Name: "戦士"}) ||
		len(data.RecallJobs) != 2 || len(data.RecallOldJobs) != 3 || data.JobMemory != "" || len(data.FutureMemories) != 1 ||
		data.FutureMemories[0] != (JobFutureMemory{ID: "fm1", JobName: "僧侶", OldJobName: "戦士", Level: 40, MaxHP: 300}) {
		t.Fatalf("scene: %d %+v", status, data)
	}
	for _, action := range []string{"job_change", "job_recall", "job_future_recall", "npc_talk", "npc_inspect", "place_say", "scene_back"} {
		if !offered(observation, action) {
			t.Fatalf("missing %s", action)
		}
	}
	if offered(observation, "job_restore") {
		t.Fatal("job_restore offered without a persistent memory")
	}
	if store.writes != 0 || f.executions != 0 {
		t.Fatalf("GET mutated: writes %d executions %d", store.writes, f.executions)
	}
}

func TestJobTempleOffersMemoryCommandsByState(t *testing.T) {
	for _, tc := range []struct {
		name            string
		memory          *corecharacter.JobMemory
		canRecall       bool
		canRestore      bool
		canRecallFuture bool
		offer           map[string]bool
	}{
		{"restore only", nil, false, true, false,
			map[string]bool{"job_restore": true, "job_recall": false, "job_future_recall": false}},
		{"all memory commands hidden", nil, false, false, false,
			map[string]bool{"job_restore": false, "job_recall": false, "job_future_recall": false}},
		{"future recall only despite persistent memory field", &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindPersistent}, false, false, true,
			map[string]bool{"job_restore": false, "job_recall": false, "job_future_recall": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, router := newJobTempleFixture(t)
			f.char.JobMemory = tc.memory
			f.status.CanRecall = tc.canRecall
			f.status.CanRestore = tc.canRestore
			f.status.CanRecallFuture = tc.canRecallFuture
			_, observation := navigationGET(t, router)
			for action, want := range tc.offer {
				if offered(observation, action) != want {
					t.Fatalf("%s offered=%v", action, !want)
				}
			}
		})
	}
}

func TestJobTempleSceneFailsOnRequiredRead(t *testing.T) {
	f, _, router := newJobTempleFixture(t)
	f.statusErr = errors.New("private")
	if status, observation := navigationGET(t, router); status != 500 || observation.Scene.Data != nil {
		t.Fatalf("partial observation: %d %+v", status, observation)
	}
}

func TestJobTempleCommands(t *testing.T) {
	for _, tc := range []struct {
		action, params, call, actor, message string
	}{
		{"job_change", `{"job_id":"job-05"}`, "change job-05", "＠てんしょく>僧侶", "勇者よ、今日からお主は僧侶じゃ。腕を振るってこい！"},
		// job_change.cgi:164-179 names the consumed item before the blessing.
		{"job_change", `{"job_id":"job-33"}`, "change job-33", "＠てんしょく>賢者 勇者は「戦士」を極めました。 勇者は全ジョブのマスターを達成しました。", "賢者の悟りを転職に使ったぞ。勇者よ、今日からお主は賢者じゃ。腕を振るってこい！"},
		{"job_recall", `{"job_id":"job-05","old_job_id":"job-01"}`, "exchange job-05 job-01", "＠おもいだす>僧侶＠まえ>戦士", "勇者よ、かつての職の記憶が戻ったぞ。"},
		{"job_restore", `{}`, "restore", "＠おもいだす>はい", "勇者よ、これで元の職じゃ。懐かしかろう。"},
		{"job_future_recall", `{"memory_id":"fm1"}`, "future fm1", "＠よびおこす>2", "勇者よ、未来の職の記憶が戻ったぞ。"},
	} {
		t.Run(tc.action+tc.call, func(t *testing.T) {
			f, _, router := newJobTempleFixture(t)
			f.char.JobMemory = &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindPersistent} // offers job_restore
			if tc.action != "job_restore" {
				f.char.JobMemory = nil
			}
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
			assertEcho(t, &f.log, status, raw, echoCase{action: tc.action, actor: tc.actor, reply: tc.message})
			got := tavernResult[JobTempleResult](t, raw)
			wantJob := "job-05"
			if tc.call == "change job-33" {
				wantJob = "job-33"
			}
			if status != 200 || len(f.calls) != 1 || got.Message != tc.message || got.Character.JobID != wantJob {
				t.Fatalf("%d %v %+v", status, f.calls, got)
			}
		})
	}
}

func TestJobTempleRejectsInvalidParams(t *testing.T) {
	f, _, router := newJobTempleFixture(t)
	for _, body := range []string{
		saleGatewayBody("job_change", `{}`), saleGatewayBody("job_change", `{"job_id":"job-01","x":1}`),
		saleGatewayBody("job_recall", `{"job_id":"job-05"}`), saleGatewayBody("job_recall", `{"job_id":"job-05","old_job_id":"job-01","item_id":"item-168"}`),
		saleGatewayBody("job_future_recall", `{"memory_id":1}`),
	} {
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", body, nil)
		if status/100 != 4 || len(f.calls) != 0 {
			t.Fatalf("%s executed: %d %s", body, status, raw)
		}
	}
}

func TestJobTempleCommandErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		code   string
		status int
	}{
		{corejob.ErrJobUnavailable, "JOB_UNAVAILABLE", 409},
		{corejob.ErrDefinitionNotFound, "JOB_UNAVAILABLE", 409},
		{jobapp.ErrRequiredItem, "JOB_REQUIRED_ITEM", 409},
		{jobapp.ErrRequiredArmor, "JOB_REQUIRED_ARMOR", 409},
		{jobapp.ErrFutureMemoryNotFound, "JOB_FUTURE_MEMORY_NOT_FOUND", 409},
		{errors.New("private storage failure"), "EXECUTION_FAILED", 500},
	} {
		t.Run(tc.code, func(t *testing.T) {
			f, _, router := newJobTempleFixture(t)
			f.executionErr = fmt.Errorf("private wrapped: %w", tc.err)
			status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("job_change", `{"job_id":"job-01"}`), nil)
			assertGatewayError(t, got, tc.code)
			if f.log.writes != 0 || status != tc.status || strings.Contains(fmt.Sprint(got), "private") {
				t.Fatalf("error mapping: %d %s", status, got)
			}
		})
	}
}

func TestJobTemplePriestInspectsRecords(t *testing.T) {
	_, _, router := newJobTempleFixture(t)
	_, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"npc_inspect","params":{}}`, nil)
	if r := npcResult(t, raw); r.NPCName != "@神官" || !r.Private || r.Dialogue != "モンスターを退けた回数：12回\n対人戦での勝利：0回\n封印の解除：0回\n封印の成功：0回\nカジノでの勝利：3回" {
		t.Fatalf("npc_inspect %+v", r)
	}
	for range 40 {
		_, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"npc_talk","params":{}}`, nil)
		if r := npcResult(t, raw); r.NPCName != "@神官" || strings.Contains(r.Dialogue, "----") || strings.Contains(r.Dialogue, "ダーマ") {
			t.Fatalf("npc_talk %+v", r)
		}
	}
}
