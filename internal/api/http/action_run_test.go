package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/challenge"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// runStub records run port calls and keeps receipts like the run host:
// a stored identity replays only for identical input.
type runStub struct {
	rooms        []runhost.QuestRoom
	modes        []string // unlocked besides normal
	roomsErr     error
	t            *testing.T
	obs          *runhost.Observation
	obsQueue     []*runhost.Observation
	observeCalls int
	receiptCalls int
	observeErr   error
	receipts     map[string]runhost.Receipt
	commands     []runhost.Command
	enters       []string
	replays      []runhost.Admission
	replay       *runhost.Receipt
	err          error
	recovered    int
	tames        []battle.MonsterTameResult
	box          *runhost.TreasureBox
	blocked      string
	delivery     *runhost.DeliveryOutcome
	kick         *runhost.KickNotice
	skipReplay   bool
	after        func()
	onEnroll     func()
	announcement *runhost.SoloAnnouncement
	speeches     []runhost.Speech
	invites      []runhost.Invite
}

func (s *runStub) RecordInvite(_ context.Context, inv runhost.Invite) error {
	s.invites = append(s.invites, inv)
	return nil
}

func (s *runStub) Speak(_ context.Context, speech runhost.Speech) error {
	if s.err != nil {
		return s.err
	}
	s.speeches = append(s.speeches, speech)
	return nil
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
	r := runhost.Receipt{Command: cmd, Version: cmd.Version + 1, Round: 1, Disposition: "", Box: s.box, MonsterTames: s.tames, BlockedByStatus: s.blocked}
	if cmd.Action == "exit" && s.blocked == "" {
		r.Disposition = "exit"
		r.Delivery = s.delivery
	}
	if cmd.Action == "kick" {
		r.Kick = s.kick
	}
	s.receipts[cmd.RunID+"/"+cmd.ID] = r
	if s.after != nil {
		s.after()
	}
	return r, nil
}

func (s *runStub) GetRunReceipt(_ context.Context, cmd runhost.Command) (*runhost.Receipt, error) {
	s.receiptCalls++
	if s.skipReplay {
		return nil, nil
	}
	r, ok := s.receipts[cmd.RunID+"/"+cmd.ID]
	if !ok {
		return nil, nil
	}
	if r.Command.PlayerID != cmd.PlayerID || r.Command.ActorID != cmd.ActorID {
		return nil, runhost.ErrForbidden
	}
	if r.Command != cmd {
		return nil, runhost.ErrConflict
	}
	return &r, nil
}

func (s *runStub) ObserveRun(_ context.Context, player, actor string) (*runhost.Observation, error) {
	if player != "owner" || actor != "hero" {
		return nil, runhost.ErrForbidden
	}
	s.observeCalls++
	if s.observeErr != nil {
		return nil, s.observeErr
	}
	if len(s.obsQueue) > 0 {
		obs := s.obsQueue[0]
		s.obsQueue = s.obsQueue[1:]
		return obs, nil
	}
	return s.obs, nil
}

func (s *runStub) CrawlModes(context.Context, string) ([]string, error) {
	return append([]string{adventure.CrawlModeNormal}, s.modes...), nil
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
	if s.onEnroll != nil {
		s.onEnroll()
	}
	return runhost.Receipt{Command: runhost.Command{PlayerID: player, ActorID: actor, RunID: "run", ID: "enroll", Action: "enroll"}, Version: 1, SoloAnnouncement: s.announcement}, nil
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
	runs          *runStub
	facts         []playercontext.Activity
	activityErr   error
	activityCalls int
}

func newRunGatewayFixture(t *testing.T) *runGatewayFixture {
	f := &runGatewayFixture{gatewayFixture: newGatewayFixture(t), runs: &runStub{t: t}}
	f.char.Level = 10
	f.runs.obs = &runhost.Observation{
		ActorRun: runhost.ActorRun{RunID: "run", Version: 3, Round: 2, LeaderID: "hero", Role: "member"},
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
	f.facts = []playercontext.Activity{{Kind: "adventure", ID: "run", Revision: 3, Role: "member", Phase: "active", Round: 2, Actions: []string{"run_operation", "run_exit"}}}
	return f
}

func (f *runGatewayFixture) router(opts ...Option) http.Handler {
	pc := contexttest.NewService(f.gatewayFixture, timertest.NewMemoryService(), StandingIn("quest"), WithTestSleepStatus(f.gatewayFixture), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
		f.activityCalls++
		return f.facts, f.activityErr
	}))
	opts = append([]Option{WithNormalRuns(f.runs), WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture }}, opts...)
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{}, opts...)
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
	if r := decodeRunReceipt(t, got); status != 200 || r.RunID != "run" || r.Version != 1 || r.Round != 0 || !slices.Equal(f.runs.enters, []string{"owner/hero/k1/solo-quest/stage-01//18"}) {
		t.Fatalf("start: %d %s %v", status, got, f.runs.enters)
	} else if len(f.runs.replays) != 1 || !f.runs.replays[0].AllowSpectators {
		t.Fatalf("omitted replay admission: %+v", f.runs.replays)
	}
	// 見学可 defaults to allowed; the solo room keeps its own password.
	f.runs.enters, f.runs.replays = nil, nil
	if status, got := f.post(router, "adventure_start", `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k4","allow_spectators":false,"password":"pw"}`); status != 200 || !slices.Equal(f.runs.enters, []string{"owner/hero/k4/solo-quest/stage-01//18/visitors=false/pw"}) {
		t.Fatalf("closed solo start: %d %s %v", status, got, f.runs.enters)
	} else if len(f.runs.replays) != 1 || f.runs.replays[0].AllowSpectators {
		t.Fatalf("explicit false replay admission: %+v", f.runs.replays)
	}
	f.runs.enters, f.runs.replays = nil, nil
	if status, _ := f.post(router, "adventure_start", `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k5","allow_spectators":true}`); status != 200 || len(f.runs.replays) != 1 || !f.runs.replays[0].AllowSpectators {
		t.Fatalf("explicit true replay admission: status=%d replays=%+v", status, f.runs.replays)
	}
	f.runs.enters, f.runs.replays = nil, nil
	if status, got := f.post(router, "adventure_start", `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k6","mode":"try"}`); status != 200 || !slices.Equal(f.runs.enters, []string{"owner/hero/k6/solo-quest/stage-01/try/18"}) || len(f.runs.replays) != 1 || f.runs.replays[0].Mode != "try" {
		t.Fatalf("chosen mode: %d %s %v %+v", status, got, f.runs.enters, f.runs.replays)
	}
	f.runs.enters = nil
	for _, params := range []string{`{"stage_id":"stage-01","speed":18,"command_id":"k"}`, `{"name":null,"stage_id":"stage-01","speed":18,"command_id":"k"}`,
		`{"name":"solo-quest","stage_id":"stage-01","speed":18}`, `{"name":"solo-quest","stage_id":"stage-01","command_id":"k"}`, `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":null}`,
		`{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k","character_id":"other"}`, `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":""}`} {
		f.runs.enters = nil
		if status, _ := f.post(router, "adventure_start", params); status != 400 || len(f.runs.enters) != 0 {
			t.Fatalf("%s: status=%d enters=%v", params, status, f.runs.enters)
		}
	}
	for err, want := range map[error]string{adventure.ErrInvalidQuestName: "ADVENTURE_INVALID_NAME", runhost.ErrBusy: "RUN_BUSY", adventure.ErrStageNotFound: "ADVENTURE_STAGE_NOT_FOUND", adventure.ErrCrawlModeLocked: "ADVENTURE_MODE_LOCKED", runhost.ErrCharacterExhausted: "ADVENTURE_EXHAUSTED"} {
		f.runs.err = err
		if status, got := f.post(router, "adventure_start", `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k2"}`); status < 400 || status >= 500 {
			t.Fatalf("%v: %d %s", err, status, got)
		} else {
			assertGatewayError(t, got, want)
		}
	}
	f.runs.err = fmt.Errorf("%w: easy", adventure.ErrInvalidCrawlMode)
	if status, got := f.post(router, "adventure_start", `{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":"k2","mode":"easy"}`); status != 400 {
		t.Fatalf("unknown mode: %d %s", status, got)
	} else {
		assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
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
	pc := contexttest.NewService(f.gatewayFixture, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
		return f.facts, nil
	}))
	log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithNormalRuns(f.runs), WithPlayerContext(pc),
		WithPlaceLog(log), WithPlaceMembers(&fakePlaceMembers{byPlace: map[placelog.Place][]placelog.Member{}}), WithSpeechNames(fakeCharacterNames{"Bob": "bob"}), func(h *Handler) { h.homes = f.gatewayFixture })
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
	if status, got := f.post(router, "run_invite", `{"run_id":"run","recipient_name":"Bob"}`); status != 200 || len(log.byPlace[placelog.QuestLobbyPlace]) != 1 {
		t.Fatalf("run_invite: %d %s", status, got["error"])
	}
}

// The scene offers only submittable choices with the observed identity, and
// commands carry the typed selection to the run host unchanged.
func TestRunSceneMarksWhatItsPaceHolds(t *testing.T) {
	for name, tc := range map[string]struct {
		ahead time.Duration
		waits bool
	}{"before the interval has passed": {time.Second, true}, "once it has passed": {0, false}} {
		t.Run(name, func(t *testing.T) {
			f := newRunGatewayFixture(t)
			f.runs.obs.ReadyAt = f.runs.obs.Now.Add(tc.ahead)
			status, observation := navigationGET(t, f.router())
			if status != 200 {
				t.Fatalf("GET: %d", status)
			}
			seen := 0
			for _, a := range observation.AvailableActions {
				if slices.Contains(pacedByRun, a.Action) {
					seen++
				}
				if want := tc.waits && slices.Contains(pacedByRun, a.Action); a.Waits != want {
					t.Errorf("%s waits: %v, want %v", a.Action, a.Waits, want)
				}
			}
			if seen < 2 {
				t.Fatalf("too few paced commands offered: %+v", observation.AvailableActions)
			}
		})
	}
}

func TestRunGatewayOperationSceneAndCommand(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.runs.obs.Actors = append(f.runs.obs.Actors, runhost.ObservedActor{ID: "fallen-opponent", Name: "Fallen opponent", TeamID: "enemy", MaxHP: 1000})
	router := f.router()
	status, observation := navigationGET(t, router)
	if status != 200 {
		t.Fatalf("GET: %d", status)
	}
	data := decodeSceneData[ActivitySceneData](t, observation)
	if data.Run == nil || observation.Scene.Title != "冒険" || data.Run.PvP != nil || data.Run.Version != 3 || len(data.Run.Operations) != 4 || data.Run.Boxes[1].ItemName != "" || data.Run.Boxes[0].ItemName != "やくそう" {
		t.Fatalf("run scene: %+v", data.Run)
	}
	if slices.ContainsFunc(data.Run.Actors, func(a RunActorView) bool { return a.ID == "fallen-opponent" }) {
		t.Fatalf("fallen opponent appeared in the roster: %+v", data.Run.Actors)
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
	if !slices.Equal(schema.Properties["operation"].Enum, []string{"attack"}) {
		t.Fatalf("offered inputs: %+v", schema.Properties)
	}
	if !slices.Equal(schema.Properties["target_id"].Enum, []string{"hero", "foe", "fallen-opponent", "box-closed"}) {
		t.Fatalf("target_id: %+v", schema.Properties["target_id"])
	}
	if len(f.runs.commands) != 0 {
		t.Fatal("GET executed a command")
	}

	status, got := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"c1","operation":"attack","target_id":"foe","input":"7","second_operation":"defend","second_target_id":"hero","follow_up_operation":"slash","follow_up_target_id":"fallen-opponent"}`)
	want := runhost.Command{PlayerID: "owner", ActorID: "hero", RunID: "run", ID: "c1", Version: 3, Action: "attack", TargetID: "foe", Input: "7", SecondAction: "defend", SecondTargetID: "hero", FollowUpAction: "slash", FollowUpTargetID: "fallen-opponent"}
	if status != 200 || len(f.runs.commands) != 1 || f.runs.commands[0] != want || decodeRunReceipt(t, got).Version != 4 {
		t.Fatalf("operation: %d %s %+v", status, got, f.runs.commands)
	}
	for _, params := range []string{
		`{"run_id":"run","version":3,"command_id":"c2","operation":"exit"}`,
		`{"run_id":"run","version":3,"command_id":"c2","operation":"chest"}`,
		`{"run_id":"run","version":3,"command_id":"c2","operation":"comment"}`,
		`{"run_id":"run","version":3,"command_id":"c2","operation":"whisper"}`,
		`{"run_id":"run","version":3,"command_id":"c2","operation":"screenshot"}`,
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

// offeredOperation decodes the offered run_operation's inputs and conditions.
func offeredOperation(t *testing.T, observed PlayerContextResponse) (map[string]map[string]any, []any) {
	t.Helper()
	var schema struct {
		Properties map[string]map[string]any
		AllOf      []any
	}
	for _, a := range observed.AvailableActions {
		if a.Action == "run_operation" {
			if err := json.Unmarshal(a.ParamsSchema, &schema); err != nil {
				t.Fatal(err)
			}
		}
	}
	return schema.Properties, schema.AllOf
}

// A second operation and a follow-up are offered only while the state takes them.
func TestRunGatewayOffersExtraOperationsByState(t *testing.T) {
	for _, tc := range []struct {
		name             string
		second, followUp bool
	}{{name: "ordinary turn"}, {name: "additional submission", second: true}, {name: "darkness field", followUp: true}, {name: "both", second: true, followUp: true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRunGatewayFixture(t)
			f.runs.obs.SecondOperation = tc.second
			f.runs.obs.Choices = append(f.runs.obs.Choices,
				runhost.OperationChoice{Action: "advance", Name: "すすむ", Kind: runhost.OperationRoom, Submittable: true},
				runhost.OperationChoice{Action: "dark", Name: "あんこく", Kind: runhost.OperationBattle, Submittable: true, FollowUp: tc.followUp})
			_, observed := navigationGET(t, f.router())
			properties, conditions := offeredOperation(t, observed)
			for _, field := range []string{"second_operation", "second_target_id"} {
				if (properties[field] != nil) != tc.second {
					t.Errorf("%s offered: %+v", field, properties[field])
				}
			}
			for _, field := range []string{"follow_up_operation", "follow_up_target_id"} {
				if (properties[field] != nil) != tc.followUp {
					t.Errorf("%s offered: %+v", field, properties[field])
				}
			}
			if tc.second && !reflect.DeepEqual(properties["second_operation"]["enum"], []any{"attack", "dark"}) {
				t.Errorf("second operations: %+v", properties["second_operation"])
			}
			var want []any
			if tc.followUp {
				want = append(want, map[string]any{
					"if":   map[string]any{"properties": map[string]any{"operation": map[string]any{"enum": []any{"dark"}}}},
					"else": map[string]any{"properties": map[string]any{"follow_up_operation": false, "follow_up_target_id": false}},
				})
			}
			if tc.second { // すすむ is no battle operation
				want = append(want, map[string]any{
					"if":   map[string]any{"properties": map[string]any{"operation": map[string]any{"enum": []any{"attack", "dark"}}}},
					"else": map[string]any{"properties": map[string]any{"second_operation": false, "second_target_id": false}},
				})
			}
			if !reflect.DeepEqual(conditions, want) {
				t.Errorf("conditions: %+v", conditions)
			}
		})
	}
}

// Without a battle operation there is nothing a second one could follow.
func TestRunGatewayOffersNoSecondOperationOutsideBattle(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.runs.obs.SecondOperation = true
	f.runs.obs.Choices = []runhost.OperationChoice{{Action: "advance", Name: "すすむ", Kind: runhost.OperationRoom, Submittable: true}}
	_, observed := navigationGET(t, f.router())
	properties, conditions := offeredOperation(t, observed)
	if properties["operation"] == nil || properties["second_operation"] != nil || properties["second_target_id"] != nil || conditions != nil {
		t.Fatalf("inputs: %+v %+v", properties, conditions)
	}
}

// The scene carries what the original battle screen states beside HP and MP.
func TestRunGatewayBattleHeader(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.char.SP, f.char.OldJobID, f.char.OldSP = 12, "job-03", 7
	f.runs.obs.Mode = "hard"
	f.runs.obs.Field = runhost.ObservedField{ID: "burn", Turns: 3, AntiTurns: 2}
	f.runs.obs.Actors[0].Header = runhost.ObservedHeader{CMP: 4, MaxCMP: 9, Attack: 1, Defense: 2, Agility: 3, CMPTurns: new(5), GemIDs: []string{"unknown-gem"}}
	f.runs.obs.Actors[1].ObservedState = runhost.ObservedState{Status: corebattle.StatusSleep, Temporary: corebattle.TemporaryDefense, Extended: corebattle.ExtendedFrenzy, ExtendedTurns: 4}
	_, observed := navigationGET(t, f.router())
	run := decodeSceneData[ActivitySceneData](t, observed).Run
	if run.Mode != "hard" || run.Field == nil || *run.Field != (RunFieldView{ID: "burn", Turns: 3, AntiTurns: 2}) {
		t.Fatalf("room facts: %+v", run.RunRoomFacts)
	}
	want := &RunVitalityView{HP: 40, MaxHP: 50, CMP: 4, MaxCMP: 9, Attack: 1, Defense: 2, Agility: 3, CMPTurns: new(5), Gems: []string{"unknown-gem"}}
	if !reflect.DeepEqual(run.SelfVitality, want) {
		t.Fatalf("own header: %+v", run.SelfVitality)
	}
	if foe := run.Actors[1]; foe.Status != "sleep" || foe.Temporary != "defense" || foe.Extended != corebattle.ExtendedFrenzy || foe.ExtendedTurns != 4 || foe.Tension != 0 {
		t.Fatalf("foe state: %+v", foe)
	}
	if c := observed.Character; c.SP != 12 || c.OldJobID != "job-03" || c.OldSP != 7 {
		t.Fatalf("job SP: %+v", c)
	}
}

// Every state, effect and field the server can send has a browser label with
// the room log's wording.
func TestBrowserNamesEveryBattleState(t *testing.T) {
	raw, err := os.ReadFile("../../../web/src/locales/ja.json")
	if err != nil {
		t.Fatal(err)
	}
	var labels map[string]string
	if err := json.Unmarshal(raw, &labels); err != nil {
		t.Fatal(err)
	}
	for prefix, names := range map[string]map[string]string{"status.": runStatusLabels, "effect.": runEffectLabels, "battle_field.": runFieldNames} {
		for id, name := range names {
			if labels[prefix+id] != name {
				t.Errorf("%s%s = %q, want %q", prefix, id, labels[prefix+id], name)
			}
		}
	}
}

// A stored tool is the target, and only the selected one's own values are its input.
func TestRunGatewayStoredTools(t *testing.T) {
	const skill = "job-50-entry-7"
	enum := func(values ...any) map[string]any { return map[string]any{"enum": append([]any{}, values...)} }
	tested := func(target any) map[string]any {
		return map[string]any{"operation": enum(skill), "target_id": target}
	}
	noTarget := map[string]any{"if": map[string]any{"properties": tested(false)}, "then": map[string]any{"properties": map[string]any{"input": false}}}
	whenTool := func(id string, input any) any {
		return map[string]any{
			"if":   map[string]any{"properties": tested(enum(id)), "required": []any{"target_id"}},
			"then": map[string]any{"properties": map[string]any{"input": input}},
		}
	}
	for _, tc := range []struct {
		name  string
		tools []runhost.StoredToolChoice
		want  []RunStoredTool
		own   []any
		input []any
	}{
		{"available", []runhost.StoredToolChoice{{ID: "item-001", Inputs: []runhost.InputChoice{{Value: "hero", Name: "Hero"}}}, {ID: "item-150", Inputs: []runhost.InputChoice{{Value: "1"}}}, {ID: "item-066"}},
			[]RunStoredTool{
				{ItemID: "item-001", Name: itemName("item-001"), Inputs: []RunInputChoice{{Value: "hero", Name: "Hero"}}},
				{ItemID: "item-150", Name: itemName("item-150"), Inputs: []RunInputChoice{{Value: "1", Name: "1階"}}},
				{ItemID: "item-066", Name: itemName("item-066")},
			}, []any{"item-001", "item-150", "item-066"},
			[]any{whenTool("item-001", enum("hero")), whenTool("item-150", enum("1")), whenTool("item-066", false)}},
		{"all used", []runhost.StoredToolChoice{}, []RunStoredTool{}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRunGatewayFixture(t)
			f.runs.obs.Choices = append(f.runs.obs.Choices, runhost.OperationChoice{
				Action: skill, Name: "アイテムアラカルト", Kind: runhost.OperationBattle, Submittable: true, StoredTools: tc.tools,
			})
			router := f.router()
			_, observed := navigationGET(t, router)
			ops := decodeSceneData[ActivitySceneData](t, observed).Run.Operations
			i := slices.IndexFunc(ops, func(o RunOperationView) bool { return o.Operation == skill })
			if i < 0 || !reflect.DeepEqual(ops[i].StoredTools, tc.want) {
				t.Fatalf("operations: %+v", ops)
			}
			properties, conditions := offeredOperation(t, observed)
			ordinary := []any{"hero", "foe", "box-closed"}
			is := map[string]any{"properties": map[string]any{"operation": enum(skill)}}
			want := append(slices.Clone(tc.input), noTarget,
				map[string]any{"if": is, "then": map[string]any{"properties": map[string]any{"target_id": enum(tc.own...)}}},
				map[string]any{"if": is, "else": map[string]any{"properties": map[string]any{"target_id": enum(ordinary...)}}},
				map[string]any{"if": is, "else": map[string]any{"properties": map[string]any{"input": map[string]any{"x-source": "player"}}}})
			if !reflect.DeepEqual(conditions, want) || !reflect.DeepEqual(properties["target_id"]["enum"], slices.Concat(ordinary, tc.own)) {
				t.Fatalf("target schema: %+v %+v", properties["target_id"], conditions)
			}
			if len(tc.own) == 0 {
				return
			}
			status, got := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"herb","operation":"job-50-entry-7","target_id":"item-001","input":"hero"}`)
			if status != 200 || len(f.runs.commands) != 1 || f.runs.commands[0].TargetID != "item-001" || f.runs.commands[0].Input != "hero" {
				t.Fatalf("stored tool: %d %s %+v", status, got, f.runs.commands)
			}
		})
	}
}

// Two operations may take the same stored book; the target lists it once.
func TestRunGatewayListsSharedStoredToolOnce(t *testing.T) {
	f := newRunGatewayFixture(t)
	for _, id := range []string{"job-86-entry-0", "job-86-entry-3"} {
		f.runs.obs.Choices = append(f.runs.obs.Choices, runhost.OperationChoice{
			Action: id, Name: id, Kind: runhost.OperationBattle, Submittable: true, StoredTools: []runhost.StoredToolChoice{{ID: "item-170"}},
		})
	}
	_, observed := navigationGET(t, f.router())
	properties, _ := offeredOperation(t, observed)
	if want := []any{"hero", "foe", "box-closed", "item-170"}; !reflect.DeepEqual(properties["target_id"]["enum"], want) {
		t.Fatalf("targets: %+v", properties["target_id"])
	}
}

// An operation with a typed target leaves target_id unenumerated so the player
// can type an item name, while keeping other operations limited to actors and unopened boxes.
func TestRunGatewayOffersTypedTargetForTreasureSense(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.runs.obs.Choices = append(f.runs.obs.Choices, runhost.OperationChoice{
		Action: "job-78-entry-1", Name: "トレハンのかん", Kind: runhost.OperationBattle, Submittable: true, TypedTarget: true,
	})
	router := f.router()
	_, observed := navigationGET(t, router)
	properties, conditions := offeredOperation(t, observed)
	if properties["target_id"] == nil || properties["target_id"]["enum"] != nil {
		t.Fatalf("typed target_id should not have top-level enum: %+v", properties["target_id"])
	}
	want := []any{
		map[string]any{
			"if":   map[string]any{"properties": map[string]any{"operation": map[string]any{"enum": []any{"job-78-entry-1"}}}},
			"else": map[string]any{"properties": map[string]any{"target_id": map[string]any{"enum": []any{"hero", "foe", "box-closed"}}}},
		},
	}
	if !reflect.DeepEqual(conditions, want) {
		t.Fatalf("conditions: %+v want %+v", conditions, want)
	}
	status, got := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"sense","operation":"job-78-entry-1","target_id":"薬草"}`)
	if status != 200 || len(f.runs.commands) != 1 || f.runs.commands[0].Action != "job-78-entry-1" || f.runs.commands[0].TargetID != "薬草" {
		t.Fatalf("typed target submission: %d %s %+v", status, got, f.runs.commands)
	}
}

// A held tool takes a listed value and no target, a skill that also takes a
// participant keeps its target, and any other operation the player's own words.
func TestRunGatewayLimitsInputsPerOperation(t *testing.T) {
	recipients := []runhost.InputChoice{{Value: "hero", Name: "Hero"}, {Value: "foe", Name: "Slime"}}
	for _, tc := range []struct {
		name   string
		choice runhost.OperationChoice
		want   map[string]any
	}{
		{"destinations", runhost.OperationChoice{Inputs: []runhost.InputChoice{{Value: "stage-23", Name: "雪原"}}, NoTarget: true}, map[string]any{"input": map[string]any{"enum": []any{"stage-23"}}, "target_id": false}},
		{"nothing to ask", runhost.OperationChoice{NoTarget: true}, map[string]any{"input": false, "target_id": false}},
		{"two participants", runhost.OperationChoice{Inputs: recipients}, map[string]any{"input": map[string]any{"enum": []any{"hero", "foe"}}}},
		{"own words", runhost.OperationChoice{}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRunGatewayFixture(t)
			tc.choice.Action, tc.choice.Name, tc.choice.Kind, tc.choice.Submittable = "chosen", "えらぶ", runhost.OperationBattle, true
			f.runs.obs.Choices = append(f.runs.obs.Choices, tc.choice)
			_, observed := navigationGET(t, f.router())
			properties, conditions := offeredOperation(t, observed)
			if properties["input"] == nil || properties["input"]["enum"] != nil {
				t.Fatalf("typed input: %+v", properties["input"])
			}
			var want []any
			if tc.want != nil {
				is := map[string]any{"properties": map[string]any{"operation": map[string]any{"enum": []any{"chosen"}}}}
				want = []any{
					map[string]any{"if": is, "then": map[string]any{"properties": tc.want}},
					map[string]any{"if": is, "else": map[string]any{"properties": map[string]any{"input": map[string]any{"x-source": "player"}}}},
				}
			}
			if !reflect.DeepEqual(conditions, want) {
				t.Fatalf("conditions: %+v", conditions)
			}
		})
	}
}

func TestRunGatewayJobRecallRejection(t *testing.T) {
	f := newRunGatewayFixture(t)
	router := f.router()
	for _, tc := range []struct {
		selection *runhost.JobRecallSelectionError
		want      string
	}{
		{&runhost.JobRecallSelectionError{HasHistory: true, RecordedJobs: []string{"戦士", "騎士"}}, "Choose a recorded job to recall.\n戦士 / 騎士"},
		{&runhost.JobRecallSelectionError{ActorName: "Hero"}, "Hero has no recorded jobs to recall."},
	} {
		if !tc.selection.HasHistory {
			f.runs.obs.Round, f.runs.obs.Boxes = 0, nil
			f.runs.obs.Choices = []runhost.OperationChoice{{Action: "tool", Name: "どうぐ", Kind: runhost.OperationBattle, Submittable: true}}
		}
		f.runs.err = tc.selection
		status, response := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"recall","operation":"tool"}`)
		var detail ErrorDetail
		if err := json.Unmarshal(response["error"], &detail); err != nil {
			t.Fatal(err)
		}
		if status != 422 || detail.Code != "RUN_JOB_RECALL_UNAVAILABLE" || detail.Message != tc.want {
			t.Fatalf("rejection: %d, %+v", status, detail)
		}
	}
}

func TestRunSceneMasksHPAndKeepsTheOwnersHeader(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.runs.obs.Actors = []runhost.ObservedActor{
		{ID: "hero", Name: "Hero", TeamID: "allies", HP: 1000, MaxHP: 1530, MP: 0, MaxMP: 35},
		{ID: "ally", Name: "Ally", TeamID: "allies", MaxHP: 999},
		{ID: "helper", Name: "Helper", TeamID: "allies", MaxHP: 999, NPC: true},
		{ID: "foe", Name: "Foe", TeamID: "enemies", HP: 999, MaxHP: 1000, MP: 17, MaxMP: 55},
		{ID: "boosted", Name: "Boosted", TeamID: "enemies", HP: 1000, MaxHP: 999},
	}
	router := f.router()
	_, observed := navigationGET(t, router)
	run := decodeSceneData[map[string]json.RawMessage](t, observed)["run"]
	var payload struct {
		Actors []map[string]any `json:"actors"`
		Self   map[string]any   `json:"self_vitality"`
	}
	if err := json.Unmarshal(run, &payload); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		id        string
		hp, maxHP any
		percent   float64
	}{
		{"hero", nil, nil, 65},
		{"ally", float64(0), float64(999), 0},
		{"foe", float64(999), nil, 99},
		{"boosted", nil, float64(999), 100},
	}
	if len(payload.Actors) != len(want) {
		t.Fatalf("actors: %v", payload.Actors)
	}
	for i, w := range want {
		a := payload.Actors[i]
		_, hasHP := a["hp"]
		_, hasMaxHP := a["max_hp"]
		_, hasMP := a["mp"]
		_, hasMaxMP := a["max_mp"]
		if a["id"] != w.id || a["hp"] != w.hp || a["max_hp"] != w.maxHP || a["hp_percent"] != w.percent ||
			hasHP != (w.hp != nil) || hasMaxHP != (w.maxHP != nil) || hasMP || hasMaxMP {
			t.Fatalf("actor %d: %v", i, a)
		}
	}
	if payload.Self["hp"] != float64(1000) || payload.Self["max_hp"] != float64(1530) || payload.Self["mp"] != float64(0) || payload.Self["max_mp"] != float64(35) {
		t.Fatalf("self_vitality: %v", payload.Self)
	}
}

func TestRunGatewayMatchScenes(t *testing.T) {
	f := newRunGatewayFixture(t)
	router := f.router()
	for _, tc := range []struct {
		room  any
		title string
		wins  []MatchWins
	}{
		{pvp.MatchObservation{Name: "arena", TargetWins: 3, Wins: map[string]int{pvp.ColorRed: 1}}, "arena(3先勝) 2回戦目", []MatchWins{{pvp.ColorRed, pvp.TeamColorName(pvp.ColorRed), 1}}},
		{gvg.MatchObservation{Name: "clanwar", TargetWins: 3}, "clanwar(3先勝) 2回戦目", []MatchWins{}},
		{gvg.MatchObservation{Name: "clanwar", TargetWins: 3, Wins: map[string]int{"#222222": 1, "#111111": 2}, Guilds: map[string]gvg.MatchGuild{"#111111": {Name: "Alpha"}, "#222222": {Name: "Beta"}}},
			"clanwar(3先勝) 2回戦目", []MatchWins{{"#111111", "Alpha", 2}, {"#222222", "Beta", 1}}},
	} {
		f.runs.obs.Room = tc.room
		status, observation := navigationGET(t, router)
		if status != http.StatusOK || observation.Scene.Title != tc.title {
			t.Fatalf("match title: %d %q", status, observation.Scene.Title)
		}
		run := decodeSceneData[ActivitySceneData](t, observation).Run
		match, other := run.PvP, run.GvG
		if _, ok := tc.room.(gvg.MatchObservation); ok {
			match, other = run.GvG, run.PvP
		}
		if match == nil || other != nil || match.TargetWins != 3 || !reflect.DeepEqual(match.Wins, tc.wins) {
			t.Fatalf("match observation: %+v", run)
		}
	}
	if len(f.runs.commands) != 0 {
		t.Fatal("GET executed a command")
	}
}

// The run scene renders the room log's facts in the legacy wording as place_log.
func TestRunGatewayRoomLog(t *testing.T) {
	f := newRunGatewayFixture(t)
	router := f.router()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	actor := func(op runhost.LoggedOperation) runhost.LogRow {
		return runhost.LogRow{Entry: placelog.Entry{OccurredAt: at, SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "hero", Name: "Hero", Color: "#123456"}, Operation: &op}
	}
	npc := func(row runhost.LogRow) runhost.LogRow {
		row.OccurredAt, row.SpeakerKind = at, placelog.SpeakerNPC
		return row
	}
	foe := &runhost.LoggedName{Name: "スライムA", NPC: true}
	for _, tc := range []struct {
		row        runhost.LogRow
		name, text string
	}{
		{actor(runhost.LoggedOperation{First: runhost.LoggedStep{Name: "こうげき", Target: foe}}), "Hero", "＠こうげき>@スライムA"},
		{actor(runhost.LoggedOperation{First: runhost.LoggedStep{Name: "にげる"}}), "Hero", "＠にげる"},
		{actor(runhost.LoggedOperation{First: runhost.LoggedStep{Name: "どうぐ", Input: &runhost.LoggedName{Name: "ほのお"}}}), "Hero", "＠どうぐ>ほのお"},
		{actor(runhost.LoggedOperation{First: runhost.LoggedStep{Name: "やみ"}, FollowUp: &runhost.LoggedStep{Name: "こうげき", Target: foe}, Second: &runhost.LoggedStep{Name: "ぼうぎょ", Target: &runhost.LoggedName{Name: "Hero"}, Input: &runhost.LoggedName{Name: "7"}}}), "Hero", "＠やみ>＠こうげき @スライムA ＠ぼうぎょ>Hero 7"},
		{npc(runhost.LogRow{Entry: placelog.Entry{Name: "スライムA"}}), "@スライムA", ""},
		{npc(runhost.LogRow{Entry: placelog.Entry{Name: "＠", Text: "冒険隊のリーダーはMageに引き継がれました。"}}), "＠", "冒険隊のリーダーはMageに引き継がれました。"},
		{func() runhost.LogRow {
			row := actor(runhost.LoggedOperation{First: runhost.LoggedStep{Name: "こうげき", Target: foe}})
			row.Narration = []runhost.LoggedNarration{{Kind: corebattle.NarrateCritical}, {Kind: corebattle.NarrateDamage, Target: foe, Amount: 30}, {Kind: corebattle.NarrateDefeated, Target: foe}}
			return row
		}(), "Hero", "＠こうげき>@スライムA 渾身の一撃！@スライムAに30のダメージ！@スライムAを撃破した！"},
		{npc(runhost.LogRow{Entry: placelog.Entry{Name: "スライムA"}, Operation: &runhost.LoggedOperation{First: runhost.LoggedStep{Name: "こうげき"}}, Narration: []runhost.LoggedNarration{{Kind: corebattle.NarrateMiss, Target: &runhost.LoggedName{Name: "Hero"}}}}), "@スライムA", "＠こうげき Heroは攻撃をかわした！"},
		{func() runhost.LogRow {
			row := actor(runhost.LoggedOperation{First: runhost.LoggedStep{Name: "きた"}})
			row.WallBump = "＞＜"
			return row
		}(), "Hero", "＠きた Heroは壁に突き当たった！＞＜"},
		{func() runhost.LogRow {
			row := actor(runhost.LoggedOperation{First: runhost.LoggedStep{Name: "きっく", Target: &runhost.LoggedName{Name: "Mage"}}})
			row.Kicked = "Mage"
			return row
		}(), "Hero", "＠きっく>Mage Mageを部屋から外しました。"},
		{npc(runhost.LogRow{Treasure: &runhost.TreasureResult{Opener: "Hero"}}), "＠", "宝箱を開けたが、中は空だった。"},
		{npc(runhost.LogRow{Treasure: &runhost.TreasureResult{Opener: "Hero", Item: "やくそう", DeliveredTo: "inventory"}}), "＠", "宝箱からやくそうが見つかった！やくそうを手元に収めた。"},
		{npc(runhost.LogRow{Treasure: &runhost.TreasureResult{Opener: "Hero", Item: "やくそう", DeliveredTo: "inventory", Registered: []string{"旅人の服", "やくそう"}}}), "＠", "宝箱からやくそうが見つかった！やくそうを手元に収めた。\nアイテム図鑑に旅人の服、やくそうが加わりました。"},
		{npc(runhost.LogRow{Treasure: &runhost.TreasureResult{Opener: "Hero", Item: "こんぼう", DeliveredTo: "depot"}}), "＠", "宝箱からこんぼうが見つかった！こんぼうは預かり所へ送られた。"},
		{npc(runhost.LogRow{Treasure: &runhost.TreasureResult{Opener: "Hero", Item: "こんぼう", DeliveredTo: "lost"}}), "＠", "宝箱からこんぼうが見つかった！しかし、Heroの預かり所に空きがなく、Heroはこんぼうを受け取れなかった。"},
		{npc(runhost.LogRow{Leader: &runhost.LeaderChange{Room: "冒険", Leader: "Mage"}}), "＠", "冒険のリーダーはMageに引き継がれました。"},
		{npc(runhost.LogRow{Round: &runhost.RoundResult{Round: 1, Draw: true, Started: 2}}), "＠", "第1ラウンドは引き分けに終わった！\n第 2 ラウンド試合開始！"},
		{npc(runhost.LogRow{Round: &runhost.RoundResult{Round: 1, Tally: []runhost.TeamWins{{Team: "レッド", Wins: 1}, {Team: "ブルー", Wins: 2}}, Started: 2}}), "＠", "レッド 1勝 / ブルー 2勝 / 第 2 ラウンド試合開始！"},
		{npc(runhost.LogRow{Round: &runhost.RoundResult{Round: 3, Payout: &runhost.Payout{Share: 50}}}), "＠", "今回は優勝パーティーが決まらなかった…"},
		{npc(runhost.LogRow{Round: &runhost.RoundResult{Round: 3, Payout: &runhost.Payout{Names: []string{"A", "B"}, Share: 50}}}), "＠", "優勝したA、Bへ賞金50 Gが贈られた！賞金は預かり所に届いている。"},
		{npc(runhost.LogRow{Round: &runhost.RoundResult{Round: 3, Champions: &runhost.Champions{Names: []string{"A", "B"}, Guild: "Alpha"}}}), "＠", "A、Bの所属する「Alphaギルド」が優勝を果たした！"},
	} {
		f.runs.obs.Log = []runhost.LogRow{tc.row}
		status, observation := navigationGET(t, router)
		if status != http.StatusOK || len(observation.Scene.PlaceLog) != 1 {
			t.Fatalf("%s: %d %+v", tc.text, status, observation.Scene.PlaceLog)
		}
		got := observation.Scene.PlaceLog[0]
		color := "#123456"
		if tc.row.SpeakerKind == placelog.SpeakerNPC {
			color = npcColor
		}
		if got.Name != tc.name || got.Text != tc.text || got.Color != color || got.SpeakerKind != string(tc.row.SpeakerKind) || got.Private || !got.OccurredAt.Equal(at) {
			t.Fatalf("row = %+v, want %s %q", got, tc.name, tc.text)
		}
	}
	f.runs.obs.Log = []runhost.LogRow{{Entry: placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "hero", Name: "Hero", RecipientCharacterID: "mage"}}}
	if _, observation := navigationGET(t, router); len(observation.Scene.PlaceLog) != 1 || !observation.Scene.PlaceLog[0].Private {
		t.Fatalf("private row: %+v", observation.Scene.PlaceLog)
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
	f.runs.box = &runhost.TreasureBox{
		ID:           "box-closed",
		Name:         "金の宝箱A",
		OpenedBy:     "hero",
		ItemID:       "item-001",
		ItemName:     "薬草",
		DeliveredTo:  "depot",
		Fixed:        true,
		AllowanceKey: "宝",
	}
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
	if r := decodeRunReceipt(t, got); status != 200 || len(f.runs.commands) != 1 || f.runs.commands[0].Action != "chest" || f.runs.commands[0].TargetID != "box-closed" || r.Box == nil || r.Box.DeliveredTo != "depot" {
		t.Fatalf("chest: %d %s %+v", status, got, f.runs.commands)
	}
}

func (s *runStub) ListQuestRooms(context.Context) ([]runhost.QuestRoom, error) {
	return s.rooms, s.roomsErr
}

type challengeRunStub struct {
	ChallengeService
	runs *runStub
}

func (s challengeRunStub) ListQuestRooms(ctx context.Context) ([]runhost.QuestRoom, error) {
	return s.runs.ListQuestRooms(ctx)
}

func (s challengeRunStub) Enroll(ctx context.Context, player, key string, a runhost.Admission) (runhost.Receipt, error) {
	return s.runs.Enroll(ctx, player, key, a)
}

func (s challengeRunStub) ReplaySolo(ctx context.Context, player, key string, a runhost.Admission) (*runhost.Receipt, error) {
	return s.runs.ReplaySolo(ctx, player, key, a)
}

func (s challengeRunStub) EnterParty(ctx context.Context, player, actor, partyID string) (runhost.Receipt, error) {
	return s.runs.EnterParty(ctx, player, actor, partyID)
}

func (s challengeRunStub) ReplayParty(ctx context.Context, player, actor, partyID string) (*runhost.Receipt, error) {
	return s.runs.ReplayParty(ctx, player, actor, partyID)
}

func TestRunGatewayStartCommands(t *testing.T) {
	t.Run("challenge_start", func(t *testing.T) {
		f := newRunGatewayFixture(t)
		f.facts = nil
		store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "quest"}}
		pc := contexttest.NewService(f.gatewayFixture, timertest.NewMemoryService(),
			testNavigation(store, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "quest", Parent: "town"}))
		h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
			WithPlayerContext(pc), WithChallenge(challengeRunStub{ChallengeService: questTierStub{}, runs: f.runs}), WithQuestStages(questStageStub{}))
		if err != nil {
			t.Fatal(err)
		}
		status, got := f.post(h.Router(), "challenge_start", `{"name":"solo-challenge","stage_id":"0","speed":18,"command_id":"ch1"}`)
		if r := decodeRunReceipt(t, got); status != 200 || r.RunID != "run" || !slices.Equal(f.runs.enters, []string{"owner/hero/ch1/solo-challenge/0//18"}) {
			t.Fatalf("challenge_start: %d %s %v", status, got, f.runs.enters)
		}
	})

	for _, tc := range []struct {
		name, kind, action, body, want string
	}{
		{"challenge_party_start", "party", "challenge_party_start", `{"party_id":"p1"}`, "owner/hero/p1"},
		{"pvp_start", "pvp", "pvp_start", `{"room_id":"r1"}`, "owner/hero/r1"},
		{"gvg_start", "gvg", "gvg_start", `{"room_id":"g1"}`, "owner/hero/g1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRunGatewayFixture(t)
			f.facts = []playercontext.Activity{{Kind: tc.kind, ID: tc.want[len("owner/hero/"):], Role: "leader", Phase: "recruiting", Actions: []string{tc.action}}}
			pc := contexttest.NewService(f.gatewayFixture, timertest.NewMemoryService(), StandingIn("town"),
				playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) { return f.facts, nil }))
			h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
				WithPlayerContext(pc), WithChallenge(challengeRunStub{ChallengeService: questTierStub{}, runs: f.runs}), WithPvPRuns(f.runs), WithGvGRuns(f.runs))
			if err != nil {
				t.Fatal(err)
			}
			status, got := f.post(h.Router(), tc.action, tc.body)
			if r := decodeRunReceipt(t, got); status != 200 || r.RunID != "run" || !slices.Equal(f.runs.enters, []string{tc.want}) {
				t.Fatalf("%s: %d %s %v", tc.action, status, got, f.runs.enters)
			}
		})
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
	timers := timertest.NewMemoryService()
	pc := contexttest.NewService(
		f.gatewayFixture,
		timers, StandingIn("town"),
		playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) { return f.facts, nil }),
		playercontext.WithActionWait(timers, playercontext.DefaultActionWait),
	)
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithNormalRuns(f.runs), WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture })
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
		{"paid", &runhost.DeliveryOutcome{ItemName: "癒しの湧き水", Paid: true}, "", "酒場から注文の癒しの湧き水が到着しました。"},
		{"unpaid", &runhost.DeliveryOutcome{ItemName: "完熟トマトジュース", Paid: false}, "", "酒場から完熟トマトジュースが到着しましたが、所持金が足りず受け取れませんでした。"},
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

func TestRunGatewaySharesSingleObservationPerContextResponse(t *testing.T) {
	newSharedRouter := func(t *testing.T) (*runGatewayFixture, http.Handler) {
		t.Helper()
		f := newRunGatewayFixture(t)
		pc := contexttest.NewService(f.gatewayFixture, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithRunObserver(f.runs.ObserveRun))
		h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithNormalRuns(f.runs), WithRunHosts(f.runs), WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture })
		if err != nil {
			t.Fatal(err)
		}
		return f, h.Router()
	}
	actionMap := func(actions []ContextAction) map[string]ContextAction {
		out := make(map[string]ContextAction, len(actions))
		for _, a := range actions {
			out[a.Action] = a
		}
		return out
	}
	enumOf := func(t *testing.T, action ContextAction, prop string) []string {
		t.Helper()
		var schema struct {
			Properties map[string]struct{ Enum []string } `json:"properties"`
		}
		if err := json.Unmarshal(action.ParamsSchema, &schema); err != nil {
			t.Fatal(err)
		}
		return schema.Properties[prop].Enum
	}

	for _, tc := range []struct {
		name      string
		first     *runhost.Observation
		second    *runhost.Observation
		wantTitle string
		wantOps   []string
		wantBoxes []string
		wantTgt   []string
	}{
		{
			name: "adventure",
			first: &runhost.Observation{
				ActorRun: runhost.ActorRun{RunID: "run", Version: 3, Round: 2, LeaderID: "hero", Role: "member"},
				Actors:   []runhost.ObservedActor{{ID: "hero", Name: "Hero"}, {ID: "foe-1", Name: "Slime", Enemy: true}},
				Boxes:    []runhost.ObservedBox{{ID: "box-1", Name: "宝箱"}},
				Choices: []runhost.OperationChoice{
					{Action: "attack", Name: "attack", Kind: runhost.OperationBattle, Submittable: true},
					{Action: "chest", Name: "chest", Kind: runhost.OperationRoom, Submittable: true},
					{Action: "exit", Name: "exit", Kind: runhost.OperationRoom, Submittable: true},
				},
			},
			second: &runhost.Observation{
				ActorRun: runhost.ActorRun{RunID: "run", Version: 9, Round: 9, LeaderID: "hero", Role: "member"},
				Actors:   []runhost.ObservedActor{{ID: "hero", Name: "Hero"}, {ID: "foe-2", Name: "Dragon", Enemy: true}},
				Boxes:    []runhost.ObservedBox{{ID: "box-2", Name: "宝箱"}},
				Choices:  []runhost.OperationChoice{{Action: "defend", Name: "defend", Kind: runhost.OperationBattle, Submittable: true}},
			},
			wantTitle: "冒険",
			wantOps:   []string{"attack"},
			wantBoxes: []string{"box-1"},
			wantTgt:   []string{"hero", "foe-1", "box-1"},
		},
		{
			name: "challenge",
			first: &runhost.Observation{
				ActorRun: runhost.ActorRun{RunID: "run", Version: 4, Round: 2, LeaderID: "hero", Role: "member"},
				Room:     challenge.StageObservation{StageName: "初級試練"},
				Actors:   []runhost.ObservedActor{{ID: "hero", Name: "Hero"}, {ID: "chal-1", Name: "Golem", Enemy: true}},
				Choices: []runhost.OperationChoice{
					{Action: "advance", Name: "すすむ", Kind: runhost.OperationRoom, Submittable: true},
					{Action: "exit", Name: "exit", Kind: runhost.OperationRoom, Submittable: true},
				},
			},
			second: &runhost.Observation{
				ActorRun: runhost.ActorRun{RunID: "run", Version: 5, Round: 3, LeaderID: "hero", Role: "member"},
				Room:     challenge.StageObservation{StageName: "上級試練"},
				Choices:  []runhost.OperationChoice{{Action: "attack", Name: "attack", Kind: runhost.OperationBattle, Submittable: true}},
			},
			wantTitle: "初級試練 Lv.2",
			wantOps:   []string{"advance"},
			wantTgt:   []string{"hero", "chal-1"},
		},
		{
			name: "pvp",
			first: &runhost.Observation{
				ActorRun: runhost.ActorRun{RunID: "run", Version: 6, Round: 2, LeaderID: "hero", Role: "leader"},
				Room:     pvp.MatchObservation{Name: "arena", TargetWins: 3, Wins: map[string]int{pvp.ColorRed: 1}},
				Actors:   []runhost.ObservedActor{{ID: "hero", Name: "Hero"}, {ID: "rival", Name: "Rival"}},
				Choices: []runhost.OperationChoice{
					{Action: "start", Name: "かいし", Kind: runhost.OperationRoom, Submittable: true},
					{Action: "exit", Name: "exit", Kind: runhost.OperationRoom, Submittable: true},
				},
			},
			second: &runhost.Observation{
				ActorRun: runhost.ActorRun{RunID: "run", Version: 7, Round: 3, LeaderID: "hero", Role: "leader"},
				Room:     pvp.MatchObservation{Name: "changed", TargetWins: 5, Wins: map[string]int{}},
				Choices:  []runhost.OperationChoice{{Action: "attack", Name: "attack", Kind: runhost.OperationBattle, Submittable: true}},
			},
			wantTitle: "arena(3先勝) 2回戦目",
			wantOps:   []string{"start"},
			wantTgt:   []string{"hero", "rival"},
		},
	} {
		t.Run("GET/"+tc.name, func(t *testing.T) {
			f, router := newSharedRouter(t)
			f.runs.obsQueue = []*runhost.Observation{tc.first, tc.second}
			status, obs := navigationGET(t, router)
			if status != http.StatusOK || f.runs.observeCalls != 1 || len(f.runs.obsQueue) != 1 {
				t.Fatalf("GET %s: status=%d calls=%d remaining=%d", tc.name, status, f.runs.observeCalls, len(f.runs.obsQueue))
			}
			run := decodeSceneData[ActivitySceneData](t, obs).Run
			if obs.Scene.Title != tc.wantTitle || run == nil || run.Version != tc.first.Version || run.Round != tc.first.Round {
				t.Fatalf("GET %s scene mismatch: title=%q run=%+v", tc.name, obs.Scene.Title, run)
			}
			offered := actionMap(obs.AvailableActions)
			if offered["run_operation"].ParamsTemplate["version"] != float64(tc.first.Version) || offered["run_exit"].ParamsTemplate["version"] != float64(tc.first.Version) {
				t.Fatalf("GET %s template version mismatch: %+v", tc.name, offered)
			}
			if !slices.Equal(enumOf(t, offered["run_operation"], "operation"), tc.wantOps) || !slices.Equal(enumOf(t, offered["run_operation"], "target_id"), tc.wantTgt) {
				t.Fatalf("GET %s operation enums mismatch", tc.name)
			}
			if len(tc.wantBoxes) > 0 {
				if offered["run_chest"].ParamsTemplate["version"] != float64(tc.first.Version) || !slices.Equal(enumOf(t, offered["run_chest"], "box_id"), tc.wantBoxes) {
					t.Fatalf("GET %s chest mismatch", tc.name)
				}
			}
		})
	}

	t.Run("post-command refresh", func(t *testing.T) {
		f, router := newSharedRouter(t)
		preflight := &runhost.Observation{
			ActorRun: runhost.ActorRun{RunID: "run", Version: 3, Round: 2, LeaderID: "hero", Role: "member"},
			Room:     challenge.StageObservation{StageName: "初級試練"},
			Choices: []runhost.OperationChoice{
				{Action: "attack", Name: "attack", Kind: runhost.OperationBattle, Submittable: true},
				{Action: "exit", Name: "exit", Kind: runhost.OperationRoom, Submittable: true},
			},
		}
		refresh := &runhost.Observation{
			ActorRun: runhost.ActorRun{RunID: "run", Version: 4, Round: 3, LeaderID: "hero", Role: "member"},
			Room:     challenge.StageObservation{StageName: "中級試練"},
			Boxes:    []runhost.ObservedBox{{ID: "box-new", Name: "宝箱"}},
			Choices: []runhost.OperationChoice{
				{Action: "chest", Name: "chest", Kind: runhost.OperationRoom, Submittable: true},
				{Action: "exit", Name: "exit", Kind: runhost.OperationRoom, Submittable: true},
			},
		}
		decoy := &runhost.Observation{
			ActorRun: runhost.ActorRun{RunID: "run", Version: 5, Round: 4, LeaderID: "hero", Role: "member"},
			Room:     challenge.StageObservation{StageName: "上級試練"},
			Choices:  []runhost.OperationChoice{{Action: "attack", Name: "attack", Kind: runhost.OperationBattle, Submittable: true}},
		}
		f.runs.obsQueue = []*runhost.Observation{preflight, refresh, decoy}

		status, got := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"op-refresh","operation":"attack"}`)
		if status != http.StatusOK || f.runs.observeCalls != 2 || len(f.runs.obsQueue) != 1 {
			t.Fatalf("refresh: status=%d calls=%d remaining=%d body=%s", status, f.runs.observeCalls, len(f.runs.obsQueue), got)
		}
		var ctxResp PlayerContextResponse
		if err := json.Unmarshal(got["context"], &ctxResp); err != nil {
			t.Fatal(err)
		}
		run := decodeSceneData[ActivitySceneData](t, ctxResp).Run
		if ctxResp.Scene.Title != "中級試練 Lv.3" || run == nil || run.Version != 4 {
			t.Fatalf("refreshed scene mismatch: title=%q run=%+v", ctxResp.Scene.Title, run)
		}
		offered := actionMap(ctxResp.AvailableActions)
		if _, hasOp := offered["run_operation"]; hasOp {
			t.Fatalf("refreshed actions included stale run_operation: %+v", offered)
		}
		if offered["run_chest"].ParamsTemplate["version"] != float64(4) || offered["run_exit"].ParamsTemplate["version"] != float64(4) || !slices.Equal(enumOf(t, offered["run_chest"], "box_id"), []string{"box-new"}) {
			t.Fatalf("refreshed templates/enums mismatch: %+v", offered)
		}
	})

	t.Run("post-command rejection refresh", func(t *testing.T) {
		f, router := newSharedRouter(t)
		f.runs.err = runhost.ErrConflict
		f.runs.obsQueue = []*runhost.Observation{
			{
				ActorRun: runhost.ActorRun{RunID: "run", Version: 3, Round: 2, LeaderID: "hero", Role: "member"},
				Choices:  []runhost.OperationChoice{{Action: "attack", Name: "attack", Kind: runhost.OperationBattle, Submittable: true}},
			},
			{
				ActorRun: runhost.ActorRun{RunID: "run", Version: 4, Round: 3, LeaderID: "hero", Role: "member"},
				Room:     challenge.StageObservation{StageName: "中級試練"},
				Choices:  []runhost.OperationChoice{{Action: "exit", Name: "exit", Kind: runhost.OperationRoom, Submittable: true}},
			},
			{
				ActorRun: runhost.ActorRun{RunID: "run", Version: 5, Round: 4, LeaderID: "hero", Role: "member"},
				Room:     challenge.StageObservation{StageName: "上級試練"},
			},
		}
		status, got := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"op-reject","operation":"attack"}`)
		if status != http.StatusConflict || f.runs.observeCalls != 2 || len(f.runs.obsQueue) != 1 {
			t.Fatalf("rejection refresh: status=%d calls=%d remaining=%d body=%s", status, f.runs.observeCalls, len(f.runs.obsQueue), got)
		}
		assertGatewayError(t, got, "RUN_CONFLICT")
		var ctxResp PlayerContextResponse
		if err := json.Unmarshal(got["context"], &ctxResp); err != nil {
			t.Fatal(err)
		}
		if ctxResp.Scene.Title != "中級試練 Lv.3" || decodeSceneData[ActivitySceneData](t, ctxResp).Run.Version != 4 {
			t.Fatalf("rejection refresh context mismatch: %+v", ctxResp)
		}
	})

	t.Run("observation failure", func(t *testing.T) {
		f, router := newSharedRouter(t)
		f.runs.observeErr = errors.New("run store unavailable")
		if status, _ := navigationGET(t, router); status != http.StatusInternalServerError || f.runs.observeCalls != 1 {
			t.Fatalf("GET failure: status=%d calls=%d", status, f.runs.observeCalls)
		}

		f2, router2 := newSharedRouter(t)
		f2.runs.after = func() { f2.runs.observeErr = errors.New("refresh observation failed") }
		status, got := f2.post(router2, "run_operation", `{"run_id":"run","version":3,"command_id":"op-err","operation":"attack"}`)
		if status != http.StatusOK || string(got["context"]) != "null" || f2.runs.observeCalls != 2 {
			t.Fatalf("refresh failure: status=%d calls=%d body=%s", status, f2.runs.observeCalls, got)
		}
		var detail ErrorDetail
		if err := json.Unmarshal(got["context_error"], &detail); err != nil || detail.Code != "CONTEXT_REFRESH_FAILED" {
			t.Fatalf("refresh error detail: %s (%v)", got["context_error"], err)
		}
	})
}

func TestRunReceiptReportsReplayCopy(t *testing.T) {
	cases := []struct {
		receipt runhost.Receipt
		want    string
	}{
		{receipt: runhost.Receipt{}, want: ""},
		{receipt: runhost.Receipt{Disposition: "exit"}, want: ""},
		{receipt: runhost.Receipt{Disposition: "exit", ReplayPending: true}, want: ""},
		{receipt: runhost.Receipt{ReplayCopy: "copy"}, want: "saved"},
		{receipt: runhost.Receipt{ReplayCopy: "copy", ReplayPending: true}, want: "pending"},
	}
	for _, tc := range cases {
		if got := toRunReceipt(tc.receipt).Replay; got != tc.want {
			t.Fatalf("%+v replay = %q, want %q", tc.receipt, got, tc.want)
		}
	}
}

// The leader's round-0 ＠きっく goes through run_operation (_skill.cgi:796–837);
// the run host notifies the target.
func TestRunGatewayRoundZeroKick(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.runs.obs.Round = 0
	f.runs.obs.Actors = []runhost.ObservedActor{{ID: "hero", Name: "Hero", Leader: true}, {ID: "mage", Name: "Mage"}}
	f.runs.obs.Choices = []runhost.OperationChoice{{Action: "kick", Name: "きっく", Kind: runhost.OperationRoom, Submittable: true}}
	f.runs.kick = &runhost.KickNotice{Room: "冒険", Leader: "Hero", TargetID: "mage"}
	log := &fakePlaceLog{}
	router := f.router(WithPlaceLog(log))

	if status, _ := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"k0","operation":"kick"}`); status != 400 || len(f.runs.commands) != 0 {
		t.Fatalf("missing target: status=%d commands=%d", status, len(f.runs.commands))
	}
	kick := `{"run_id":"run","version":3,"command_id":"k1","operation":"kick","target_id":"mage"}`
	status, got := f.post(router, "run_operation", kick)
	want := runhost.Command{PlayerID: "owner", ActorID: "hero", RunID: "run", ID: "k1", Version: 3, Action: "kick", TargetID: "mage"}
	if status != 200 || len(f.runs.commands) != 1 || f.runs.commands[0] != want {
		t.Fatalf("kick: %d %s %+v", status, got, f.runs.commands)
	}
	if status, _ := f.post(router, "run_operation", kick); status != 200 {
		t.Fatalf("retry: status=%d", status)
	}
	f.runs.skipReplay = true
	status, overlap := f.post(router, "run_operation", kick)
	f.runs.skipReplay = false
	if status != 200 || string(overlap["result"]) != string(got["result"]) || len(f.runs.commands) != 2 || len(log.rows) != 0 {
		t.Fatalf("overlapping command replay: status=%d commands=%d rows=%+v result=%s", status, len(f.runs.commands), log.rows, overlap["result"])
	}

	f.runs.err = runhost.ErrKickSelf
	status, got = f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"k2","operation":"kick","target_id":"hero"}`)
	if status != 422 || !strings.Contains(string(got["error"]), "You cannot remove yourself from the room.") {
		t.Fatalf("self: %d %s", status, got["error"])
	}
	assertGatewayError(t, got, "RUN_CANNOT_KICK_SELF")
}

func assertNoGatewayContext(t *testing.T, got map[string]json.RawMessage) {
	t.Helper()
	if _, ok := got["context"]; ok {
		t.Fatalf("expected no context in parameter-validation response, got %s", got)
	}
}

func TestRunGatewaySoloStartCommandIDValidation(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.facts = nil
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "quest"}}
	timers := timertest.NewMemoryService()
	pc := contexttest.NewService(f.gatewayFixture, timers,
		testNavigation(store, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "quest", Parent: "town"}),
		playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
			f.activityCalls++
			return f.facts, f.activityErr
		}),
	)
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
		WithPlayerContext(pc),
		WithNormalRuns(f.runs),
		WithChallenge(challengeRunStub{ChallengeService: questTierStub{}, runs: f.runs}),
		WithDungeon(dungeonQuotaStub{f.runs}),
		WithQuestStages(questStageStub{{ID: "stage-01", Name: "はじまりの森"}}),
	)
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()

	valid128Bytes := strings.Repeat("界", 42) + "ab"
	invalid129Bytes := strings.Repeat("界", 43)
	validSpaced := " " + strings.Repeat("界", 41) + " "

	cases := []struct {
		action string
		body   func(commandID string) string
	}{
		{
			action: "adventure_start",
			body: func(id string) string {
				return fmt.Sprintf(`{"name":"solo-quest","stage_id":"stage-01","speed":18,"command_id":%q}`, id)
			},
		},
		{
			action: "challenge_start",
			body: func(id string) string {
				return fmt.Sprintf(`{"name":"solo-challenge","stage_id":"0","speed":18,"command_id":%q}`, id)
			},
		},
		{
			action: "dungeon_start",
			body: func(id string) string {
				return fmt.Sprintf(`{"name":"solo-dungeon","stage_id":"native-map-16","speed":18,"command_id":%q}`, id)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			store.selection = playercontext.Selection{Destination: "quest"}
			f.runs.replay = nil
			for _, invalid := range []string{"", "   ", "\t", "\u3000", strings.Repeat("a", 129), invalid129Bytes} {
				f.runs.enters, f.runs.replays, f.activityCalls = nil, nil, 0
				status, got := f.post(router, tc.action, tc.body(invalid))
				if status != http.StatusBadRequest || len(f.runs.enters) != 0 || len(f.runs.replays) != 0 || f.activityCalls != 0 {
					t.Fatalf("eligible command_id=%q: status=%d enters=%v replays=%v activity=%d body=%s", invalid, status, f.runs.enters, f.runs.replays, f.activityCalls, got)
				}
				assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
				assertNoGatewayContext(t, got)
			}

			for _, valid := range []string{strings.Repeat("a", 128), valid128Bytes, validSpaced} {
				f.runs.enters, f.runs.replays = nil, nil
				status, got := f.post(router, tc.action, tc.body(valid))
				if status != http.StatusOK || len(f.runs.enters) != 1 || !strings.Contains(f.runs.enters[0], "/"+valid+"/") {
					t.Fatalf("valid command_id=%q: status=%d enters=%v body=%s", valid, status, f.runs.enters, got)
				}
			}

			// Unavailable location: invalid command_id still fails at parameter boundary with no preflight.
			store.selection = playercontext.Selection{Destination: "town"}
			for _, invalid := range []string{"   ", invalid129Bytes} {
				f.runs.enters, f.runs.replays, f.activityCalls = nil, nil, 0
				status, got := f.post(router, tc.action, tc.body(invalid))
				if status != http.StatusBadRequest || len(f.runs.enters) != 0 || len(f.runs.replays) != 0 || f.activityCalls != 0 {
					t.Fatalf("unavailable command_id=%q: status=%d enters=%v replays=%v activity=%d body=%s", invalid, status, f.runs.enters, f.runs.replays, f.activityCalls, got)
				}
				assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
				assertNoGatewayContext(t, got)
			}

			// Valid command_id in unavailable location preserves eligibility rejection when no receipt exists.
			f.runs.enters, f.runs.replays, f.activityCalls = nil, nil, 0
			status, got := f.post(router, tc.action, tc.body(valid128Bytes))
			if status != http.StatusConflict || len(f.runs.replays) != 1 || f.activityCalls == 0 {
				t.Fatalf("unavailable valid command_id: status=%d replays=%d activity=%d body=%s", status, len(f.runs.replays), f.activityCalls, got)
			}
			assertGatewayError(t, got, "ACTION_UNAVAILABLE")

			// Valid command_id with owned receipt still replays before eligibility.
			f.runs.replay = &runhost.Receipt{Command: runhost.Command{PlayerID: "owner", ActorID: "hero", RunID: "run", ID: valid128Bytes, Action: "enroll"}, Version: 1}
			f.runs.enters, f.runs.replays, f.activityCalls = nil, nil, 0
			status, got = f.post(router, tc.action, tc.body(valid128Bytes))
			if r := decodeRunReceipt(t, got); status != http.StatusOK || r.CommandID != valid128Bytes || len(f.runs.replays) != 1 || len(f.runs.enters) != 0 {
				t.Fatalf("owned replay: status=%d receipt=%+v replays=%d enters=%v body=%s", status, r, len(f.runs.replays), f.runs.enters, got)
			}
		})
	}
}

func TestRunGatewayInRunCommandIDValidation(t *testing.T) {
	newRouter := func(t *testing.T, timerPending bool) (*runGatewayFixture, http.Handler) {
		t.Helper()
		f := newRunGatewayFixture(t)
		f.runs.obs.Choices = append(f.runs.obs.Choices, runhost.OperationChoice{Action: "chest", Name: "chest", Kind: runhost.OperationRoom, Submittable: true})
		f.runs.obs.Recipient.TimerPending = timerPending
		f.facts[0].Actions = append(f.facts[0].Actions, "run_chest", "run_recover")
		return f, f.router()
	}

	valid128Bytes := strings.Repeat("界", 42) + "ab"
	invalid129Bytes := strings.Repeat("界", 43)

	cases := []struct {
		action string
		body   func(commandID string) string
	}{
		{
			action: "run_operation",
			body: func(id string) string {
				return fmt.Sprintf(`{"run_id":"run","version":3,"command_id":%q,"operation":"attack"}`, id)
			},
		},
		{
			action: "run_chest",
			body: func(id string) string {
				return fmt.Sprintf(`{"run_id":"run","version":3,"command_id":%q,"box_id":"box-closed"}`, id)
			},
		},
		{
			action: "run_exit",
			body: func(id string) string {
				return fmt.Sprintf(`{"run_id":"run","version":3,"command_id":%q}`, id)
			},
		},
		{
			action: "run_recover",
			body: func(id string) string {
				return fmt.Sprintf(`{"run_id":"run","version":3,"command_id":%q}`, id)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			f, router := newRouter(t, false)
			for _, invalid := range []string{"", "   ", "\t", "\u3000", strings.Repeat("a", 129), invalid129Bytes} {
				f.runs.commands, f.runs.observeCalls, f.runs.receiptCalls, f.runs.recovered, f.activityCalls = nil, 0, 0, 0, 0
				status, got := f.post(router, tc.action, tc.body(invalid))
				if status != http.StatusBadRequest || len(f.runs.commands) != 0 || f.runs.observeCalls != 0 || f.runs.receiptCalls != 0 || f.runs.recovered != 0 || f.activityCalls != 0 {
					t.Fatalf("eligible command_id=%q: status=%d commands=%d observe=%d receipt=%d recovered=%d activity=%d body=%s", invalid, status, len(f.runs.commands), f.runs.observeCalls, f.runs.receiptCalls, f.runs.recovered, f.activityCalls, got)
				}
				assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
				assertNoGatewayContext(t, got)
			}

			for _, valid := range []string{strings.Repeat("a", 128), valid128Bytes} {
				f.runs.commands = nil
				status, got := f.post(router, tc.action, tc.body(valid))
				if status != http.StatusOK || len(f.runs.commands) != 1 || f.runs.commands[0].ID != valid {
					t.Fatalf("valid command_id=%q: status=%d commands=%+v body=%s", valid, status, f.runs.commands, got)
				}
			}

			// Out of active run (unavailable): invalid IDs still return 400 INVALID_ACTION_PARAMS without preflight.
			f.facts = nil
			for _, invalid := range []string{"   ", invalid129Bytes} {
				f.runs.commands, f.runs.observeCalls, f.runs.receiptCalls, f.runs.recovered, f.activityCalls = nil, 0, 0, 0, 0
				status, got := f.post(router, tc.action, tc.body(invalid))
				if status != http.StatusBadRequest || len(f.runs.commands) != 0 || f.runs.observeCalls != 0 || f.runs.receiptCalls != 0 || f.runs.recovered != 0 || f.activityCalls != 0 {
					t.Fatalf("unavailable command_id=%q: status=%d commands=%d observe=%d receipt=%d recovered=%d activity=%d body=%s", invalid, status, len(f.runs.commands), f.runs.observeCalls, f.runs.receiptCalls, f.runs.recovered, f.activityCalls, got)
				}
				assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
				assertNoGatewayContext(t, got)
			}

			// Out of active run: valid ID without receipt returns 409 ACTION_UNAVAILABLE.
			f.runs.commands, f.runs.receiptCalls, f.activityCalls = nil, 0, 0
			status, got := f.post(router, tc.action, tc.body("fresh-valid-id"))
			if status != http.StatusConflict || f.runs.receiptCalls != 1 || f.activityCalls == 0 || len(f.runs.commands) != 0 {
				t.Fatalf("unavailable valid command_id: status=%d receipt=%d activity=%d commands=%d body=%s", status, f.runs.receiptCalls, f.activityCalls, len(f.runs.commands), got)
			}
			assertGatewayError(t, got, "ACTION_UNAVAILABLE")

			// Out of active run: valid ID with owned receipt still replays before eligibility.
			f.runs.commands, f.runs.receiptCalls = nil, 0
			status, got = f.post(router, tc.action, tc.body(valid128Bytes))
			if r := decodeRunReceipt(t, got); status != http.StatusOK || r.CommandID != valid128Bytes || f.runs.receiptCalls != 1 || len(f.runs.commands) != 0 {
				t.Fatalf("owned replay: status=%d receipt=%+v receiptCalls=%d commands=%d body=%s", status, r, f.runs.receiptCalls, len(f.runs.commands), got)
			}
		})
	}

	t.Run("run_recover_timer_pending", func(t *testing.T) {
		f, router := newRouter(t, true)
		for _, invalid := range []string{"", "   ", strings.Repeat("a", 129), invalid129Bytes} {
			f.runs.commands, f.runs.observeCalls, f.runs.receiptCalls, f.runs.recovered, f.activityCalls = nil, 0, 0, 0, 0
			body := fmt.Sprintf(`{"run_id":"run","version":3,"command_id":%q}`, invalid)
			status, got := f.post(router, "run_recover", body)
			if status != http.StatusBadRequest || len(f.runs.commands) != 0 || f.runs.observeCalls != 0 || f.runs.receiptCalls != 0 || f.runs.recovered != 0 || f.activityCalls != 0 {
				t.Fatalf("command_id=%q: status=%d commands=%d observe=%d receipt=%d recovered=%d activity=%d body=%s", invalid, status, len(f.runs.commands), f.runs.observeCalls, f.runs.receiptCalls, f.runs.recovered, f.activityCalls, got)
			}
			assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
			assertNoGatewayContext(t, got)
		}
	})
}

func TestRunGatewayDiscoveryCommandIDSchema(t *testing.T) {
	f := newRunGatewayFixture(t)
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{})
	if err != nil {
		t.Fatal(err)
	}
	actions := []string{
		"adventure_start", "challenge_start", "dungeon_start", "sealing_join",
		"run_operation", "run_chest", "run_exit", "run_recover",
	}
	for _, id := range actions {
		action, err := h.contextAction(context.Background(), id, nil, playercontext.Result{})
		if err != nil {
			t.Fatalf("contextAction(%s): %v", id, err)
		}
		var schema struct {
			Properties map[string]struct {
				MinLength   int    `json:"minLength"`
				MaxLength   int    `json:"maxLength"`
				Pattern     string `json:"pattern"`
				Description string `json:"description"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(action.ParamsSchema, &schema); err != nil {
			t.Fatalf("%s params_schema: %v", id, err)
		}
		prop, ok := schema.Properties["command_id"]
		if !ok || prop.MinLength != 1 || prop.MaxLength != 128 || prop.Pattern == "" {
			t.Fatalf("%s discovery command_id schema=%+v", id, prop)
		}
		for _, want := range []string{"non-whitespace", "128 UTF-8 bytes", "multibyte"} {
			if !strings.Contains(prop.Description, want) {
				t.Fatalf("%s discovery description %q missing %q", id, prop.Description, want)
			}
		}
	}
}

func TestRunReceiptBattleSummary(t *testing.T) {
	withSummary := toRunReceipt(runhost.Receipt{
		Command:     runhost.Command{RunID: "run-1", ID: "exit-1", ActorID: "hero"},
		Version:     6,
		Round:       2,
		Disposition: "exit",
		BattleSummary: &runhost.BattleSummary{
			TotalDamage:      140,
			MaxDamage:        90,
			KOCount:          2,
			DefeatedMonsters: []runhost.DefeatedMonster{{Name: "@スライム", Icon: "mon_001"}, {Name: "@ゴブリン", Icon: "mon_002"}},
			Experience:       55,
			Gold:             35,
			Crystals:         1,
			DurationSeconds:  75,
		},
	})
	raw, err := json.Marshal(withSummary)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	bs, ok := decoded["battle_summary"].(map[string]any)
	if !ok {
		t.Fatalf("missing battle_summary in JSON: %s", raw)
	}
	if bs["total_damage"] != float64(140) || bs["max_damage"] != float64(90) || bs["ko_count"] != float64(2) ||
		bs["experience"] != float64(55) || bs["gold"] != float64(35) || bs["crystals"] != float64(1) || bs["duration_seconds"] != float64(75) {
		t.Fatalf("unexpected battle_summary JSON: %+v", bs)
	}
	monsters, _ := bs["defeated_monsters"].([]any)
	if len(monsters) != 2 {
		t.Fatalf("unexpected defeated_monsters: %+v", bs["defeated_monsters"])
	}
	wantMonsters := []map[string]any{
		{"name": "@スライム", "icon": "mon_001"},
		{"name": "@ゴブリン", "icon": "mon_002"},
	}
	for i, want := range wantMonsters {
		got, _ := monsters[i].(map[string]any)
		if got["name"] != want["name"] || got["icon"] != want["icon"] {
			t.Fatalf("defeated_monsters[%d] = %+v, want %+v", i, monsters[i], want)
		}
	}

	withoutSummary := toRunReceipt(runhost.Receipt{
		Command:     runhost.Command{RunID: "run-1", ID: "exit-2", ActorID: "spectator"},
		Version:     7,
		Round:       2,
		Disposition: "exit",
	})
	rawWithout, err := json.Marshal(withoutSummary)
	if err != nil {
		t.Fatal(err)
	}
	var decodedWithout map[string]any
	if err := json.Unmarshal(rawWithout, &decodedWithout); err != nil {
		t.Fatal(err)
	}
	if _, present := decodedWithout["battle_summary"]; present {
		t.Fatalf("nil BattleSummary must be omitted from JSON: %s", rawWithout)
	}
}
