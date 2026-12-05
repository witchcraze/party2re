package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
)

// runStub records run port calls and keeps receipts like the run host:
// a stored identity replays only for identical input.
type runStub struct {
	t         *testing.T
	obs       *runhost.Observation
	receipts  map[string]runhost.Receipt
	commands  []runhost.Command
	enters    []string
	replays   []runhost.Admission
	replay    *runhost.Receipt
	err       error
	recovered int
	tames     []battle.MonsterTameResult
	blocked   string
	delivery  *runhost.DeliveryOutcome
	after     func()
}

func (s *runStub) Command(_ context.Context, cmd runhost.Command) (runhost.Receipt, error) {
	s.commands = append(s.commands, cmd)
	if r, ok := s.receipts[cmd.RunID+"/"+cmd.ID]; ok {
		if r.Command != cmd {
			return runhost.Receipt{}, runhost.ErrConflict
		}
		return r, nil
	}
	if s.err != nil {
		return runhost.Receipt{}, s.err
	}
	if s.receipts == nil {
		s.receipts = map[string]runhost.Receipt{}
	}
	r := runhost.Receipt{Command: cmd, Version: cmd.Version + 1, Round: 1, Disposition: "", MonsterTames: s.tames, BlockedByStatus: s.blocked}
	if cmd.Action == "exit" && s.blocked == "" {
		r.Disposition = "exit"
		r.Delivery = s.delivery
	}
	s.receipts[cmd.RunID+"/"+cmd.ID] = r
	if s.after != nil {
		s.after()
	}
	return r, nil
}

func (s *runStub) GetRunReceipt(_ context.Context, player, actor, runID, key string) (*runhost.Receipt, error) {
	r, ok := s.receipts[runID+"/"+key]
	if !ok {
		return nil, nil
	}
	if r.Command.PlayerID != player || r.Command.ActorID != actor {
		return nil, runhost.ErrForbidden
	}
	return &r, nil
}

func (s *runStub) ObserveRun(_ context.Context, player, actor string) (*runhost.Observation, error) {
	if player != "owner" || actor != "hero" {
		return nil, runhost.ErrForbidden
	}
	return s.obs, nil
}

func (s *runStub) RecoverTimeout(context.Context, string, string, string) error {
	s.recovered++
	return s.err
}

func (s *runStub) Enroll(_ context.Context, player, key string, a runhost.Admission) (runhost.Receipt, error) {
	actor := a.ActorID
	call := fmt.Sprintf("%s/%s/%s/%s/%s/%s/%d", player, actor, key, a.Name, a.StageID, a.Mode, a.Speed)
	if !a.AllowSpectators || a.Password != "" {
		call += fmt.Sprintf("/visitors=%t/%s", a.AllowSpectators, a.Password)
	}
	s.enters = append(s.enters, call)
	if s.err != nil {
		return runhost.Receipt{}, s.err
	}
	return runhost.Receipt{Command: runhost.Command{PlayerID: player, ActorID: actor, RunID: "run", ID: "enroll", Action: "enroll"}, Version: 1}, nil
}

func (s *runStub) EnterParty(_ context.Context, player, actor, partyID string) (runhost.Receipt, error) {
	s.enters = append(s.enters, player+"/"+actor+"/"+partyID)
	if s.err != nil {
		return runhost.Receipt{}, s.err
	}
	return runhost.Receipt{Command: runhost.Command{PlayerID: player, ActorID: actor, RunID: "run", ID: "enroll", Action: "enroll"}, Version: 1}, nil
}

func (s *runStub) ReplayParty(context.Context, string, string, string) (*runhost.Receipt, error) {
	return nil, nil
}

func (s *runStub) ReplaySolo(_ context.Context, _ string, _ string, a runhost.Admission) (*runhost.Receipt, error) {
	s.replays = append(s.replays, a)
	return s.replay, nil
}

type runGatewayFixture struct {
	*gatewayFixture
	runs        *runStub
	facts       []playercontext.Activity
	activityErr error
}

func newRunGatewayFixture(t *testing.T) *runGatewayFixture {
	f := &runGatewayFixture{gatewayFixture: newGatewayFixture(t), runs: &runStub{t: t}}
	f.char.Level = 10
	f.runs.obs = &runhost.Observation{
		ActorRun: runhost.ActorRun{RunID: "run", Version: 3, Round: 2, LeaderID: "hero", Role: "participant"},
		Speed:    18,
		Actors:   []runhost.ObservedActor{{ID: "hero", Name: "Hero", TeamID: "allies", HP: 40, MaxHP: 50, Leader: true}, {ID: "foe", Name: "Slime", TeamID: "enemies", HP: 9, MaxHP: 9, NPC: true, Enemy: true}},
		Boxes:    []runhost.ObservedBox{{ID: "box-open", Name: "宝箱", OpenedBy: "hero", ItemName: "やくそう"}, {ID: "box-closed", Name: "宝箱"}},
		Choices: []runhost.OperationChoice{
			{Action: "attack", Name: "attack", Kind: runhost.OperationBattle, Submittable: true},
			{Action: "job-01-entry-0", Name: "slash", Kind: runhost.OperationBattle, MPCost: 3, Gated: true},
			{Action: "whisper", Name: "whisper", Kind: runhost.OperationWhisper},
			{Action: "exit", Name: "exit", Kind: runhost.OperationRoom, Submittable: true},
		},
	}
	f.facts = []playercontext.Activity{{Kind: "adventure", ID: "run", Revision: 3, Role: "participant", Phase: "active", Round: 2, Actions: []string{"run_operation", "run_exit"}}}
	return f
}

func (f *runGatewayFixture) router() http.Handler {
	pc := playercontext.NewService(f.gatewayFixture, f.gatewayFixture, timer.NewMemoryService(), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
		return f.facts, f.activityErr
	}))
	h, err := NewHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithNormalRuns(f.runs), WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture })
	if err != nil {
		f.t.Fatal(err)
	}
	return h.Router()
}

func (f *runGatewayFixture) post(router http.Handler, action, params string) (int, map[string]json.RawMessage) {
	return gatewayRequest(f.t, router, "hero", "session", "application/json", `{"action":"`+action+`","params":`+params+`}`, nil)
}

func decodeRunReceipt(t *testing.T, got map[string]json.RawMessage) RunReceiptResponse {
	t.Helper()
	var r RunReceiptResponse
	if err := json.Unmarshal(got["result"], &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// Solo start enrolls a floor-0 run through the run port; it resolves no
// combat and returns the run identity.
func TestRunGatewaySoloStartEnrollsFloorZero(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.facts = nil
	router := f.router()
	status, got := f.post(router, "adventure_start", `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k1"}`)
	if r := decodeRunReceipt(t, got); status != 200 || r.RunID != "run" || r.Version != 1 || r.Round != 0 || !slices.Equal(f.runs.enters, []string{"owner/hero/k1/solo-quest/stage-01/normal/18"}) {
		t.Fatalf("start: %d %s %v", status, got, f.runs.enters)
	} else if len(f.runs.replays) != 1 || !f.runs.replays[0].AllowSpectators || !f.runs.replays[0].AllowSpectatorsOmitted {
		t.Fatalf("omitted replay admission: %+v", f.runs.replays)
	}
	// 見学可 defaults to allowed; the solo room keeps its own password.
	f.runs.enters, f.runs.replays = nil, nil
	if status, got := f.post(router, "adventure_start", `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k4","allow_spectators":false,"password":"pw"}`); status != 200 || !slices.Equal(f.runs.enters, []string{"owner/hero/k4/solo-quest/stage-01/normal/18/visitors=false/pw"}) {
		t.Fatalf("closed solo start: %d %s %v", status, got, f.runs.enters)
	} else if len(f.runs.replays) != 1 || f.runs.replays[0].AllowSpectators || f.runs.replays[0].AllowSpectatorsOmitted {
		t.Fatalf("explicit false replay admission: %+v", f.runs.replays)
	}
	f.runs.enters, f.runs.replays = nil, nil
	if status, _ := f.post(router, "adventure_start", `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k5","allow_spectators":true}`); status != 200 || len(f.runs.replays) != 1 || !f.runs.replays[0].AllowSpectators || f.runs.replays[0].AllowSpectatorsOmitted {
		t.Fatalf("explicit true replay admission: status=%d replays=%+v", status, f.runs.replays)
	}
	f.runs.enters = nil
	for _, params := range []string{`{"stage_id":"stage-01","speed":18,"command_id":"k"}`, `{"name":null,"stage_id":"stage-01","speed":18,"command_id":"k"}`,
		`{"name":"solo-quest","stage_id":"stage-01","speed":18}`, `{"name":"solo-quest","stage_id":"stage-01","command_id":"k"}`, `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":null}`,
		`{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k","mode":"try"}`, `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k","character_id":"other"}`, `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":""}`} {
		f.runs.enters = nil
		if status, _ := f.post(router, "adventure_start", params); status != 400 || len(f.runs.enters) != 0 {
			t.Fatalf("%s: status=%d enters=%v", params, status, f.runs.enters)
		}
	}
	for err, want := range map[error]string{adventure.ErrInvalidQuestName: "ADVENTURE_INVALID_NAME", runhost.ErrBusy: "RUN_BUSY", adventure.ErrStageNotFound: "ADVENTURE_STAGE_NOT_FOUND", runhost.ErrCharacterExhausted: "ADVENTURE_EXHAUSTED"} {
		f.runs.err = err
		if status, got := f.post(router, "adventure_start", `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k2"}`); status < 400 || status >= 500 {
			t.Fatalf("%v: %d %s", err, status, got)
		} else {
			assertGatewayError(t, got, want)
		}
	}
	f.runs.err = errors.Join(runhost.ErrRecovery, runhost.ErrConflict)
	if status, got := f.post(router, "adventure_start", `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k3"}`); status != 500 {
		t.Fatalf("unknown commit presented as rejection: %d %s", status, got)
	} else {
		assertGatewayError(t, got, "EXECUTION_FAILED")
	}
}

// Round-0 invite is offered as run_invite only; run_operation neither offers
// nor accepts it (_skill.cgi:161-162).
func TestRunGatewayRoundZeroInviteHasItsOwnCommand(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.runs.obs.Round = 0
	f.runs.obs.Choices = append(f.runs.obs.Choices, runhost.OperationChoice{Action: "invite", Name: "さそう", Kind: runhost.OperationRoom, Submittable: true})
	f.facts[0].Round, f.facts[0].Actions = 0, append(f.facts[0].Actions, "run_invite")
	pc := playercontext.NewService(f.gatewayFixture, f.gatewayFixture, timer.NewMemoryService(), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
		return f.facts, nil
	}))
	log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
	h, err := NewHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithNormalRuns(f.runs), WithPlayerContext(pc),
		WithPlaceLog(log), WithPlaceMembers(&fakePlaceMembers{byPlace: map[placelog.Place][]placelog.Member{}}), WithCharacterNames(fakeCharacterNames{"Bob": "bob"}), func(h *Handler) { h.homes = f.gatewayFixture })
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()

	_, observation := navigationGET(t, router)
	offered := map[string]ContextAction{}
	for _, a := range observation.AvailableActions {
		offered[a.Action] = a
	}
	var schema struct {
		Properties map[string]struct{ Enum []string } `json:"properties"`
	}
	if err := json.Unmarshal(offered["run_operation"].ParamsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(schema.Properties["operation"].Enum, []string{"attack"}) || offered["run_invite"].ParamsTemplate["run_id"] != "run" {
		t.Fatalf("offered: %+v / %+v", schema.Properties["operation"], offered["run_invite"])
	}

	if status, _ := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"c1","operation":"invite","target_id":"Bob"}`); status != http.StatusBadRequest || len(f.runs.commands) != 0 {
		t.Fatalf("run_operation invite: %d %+v", status, f.runs.commands)
	}
	if status, got := f.post(router, "run_invite", `{"run_id":"run","recipient_name":"Bob"}`); status != 200 || len(log.byPlace[questLobbyPlace]) != 1 {
		t.Fatalf("run_invite: %d %s", status, got["error"])
	}
}

// The scene offers only submittable choices with the observed identity, and
// commands carry the typed selection to the run host unchanged.
func TestRunGatewayOperationSceneAndCommand(t *testing.T) {
	f := newRunGatewayFixture(t)
	router := f.router()
	status, observation := navigationGET(t, router)
	if status != 200 {
		t.Fatalf("GET: %d", status)
	}
	data := decodeSceneData[ActivitySceneData](t, observation)
	if data.Run == nil || observation.Scene.Title != "冒険" || data.Run.PvP != nil || data.Run.Version != 3 || len(data.Run.Operations) != 4 || data.Run.Boxes[1].ItemName != "" || data.Run.Boxes[0].ItemName != "やくそう" {
		t.Fatalf("run scene: %+v", data.Run)
	}
	var offered *ContextAction
	for i, a := range observation.AvailableActions {
		if a.Action == "run_operation" {
			offered = &observation.AvailableActions[i]
		}
	}
	if offered == nil || offered.ParamsTemplate["run_id"] != "run" || offered.ParamsTemplate["version"] != float64(3) {
		t.Fatalf("missing run_operation template: %+v", observation.AvailableActions)
	}
	var schema struct {
		Properties map[string]struct{ Enum []string } `json:"properties"`
	}
	if err := json.Unmarshal(offered.ParamsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(schema.Properties["operation"].Enum, []string{"attack"}) || !slices.Equal(schema.Properties["target_id"].Enum, []string{"hero", "foe", "box-closed"}) {
		t.Fatalf("offered inputs: %+v", schema.Properties)
	}
	if len(f.runs.commands) != 0 {
		t.Fatal("GET executed a command")
	}

	status, got := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"c1","operation":"attack","target_id":"foe","input":"7","second_operation":"defend","second_target_id":"hero","follow_up_operation":"slash","follow_up_target_id":"foe"}`)
	want := runhost.Command{PlayerID: "owner", ActorID: "hero", RunID: "run", ID: "c1", Version: 3, Action: "attack", TargetID: "foe", Input: "7", SecondAction: "defend", SecondTargetID: "hero", FollowUpAction: "slash", FollowUpTargetID: "foe"}
	if status != 200 || len(f.runs.commands) != 1 || f.runs.commands[0] != want || decodeRunReceipt(t, got).Version != 4 {
		t.Fatalf("operation: %d %s %+v", status, got, f.runs.commands)
	}
	for _, params := range []string{
		`{"run_id":"run","version":3,"command_id":"c2","operation":"exit"}`,
		`{"run_id":"run","version":3,"command_id":"c2","operation":"chest"}`,
		`{"run_id":"run","version":3,"command_id":"c2","operation":""}`,
		`{"run_id":"run","version":3,"command_id":"c2","operation":"attack","target_id":null}`,
		`{"run_id":"run","version":3,"command_id":"c2","operation":"attack","extra":1}`,
		`{"run_id":"run","version":"3","command_id":"c2","operation":"attack"}`,
		`{"run_id":"run","version":0,"command_id":"c2","operation":"attack"}`,
	} {
		if status, _ := f.post(router, "run_operation", params); status != 400 || len(f.runs.commands) != 1 {
			t.Fatalf("%s: status=%d commands=%d", params, status, len(f.runs.commands))
		}
	}
	for err, want := range map[error]string{runhost.ErrConflict: "RUN_CONFLICT", runhost.ErrCooldown: "RUN_COOLDOWN", runhost.ErrForbidden: "RUN_FORBIDDEN", runhost.ErrUnavailable: "RUN_OPERATION_UNAVAILABLE", runhost.ErrPasswordTooLong: "INVALID_ACTION_PARAMS"} {
		f.runs.err = err
		status, got := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"c3","operation":"attack"}`)
		if status < 400 || status >= 500 || string(got["context"]) == "null" {
			t.Fatalf("%v: %d %s", err, status, got)
		}
		assertGatewayError(t, got, want)
	}
}

func TestRunGatewayPvPScene(t *testing.T) {
	f := newRunGatewayFixture(t)
	router := f.router()
	for _, tc := range []struct {
		name   string
		result *pvp.MatchRoundResult
		notice string
	}{
		{name: "existing snapshot"},
		{name: "draw", result: &pvp.MatchRoundResult{Round: 1, Draw: true}, notice: "第 1 ラウンドの勝負の結果は 「引き分け！」"},
		{name: "no winner", result: &pvp.MatchRoundResult{Round: 2, Payout: &pvp.MatchPayout{}}, notice: "優勝パーティーがいないようです…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.runs.obs.Room = pvp.MatchObservation{Name: "arena", TargetWins: 3, Wins: map[string]int{pvp.ColorRed: 1}, LastResult: tc.result}
			status, observation := navigationGET(t, router)
			if status != http.StatusOK || observation.Scene.Title != "arena(3先勝) 2回戦目" {
				t.Fatalf("match title: %d %q", status, observation.Scene.Title)
			}
			run := decodeSceneData[ActivitySceneData](t, observation).Run
			if run == nil || run.Round != 2 || run.PvP == nil || run.PvP.RoomName != "arena" || run.PvP.TargetWins != 3 || run.PvP.Wins[pvp.ColorRed] != 1 || run.PvP.Notice != tc.notice {
				t.Fatalf("match observation: %+v", run)
			}
		})
	}
	if len(f.runs.commands) != 0 {
		t.Fatal("GET executed a command")
	}
}

func TestRunGatewayGvGScene(t *testing.T) {
	f := newRunGatewayFixture(t)
	router := f.router()
	guilds := map[string]gvg.MatchGuild{"#AA0000": {ID: "g1", Name: "Alpha"}, "#0000AA": {ID: "g2", Name: "Beta"}}
	for _, tc := range []struct {
		name   string
		wins   map[string]int
		result *gvg.MatchRoundResult
		notice string
	}{
		{name: "fresh match"},
		{name: "draw", result: &gvg.MatchRoundResult{Round: 1, Draw: true}, notice: "第 1 ラウンドの勝負の結果は 「引き分け！」"},
		{name: "counted", wins: map[string]int{"#AA0000": 1, "#0000AA": 1}, result: &gvg.MatchRoundResult{Round: 1, Winner: "#0000AA"}, notice: "Alpha 1勝 / Beta 1勝 / "},
		{name: "decided", wins: map[string]int{"#AA0000": 3}, result: &gvg.MatchRoundResult{Round: 1, Winner: "#AA0000", Champions: []string{"A", "B"}}, notice: "優勝はA,Bが所属する *+.Alphaギルド.+* です！"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.runs.obs.Room = gvg.MatchObservation{Name: "clanwar", TargetWins: 3, Wins: tc.wins, Guilds: guilds, LastResult: tc.result}
			status, observation := navigationGET(t, router)
			if status != http.StatusOK || observation.Scene.Title != "clanwar(3先勝) 2回戦目" {
				t.Fatalf("match title: %d %q", status, observation.Scene.Title)
			}
			run := decodeSceneData[ActivitySceneData](t, observation).Run
			if run == nil || run.PvP != nil || run.GvG == nil || run.GvG.RoomName != "clanwar" || run.GvG.TargetWins != 3 || run.GvG.Wins == nil || run.GvG.Notice != tc.notice {
				t.Fatalf("match observation: %+v", run)
			}
		})
	}
	if len(f.runs.commands) != 0 {
		t.Fatal("GET executed a command")
	}
}

// After personal exit the actor has no run activity; an identical retry still
// returns the stored receipt, while foreign or changed identities do not.
func TestRunGatewayExitReceiptReplay(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.runs.after = func() { f.facts = nil }
	router := f.router()
	exit := `{"run_id":"run","version":3,"command_id":"leave"}`
	status, got := f.post(router, "run_exit", exit)
	first := decodeRunReceipt(t, got)
	if status != 200 || first.Disposition != "exit" || f.runs.commands[0].Action != "exit" {
		t.Fatalf("exit: %d %s", status, got)
	}
	status, got = f.post(router, "run_exit", exit)
	if status != 200 || !reflect.DeepEqual(decodeRunReceipt(t, got), first) {
		t.Fatalf("receipt replay after exit: %d %s", status, got)
	}
	if status, got := f.post(router, "run_exit", `{"run_id":"run","version":3,"command_id":"other"}`); status != 409 {
		t.Fatalf("new command after exit: %d %s", status, got)
	} else {
		assertGatewayError(t, got, "ACTION_UNAVAILABLE")
	}
	if status, got := f.post(router, "run_exit", `{"run_id":"run","version":4,"command_id":"leave"}`); status != 409 {
		t.Fatalf("changed input replayed: %d %s", status, got)
	} else {
		assertGatewayError(t, got, "RUN_CONFLICT")
	}
	stored := f.runs.receipts["run/leave"]
	stored.Command.PlayerID = "intruder"
	f.runs.receipts["run/leave"] = stored
	if status, _ := f.post(router, "run_exit", exit); status != 409 {
		t.Fatalf("foreign receipt replayed: %d", status)
	}
}

func TestRunGatewayBlockedExitReceipt(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.runs.blocked = corebattle.StatusSleep
	router := f.router()
	exit := `{"run_id":"run","version":3,"command_id":"leave"}`
	status, got := f.post(router, "run_exit", exit)
	first := decodeRunReceipt(t, got)
	if status != http.StatusOK || first.BlockedByStatus != corebattle.StatusSleep || first.Disposition != "" {
		t.Fatalf("blocked exit: %d %s", status, got)
	}
	status, got = f.post(router, "run_exit", exit)
	if status != http.StatusOK || !reflect.DeepEqual(decodeRunReceipt(t, got), first) || len(f.runs.commands) != 1 {
		t.Fatalf("blocked exit replay: %d %s", status, got)
	}
}

// Recovery resumes a committed cleanup's pending penalty instead of issuing
// another cleanup; otherwise it requests the owner cleanup.
func TestRunGatewayRecover(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.facts[0].Actions = []string{"run_recover"}
	router := f.router()
	if status, got := f.post(router, "run_recover", `{"run_id":"run","version":3,"command_id":"r1"}`); status != 200 || f.runs.commands[0].Action != "cleanup" || f.runs.recovered != 0 {
		t.Fatalf("cleanup: %d %s", status, got)
	}
	f.runs.obs.Recipient.TimerPending = true
	if status, got := f.post(router, "run_recover", `{"run_id":"run","version":3,"command_id":"r2"}`); status != 200 || len(f.runs.commands) != 1 || f.runs.recovered != 1 {
		t.Fatalf("resume: %d %s", status, got)
	}
}

// Chest inspection offers only unopened boxes and sends the selected box.
func TestRunGatewayChest(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.runs.obs.Choices = append(f.runs.obs.Choices, runhost.OperationChoice{Action: "chest", Name: "chest", Kind: runhost.OperationRoom, Submittable: true})
	f.facts[0].Actions = append(f.facts[0].Actions, "run_chest")
	router := f.router()
	_, observation := navigationGET(t, router)
	var schema struct {
		Properties map[string]struct{ Enum []string } `json:"properties"`
	}
	for _, a := range observation.AvailableActions {
		if a.Action == "run_chest" {
			if err := json.Unmarshal(a.ParamsSchema, &schema); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !slices.Equal(schema.Properties["box_id"].Enum, []string{"box-closed"}) {
		t.Fatalf("offered boxes: %+v", schema.Properties)
	}
	status, got := f.post(router, "run_chest", `{"run_id":"run","version":3,"command_id":"open","box_id":"box-closed"}`)
	if status != 200 || len(f.runs.commands) != 1 || f.runs.commands[0].Action != "chest" || f.runs.commands[0].TargetID != "box-closed" {
		t.Fatalf("chest: %d %s %+v", status, got, f.runs.commands)
	}
}

func TestRunGatewayPartyStartAndTames(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.facts = []playercontext.Activity{{Kind: "party", ID: "p1", Role: "leader", Phase: "recruiting", Actions: []string{"party_start"}}}
	router := f.router()
	if status, got := f.post(router, "party_start", `{"party_id":"p1"}`); status != 200 || !slices.Equal(f.runs.enters, []string{"owner/hero/p1"}) || decodeRunReceipt(t, got).Version != 1 {
		t.Fatalf("party start: %d %s %v", status, got, f.runs.enters)
	}

	f = newRunGatewayFixture(t)
	f.runs.tames = []battle.MonsterTameResult{{MonsterID: "monster-002", MonsterName: "スライム", TamerName: "アレックス", Success: true}}
	status, got := f.post(f.router(), "run_operation", `{"run_id":"run","version":3,"command_id":"c1","operation":"attack"}`)
	if r := decodeRunReceipt(t, got); status != 200 || len(r.Tames) != 1 || r.Tames[0].Message == "" || r.Tames[0].MonsterID != "monster-002" {
		t.Fatalf("taming outcome lost: %d %s", status, got)
	}
}

func TestRunGatewayReceiptReplayWithUnavailableActivity(t *testing.T) {
	f := newRunGatewayFixture(t)
	router := f.router()
	body := `{"run_id":"run","version":3,"command_id":"op","operation":"attack","target_id":"foe"}`
	status, committed := f.post(router, "run_operation", body)
	if status != http.StatusOK || len(f.runs.commands) != 1 {
		t.Fatalf("commit: %d %s (commands=%d)", status, committed, len(f.runs.commands))
	}
	status, healthy := f.post(router, "run_operation", body)
	if status != http.StatusOK || string(healthy["result"]) != string(committed["result"]) || len(healthy["context"]) == 0 || string(healthy["context"]) == "null" || healthy["context_error"] != nil {
		t.Fatalf("healthy replay: %d %s", status, healthy)
	}

	f.activityErr = errors.New("activity store unavailable")
	status, replayed := f.post(router, "run_operation", body)
	if status != http.StatusOK || string(replayed["result"]) != string(committed["result"]) || string(replayed["context"]) != "null" {
		t.Fatalf("replay with unavailable activity: %d %s", status, replayed)
	}
	var detail ErrorDetail
	if err := json.Unmarshal(replayed["context_error"], &detail); err != nil || detail.Code != "CONTEXT_REFRESH_FAILED" {
		t.Fatalf("refresh error: %s (%v)", replayed["context_error"], err)
	}
	status, fresh := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"new","operation":"attack","target_id":"foe"}`)
	if status != http.StatusInternalServerError || fresh["result"] != nil || fresh["context"] != nil {
		t.Fatalf("fresh command with unavailable activity: %d %s", status, fresh)
	}
	assertGatewayError(t, fresh, "ACTION_PREFLIGHT_FAILED")
	if len(f.runs.commands) != 1 {
		t.Fatalf("executed %d commands, want one", len(f.runs.commands))
	}
}

func TestRunGatewayInRunReceiptReplayDuringActionWait(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.runs.obs.Choices = append(f.runs.obs.Choices, runhost.OperationChoice{Action: "chest", Name: "chest", Kind: runhost.OperationRoom, Submittable: true})
	f.facts[0].Actions = append(f.facts[0].Actions, "run_chest", "run_recover")
	timers := timer.NewMemoryService()
	pc := playercontext.NewService(
		f.gatewayFixture,
		f.gatewayFixture,
		timers,
		playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) { return f.facts, nil }),
		playercontext.WithActionWait(timers, playercontext.DefaultActionWait),
	)
	h, err := NewHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithNormalRuns(f.runs), WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture })
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()

	opBody := `{"run_id":"run","version":3,"command_id":"op-1","operation":"attack","target_id":"foe","input":"7","second_operation":"defend","second_target_id":"hero","follow_up_operation":"slash","follow_up_target_id":"foe"}`
	chestBody := `{"run_id":"run","version":3,"command_id":"chest-1","box_id":"box-closed"}`
	exitBody := `{"run_id":"run","version":3,"command_id":"exit-1"}`
	recoverBody := `{"run_id":"run","version":3,"command_id":"recover-1"}`

	cases := []struct {
		action, body string
		changed      []string
	}{
		{
			action: "run_operation",
			body:   opBody,
			changed: []string{
				`{"run_id":"run","version":4,"command_id":"op-1","operation":"attack","target_id":"foe","input":"7","second_operation":"defend","second_target_id":"hero","follow_up_operation":"slash","follow_up_target_id":"foe"}`,
				`{"run_id":"run","version":3,"command_id":"op-1","operation":"defend","target_id":"foe","input":"7","second_operation":"defend","second_target_id":"hero","follow_up_operation":"slash","follow_up_target_id":"foe"}`,
				`{"run_id":"run","version":3,"command_id":"op-1","operation":"attack","target_id":"hero","input":"7","second_operation":"defend","second_target_id":"hero","follow_up_operation":"slash","follow_up_target_id":"foe"}`,
				`{"run_id":"run","version":3,"command_id":"op-1","operation":"attack","target_id":"foe","input":"8","second_operation":"defend","second_target_id":"hero","follow_up_operation":"slash","follow_up_target_id":"foe"}`,
				`{"run_id":"run","version":3,"command_id":"op-1","operation":"attack","target_id":"foe","input":"7","second_operation":"attack","second_target_id":"hero","follow_up_operation":"slash","follow_up_target_id":"foe"}`,
				`{"run_id":"run","version":3,"command_id":"op-1","operation":"attack","target_id":"foe","input":"7","second_operation":"defend","second_target_id":"foe","follow_up_operation":"slash","follow_up_target_id":"foe"}`,
				`{"run_id":"run","version":3,"command_id":"op-1","operation":"attack","target_id":"foe","input":"7","second_operation":"defend","second_target_id":"hero","follow_up_operation":"attack","follow_up_target_id":"foe"}`,
				`{"run_id":"run","version":3,"command_id":"op-1","operation":"attack","target_id":"foe","input":"7","second_operation":"defend","second_target_id":"hero","follow_up_operation":"slash","follow_up_target_id":"hero"}`,
				`{"run_id":"run","version":3,"command_id":"exit-1","operation":"attack"}`,
			},
		},
		{
			action: "run_chest",
			body:   chestBody,
			changed: []string{
				`{"run_id":"run","version":4,"command_id":"chest-1","box_id":"box-closed"}`,
				`{"run_id":"run","version":3,"command_id":"chest-1","box_id":"box-other"}`,
			},
		},
		{
			action:  "run_exit",
			body:    exitBody,
			changed: []string{`{"run_id":"run","version":4,"command_id":"exit-1"}`, `{"run_id":"run","version":3,"command_id":"op-1"}`},
		},
		{
			action:  "run_recover",
			body:    recoverBody,
			changed: []string{`{"run_id":"run","version":4,"command_id":"recover-1"}`, `{"run_id":"run","version":3,"command_id":"exit-1"}`},
		},
	}

	wantReceipts := make(map[string]RunReceiptResponse, len(cases))
	for _, tc := range cases {
		status, got := f.post(router, tc.action, tc.body)
		if status != http.StatusOK {
			t.Fatalf("%s initial: %d %s", tc.action, status, got)
		}
		wantReceipts[tc.action] = decodeRunReceipt(t, got)
	}
	committedCommands := len(f.runs.commands)
	f.facts = nil
	if err := timers.SetLock(context.Background(), timer.CategoryActionWait, "hero", time.Minute); err != nil {
		t.Fatal(err)
	}

	for _, tc := range cases {
		status, got := f.post(router, tc.action, tc.body)
		if status != http.StatusOK || !reflect.DeepEqual(decodeRunReceipt(t, got), wantReceipts[tc.action]) {
			t.Fatalf("%s replay during wait: %d %s", tc.action, status, got)
		}
		for _, changed := range tc.changed {
			if status, got := f.post(router, tc.action, changed); status != http.StatusConflict {
				t.Fatalf("%s changed %s: %d %s", tc.action, changed, status, got)
			} else {
				assertGatewayError(t, got, "RUN_CONFLICT")
			}
		}
	}
	for _, tc := range []struct{ action, fresh string }{
		{"run_operation", `{"run_id":"run","version":3,"command_id":"fresh-op","operation":"attack"}`},
		{"run_chest", `{"run_id":"run","version":3,"command_id":"fresh-chest","box_id":"box-closed"}`},
		{"run_exit", `{"run_id":"run","version":3,"command_id":"fresh-exit"}`},
		{"run_recover", `{"run_id":"run","version":3,"command_id":"fresh-recover"}`},
	} {
		if status, got := f.post(router, tc.action, tc.fresh); status != http.StatusConflict {
			t.Fatalf("%s fresh during wait: %d %s", tc.action, status, got)
		} else {
			assertGatewayError(t, got, "ACTION_WAIT")
		}
	}
	if len(f.runs.commands) != committedCommands {
		t.Fatalf("replay/rejected requests executed %d commands", len(f.runs.commands)-committedCommands)
	}

	// Resending a committed run_recover resumes penalty projection and fails closed when projection fails.
	recoveredBefore := f.runs.recovered
	if status, got := f.post(router, "run_recover", recoverBody); status != http.StatusOK || !reflect.DeepEqual(decodeRunReceipt(t, got), wantReceipts["run_recover"]) {
		t.Fatalf("run_recover replay: %d %s", status, got)
	}
	if f.runs.recovered != recoveredBefore+1 {
		t.Fatalf("run_recover replay did not resume penalty recovery: %d -> %d", recoveredBefore, f.runs.recovered)
	}
	f.runs.err = errors.New("valkey unavailable")
	if status, got := f.post(router, "run_recover", recoverBody); status != http.StatusInternalServerError {
		t.Fatalf("run_recover replay must fail when RecoverTimeout fails: %d %s", status, got)
	}
	f.runs.err = nil

	// Foreign receipt cannot be recovered during action wait.
	stored := f.runs.receipts["run/exit-1"]
	stored.Command.PlayerID = "intruder"
	f.runs.receipts["run/exit-1"] = stored
	if status, got := f.post(router, "run_exit", exitBody); status != http.StatusConflict {
		t.Fatalf("foreign receipt during wait: %d %s", status, got)
	} else {
		assertGatewayError(t, got, "ACTION_WAIT")
	}
}

func TestRunGatewayExitDeliveryNotice(t *testing.T) {
	for _, tc := range []struct {
		name       string
		delivery   *runhost.DeliveryOutcome
		blocked    string
		wantNotice string
	}{
		{"paid", &runhost.DeliveryOutcome{ItemName: "癒しの湧き水", Paid: true}, "", "酒場から癒しの湧き水が届きました！"},
		{"unpaid", &runhost.DeliveryOutcome{ItemName: "完熟トマトジュース", Paid: false}, "", "酒場から完熟トマトジュースが届きましたが、お金が足りませんでした"},
		{"no order", nil, "", ""},
		{"blocked exit", &runhost.DeliveryOutcome{ItemName: "癒しの湧き水", Paid: true}, corebattle.StatusSleep, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRunGatewayFixture(t)
			f.runs.delivery = tc.delivery
			f.runs.blocked = tc.blocked
			f.runs.after = func() {
				if tc.blocked == "" {
					f.facts = nil
				}
			}
			router := f.router()
			exit := `{"run_id":"run","version":3,"command_id":"leave-delivery"}`
			status, got := f.post(router, "run_exit", exit)
			if status != http.StatusOK {
				t.Fatalf("run_exit status=%d body=%s", status, got)
			}
			first := decodeRunReceipt(t, got)
			if first.DeliveryNotice != tc.wantNotice {
				t.Fatalf("delivery_notice = %q, want %q", first.DeliveryNotice, tc.wantNotice)
			}
			var resultObj map[string]any
			if err := json.Unmarshal(got["result"], &resultObj); err != nil {
				t.Fatal(err)
			}
			if _, has := resultObj["delivery_notice"]; has != (tc.wantNotice != "") {
				t.Fatalf("delivery_notice key presence=%v, want %v (%v)", has, tc.wantNotice != "", resultObj)
			}
			status, replayed := f.post(router, "run_exit", exit)
			if status != http.StatusOK || !reflect.DeepEqual(decodeRunReceipt(t, replayed), first) || len(f.runs.commands) != 1 {
				t.Fatalf("replay status=%d receipt=%+v commands=%d", status, replayed, len(f.runs.commands))
			}
		})
	}
}
