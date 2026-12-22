package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/bank"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/rescue"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/openapitest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type gatewayFixture struct {
	CharacterService
	PlayerService
	HomeService
	char                                             corecharacter.Character
	queryCalls, profileCalls, executions, sleepCalls int
	characterCalls                                   int
	queryErr, profileErr, executionErr, sleepErr     error
	queryOwner                                       string
	profileOwner                                     string
	bio                                              map[string]string
	characterErr                                     error
	actions                                          []scheduling.ScheduledAction
	sleep                                            home.SleepStatus
	afterExecute                                     func()
	lastReason                                       string
	issued                                           []string // players a token was issued to
	issueErr                                         error
	expectedContext                                  context.Context
	t                                                *testing.T
}

func newGatewayFixture(t *testing.T) *gatewayFixture {
	return &gatewayFixture{t: t, char: corecharacter.Character{ID: "hero", PlayerID: "owner", Money: 100, Stats: corecharacter.Stats{HP: 50}}}
}

func assertGatewayResultCharacter(t *testing.T, result json.RawMessage, char corecharacter.Character) {
	t.Helper()
	var envelope struct {
		Character map[string]any `json:"character"`
	}
	if err := json.Unmarshal(result, &envelope); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(toCharacterResponse(char))
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(envelope.Character, want) {
		t.Fatalf("result character = %v, want %v", envelope.Character, want)
	}
}

func (f *gatewayFixture) checkContext(ctx context.Context) {
	f.t.Helper()
	if f.expectedContext != nil && ctx != f.expectedContext {
		f.t.Fatal("request context was not propagated")
	}
}

func (f *gatewayFixture) Authenticate(ctx context.Context, token string) (coreplayer.Player, error) {
	f.checkContext(ctx)
	if token != "session" && token != gatewayAPIToken {
		return coreplayer.Player{}, coreplayer.ErrAuthentication
	}
	return coreplayer.Player{ID: "owner"}, nil
}

const gatewayAPIToken = coreplayer.APITokenPrefix + "agent"

func (f *gatewayFixture) IssueAPIToken(_ context.Context, playerID string, expiresAt *time.Time) (coreplayer.APIToken, string, error) {
	f.issued = append(f.issued, playerID)
	return coreplayer.APIToken{PlayerID: playerID, CreatedAt: time.Unix(1, 0).UTC(), ExpiresAt: expiresAt}, coreplayer.APITokenPrefix + "new-secret", f.issueErr
}

func (f *gatewayFixture) Get(ctx context.Context, id string) (corecharacter.Character, error) {
	f.checkContext(ctx)
	f.characterCalls++
	if id == "missing" {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	if id == "other" {
		return corecharacter.Character{ID: id, PlayerID: "other", Name: "Other"}, nil
	}
	return f.char, nil
}

func (f *gatewayFixture) GetProfile(ctx context.Context, id string) (character.ProfileView, error) {
	f.checkContext(ctx)
	f.profileCalls++
	c := f.char
	if f.profileOwner != "" {
		c.PlayerID = f.profileOwner
	}
	return character.ProfileView{Character: c, Profile: character.Profile{AvatarURL: "avatar", BioData: f.bio}}, f.profileErr
}

func (f *gatewayFixture) GetPresentations(ctx context.Context, ids []string) (map[string]character.Presentation, error) {
	f.checkContext(ctx)
	if f.profileErr != nil {
		return nil, f.profileErr
	}
	out := make(map[string]character.Presentation, len(ids))
	for _, id := range ids {
		out[id] = character.Presentation{CharacterID: id, Color: f.char.Color, AvatarURL: "avatar"}
	}
	return out, nil
}

func (f *gatewayFixture) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	f.checkContext(ctx)
	f.queryCalls++
	c := f.char
	if f.queryOwner != "" {
		c.PlayerID = f.queryOwner
	}
	if f.characterErr != nil {
		return corecharacter.Character{}, f.characterErr
	}
	return c, ctx.Err()
}

func (f *gatewayFixture) FindPendingByActorID(ctx context.Context, id string) ([]scheduling.ScheduledAction, error) {
	f.checkContext(ctx)
	if id != f.char.ID {
		f.t.Fatal("wrong query actor")
	}
	return f.actions, f.queryErr
}

func (f *gatewayFixture) GetSleepStatus(ctx context.Context, id string) (home.SleepStatus, error) {
	f.checkContext(ctx)
	f.sleepCalls++
	return f.sleep, f.sleepErr
}

type gatewayParams struct {
	Amount int `json:"amount"`
}

var gatewayRejected = errors.New("domain rejection")

func (f *gatewayFixture) execute(ctx context.Context, id string, amount int) (any, error) {
	f.checkContext(ctx)
	if id != "hero" {
		f.t.Fatal("wrong execution actor")
	}
	f.executions++
	if f.afterExecute != nil {
		f.afterExecute()
	}
	return map[string]any{"amount": amount, "receipt": "kept"}, f.executionErr
}

func gatewayRejection(err error) (int, ErrorDetail) {
	if errors.Is(err, gatewayRejected) {
		return 422, ErrorDetail{Code: "DOMAIN_REJECTED", Message: "rejected"}
	}
	return 0, ErrorDetail{}
}

func (f *gatewayFixture) router(action string, timers playercontext.TimerReader, options ...Option) http.Handler {
	var command Option
	switch action {
	case "bank_deposit":
		command = withActionCommand(action, func(ctx context.Context, id string, p gatewayParams) (any, error) {
			_, err := f.execute(ctx, id, p.Amount)
			return BankDepositResult{
				DepositResult: bank.DepositResult{CharacterID: id, Money: f.char.Money, Deposit: int64(p.Amount), Amount: int64(p.Amount)},
				Message:       "kept",
			}, err
		}, gatewayRejection)
	case "home_sleep":
		command = withActionCommand(action, func(ctx context.Context, id string, _ sleepRequest) (any, error) {
			_, err := f.execute(ctx, id, 0)
			return newHomeSleepResponse(home.SleepResult{Sleeping: true, DurationSeconds: 300, RemainingSeconds: 300, HomeCharacterID: id, CharacterName: f.char.Name}), err
		}, gatewayRejection)
	case "home_wake":
		command = withActionCommand(action, func(ctx context.Context, id string, _ struct{}) (any, error) {
			_, err := f.execute(ctx, id, 0)
			return newWakeResponse(home.WakeResult{Recovered: true, Character: f.char}), err
		}, gatewayRejection)
	case "rescue_request":
		command = withActionCommand(action, func(ctx context.Context, id string, p rescueActionParams) (any, error) {
			f.lastReason = p.Reason
			_, err := f.execute(ctx, id, 0)
			return rescue.RescueRecord{ID: "rescue", CharacterID: id, Reason: p.Reason}, err
		}, gatewayRejection)
	case "pvp_create":
		command = withActionCommand(action, func(ctx context.Context, id string, p pvpCreateParams) (any, error) {
			_, err := f.execute(ctx, id, 0)
			return pvp.RoomDetail{Room: pvp.ColosseumRoom{ID: "room", LeaderCharacterID: id, Name: p.Name, Bet: p.Bet}}, err
		}, gatewayRejection)
	default:
		command = withActionCommand(action, func(ctx context.Context, id string, p struct{}) (any, error) { return f.execute(ctx, id, 0) }, gatewayRejection)
	}
	opts := []Option{WithPlayerContext(playercontext.NewService(f, f, gatewayTimers{TimerReader: timers, check: f.checkContext})), command, func(h *Handler) { h.homes = f }}
	opts = append(opts, options...)
	h, err := NewHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{}, opts...)
	if err != nil {
		f.t.Fatal(err)
	}
	return h.Router()
}

func gatewayRequest(t *testing.T, router http.Handler, path, token, contentType, body string, ctx context.Context) (int, map[string]json.RawMessage) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/characters/"+path+"/actions", strings.NewReader(body))
	if ctx != nil {
		r = r.WithContext(ctx)
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	openapitest.AssertGatewayResponse(t, openapiJSON, r, w, body)
	var result map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("status=%d body=%s: %v", w.Code, w.Body.String(), err)
	}
	return w.Code, result
}

func assertGatewayError(t *testing.T, got map[string]json.RawMessage, code string) {
	t.Helper()
	var detail ErrorDetail
	if err := json.Unmarshal(got["error"], &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Code != code || string(got["success"]) != "false" {
		t.Fatalf("want error %s: %s", code, got)
	}
}

func assertGatewayContext(t *testing.T, got map[string]json.RawMessage) {
	t.Helper()
	var c map[string]json.RawMessage
	if err := json.Unmarshal(got["context"], &c); err != nil {
		t.Fatal(err)
	}
	if len(c) != 4 || string(c["ongoing_actions"]) == "null" || string(c["available_actions"]) == "null" {
		t.Fatalf("invalid shared context: %s", got)
	}
	var response PlayerContextResponse
	if err := json.Unmarshal(got["context"], &response); err != nil {
		t.Fatal(err)
	}
	if response.Character.ID != "hero" || response.Character.IconURL != "avatar" || response.Scene.LocationID == "" {
		t.Fatalf("incomplete composition: %+v", response)
	}
	for _, a := range response.AvailableActions {
		if a.RequiredParams == nil {
			t.Fatal("null required_params")
		}
	}
}

func TestActionGatewayAuthenticationAndTransport(t *testing.T) {
	for _, tc := range []struct {
		name, path, token, ct, body string
		status                      int
	}{
		{"no session", "hero", "", "application/json", `{}`, 401},
		{"invalid session", "hero", "bad", "application/json", `{}`, 401},
		{"wrong owner", "other", "session", "application/json", `{}`, 403},
		{"missing character", "missing", "session", "application/json", `{}`, 404},
		{"content type", "hero", "session", "text/plain", `{}`, 415},
		{"malformed", "hero", "session", "application/json", `{`, 400},
		{"unknown envelope field", "hero", "session", "application/json", `{"action":"bank_deposit","actor":"other"}`, 400},
		{"wrong-case envelope field", "hero", "session", "application/json", `{"Action":"bank_deposit"}`, 400},
		{"duplicate top-level key", "hero", "session", "application/json", `{"action":"bank_deposit","action":"bank_withdraw"}`, 400},
		{"duplicate nested param key", "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":1,"amount":2}}`, 400},
		{"invalid utf-8 in body", "hero", "session", "application/json", "{\"action\":\"rescue_request\",\"params\":{\"reason\":\"a\xffb\"}}", 400},
		{"unpaired surrogate in body", "hero", "session", "application/json", `{"action":"rescue_request","params":{"reason":"a\uD800b"}}`, 400},
		{"two documents", "hero", "session", "application/json", `{} {}`, 400},
		{"null envelope", "hero", "session", "application/json", `null`, 400},
		{"missing action", "hero", "session", "application/json", `{}`, 400},
		{"null action", "hero", "session", "application/json", `{"action":null}`, 400},
		{"wrong action type", "hero", "session", "application/json", `{"action":123}`, 400},
		{"body too large", "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":1}}` + strings.Repeat(" ", 64*1024), 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatewayFixture(t)
			status, got := gatewayRequest(t, f.router("bank_deposit", timertest.NewMemoryService()), tc.path, tc.token, tc.ct, tc.body, nil)
			if status != tc.status || f.executions != 0 || f.queryCalls != 0 || f.profileCalls != 0 {
				t.Fatalf("status=%d calls=%+v response=%s", status, f, got)
			}
			if _, ok := got["context"]; ok {
				t.Fatal("context exposed on transport rejection")
			}
		})
	}
}

func TestActionGatewayStrictParams(t *testing.T) {
	for _, params := range []string{"", `null`, `[]`, `5`, `"x"`, `{}`, `{"amount":null}`, `{"amount":"1"}`, `{"amount":1.5}`, `{"amount":true}`, `{"Amount":1}`, `{"amount":1,"Amount":2}`, `{"amount":1,"unknown":2}`, `{"amount":1,"character_id":"other"}`, `{"amount":1,"player_id":"other"}`} {
		t.Run(params, func(t *testing.T) {
			f := newGatewayFixture(t)
			body := `{"action":"bank_deposit"`
			if params != "" {
				body += `,"params":` + params
			}
			body += `}`
			status, got := gatewayRequest(t, f.router("bank_deposit", timertest.NewMemoryService()), "hero", "session", "application/json", body, nil)
			if status != 400 || f.executions != 0 || f.queryCalls != 0 {
				t.Fatalf("status=%d response=%s", status, got)
			}
			assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
			if _, ok := got["context"]; ok {
				t.Fatal("context exposed for invalid params")
			}
		})
	}
}

func TestActionGatewayTextSafety(t *testing.T) {
	for _, tc := range []struct {
		reason     string
		ok         bool
		wantReason string
	}{
		{`"a\r\nb"`, true, "ab"},
		{`"e\u0301\u0E34\u0E47"`, true, "e"},
		{`"a\tb"`, false, ""},
		{`"a\u202eb"`, false, ""},
		{`"a\u0007b"`, false, ""},
		{`"Z\u20D0\u20D1\u20D2"`, false, ""},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			f := newGatewayFixture(t)
			timers := timertest.NewMemoryService()
			if err := timers.SetLock(context.Background(), timer.CategorySleep, "hero", time.Hour); err != nil {
				t.Fatal(err)
			}
			f.actions = []scheduling.ScheduledAction{{ID: "work", State: scheduling.StatePending}}
			f.sleepErr = errors.New("shared sleep guard must be bypassed")
			status, got := gatewayRequest(t, f.router("rescue_request", timers), "hero", "session", "application/json", `{"action":"rescue_request","params":{"reason":`+tc.reason+`}}`, nil)
			if tc.ok {
				if status != 200 || f.executions != 1 || f.lastReason != tc.wantReason {
					t.Fatalf("status=%d reason=%q response=%s", status, f.lastReason, got)
				}
				return
			}
			if status != 400 || f.executions != 0 || f.queryCalls != 0 {
				t.Fatalf("status=%d executions=%d response=%s", status, f.executions, got)
			}
			assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
		})
	}
}

func TestActionGatewayOutcomeAndRefresh(t *testing.T) {
	for _, rejection := range []bool{false, true} {
		for _, failure := range []string{"", "query", "profile", "owner", "profile owner", "character", "sleep timer", "wake timer"} {
			t.Run(failure+map[bool]string{false: " success", true: " rejection"}[rejection], func(t *testing.T) {
				f := newGatewayFixture(t)
				if rejection {
					f.executionErr = gatewayRejected
				}
				timers := &gatewayTimers{TimerReader: timertest.NewMemoryService()}
				f.afterExecute = func() {
					// A visible test mutation verifies refresh observes the new state;
					// the receipt and execution count must survive refresh failures.
					if !rejection {
						f.char.Money -= 10
					}
					switch failure {
					case "query":
						f.queryErr = errors.New("secret store failure")
					case "profile":
						f.profileErr = errors.New("secret profile failure")
					case "owner":
						f.queryOwner = "other"
					case "profile owner":
						f.profileOwner = "other"
					case "character":
						f.characterErr = errors.New("secret character failure")
					case "sleep timer":
						timers.durationErr = errors.New("secret timer failure")
					case "wake timer":
						timers.asleepErr = errors.New("secret timer failure")
					}
				}
				status, got := gatewayRequest(t, f.router("bank_deposit", timers), "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":10}}`, nil)
				want := 200
				if rejection {
					want = 422
				}
				if status != want || f.executions != 1 || f.queryCalls != 2 {
					t.Fatalf("status=%d calls=%+v response=%s", status, f, got)
				}
				if rejection {
					assertGatewayError(t, got, "DOMAIN_REJECTED")
				} else if string(got["success"]) != "true" || string(got["action"]) != `"bank_deposit"` || !strings.Contains(string(got["result"]), `"message":"kept"`) {
					t.Fatalf("lost success: %s", got)
				}
				if failure == "" {
					assertGatewayContext(t, got)
					var observation PlayerContextResponse
					if err := json.Unmarshal(got["context"], &observation); err != nil {
						t.Fatal(err)
					}
					if observation.Character.Gold != f.char.Money {
						t.Fatal("refresh reused stale preflight facts")
					}
					if _, ok := got["context_error"]; ok {
						t.Fatal("unexpected refresh error")
					}
				} else {
					var detail ErrorDetail
					if err := json.Unmarshal(got["context_error"], &detail); err != nil {
						t.Fatal(err)
					}
					if string(got["context"]) != "null" || detail.Code != "CONTEXT_REFRESH_FAILED" || strings.Contains(detail.Message, "secret") {
						t.Fatalf("partial/leaked refresh: %s", got)
					}
				}
			})
		}
	}
}

type gatewayExecutionError struct{}

func (*gatewayExecutionError) Error() string {
	return "bank write failed: token='fixture-secret-value'"
}

func TestActionGatewayUnexpectedExecutionFailure(t *testing.T) {
	for _, tc := range []struct {
		name  string
		level slog.Level
		cause string
	}{
		{"default redacts the cause", slog.LevelInfo, "bank write failed: token=[REDACTED]"},
		{"debug keeps the cause", slog.LevelDebug, "bank write failed: token='fixture-secret-value'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatewayFixture(t)
			f.executionErr = &gatewayExecutionError{}
			var output bytes.Buffer
			status, got := gatewayRequest(t, f.router("bank_deposit", timertest.NewMemoryService(), WithLogger(logging.NewJSON(&output, tc.level))), "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":1}}`, nil)
			if status != 500 || f.executions != 1 || f.queryCalls != 1 || f.profileCalls != 0 {
				t.Fatalf("status=%d response=%s", status, got)
			}
			assertGatewayError(t, got, "EXECUTION_FAILED")
			if _, ok := got["context"]; ok {
				t.Fatal("refresh after unknown outcome")
			}
			if strings.Contains(string(got["error"]), "fixture-secret-value") {
				t.Fatal("internal execution error leaked")
			}

			type logRecord struct {
				Operation string `json:"operation"`
				Error     string `json:"error"`
				Action    string `json:"action"`
				Route     string `json:"route"`
				Status    int    `json:"status"`
				Cause     string `json:"cause"`
			}
			want := logRecord{
				Operation: "http.request",
				Error:     "*http.gatewayExecutionError",
				Action:    "bank_deposit",
				Route:     "POST /api/v1/characters/{id}/actions",
				Status:    500,
				Cause:     tc.cause,
			}
			var record logRecord
			if err := json.Unmarshal(output.Bytes(), &record); err != nil {
				t.Fatalf("expected exactly one JSON log record: %v\n%s", err, &output)
			}
			if tc.level == slog.LevelInfo && strings.Contains(output.String(), "fixture-secret-value") {
				t.Error("quoted fixture value leaked into the default log")
			}
			if record != want {
				t.Errorf("log record = %+v, want %+v", record, want)
			}
		})
	}
}

func TestActionGatewayRequestContext(t *testing.T) {
	f := newGatewayFixture(t)
	f.expectedContext = context.WithValue(context.Background(), struct{}{}, "request")
	status, got := gatewayRequest(t, f.router("bank_deposit", timertest.NewMemoryService()), "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":1}}`, f.expectedContext)
	if status != 200 || f.executions != 1 || f.sleepCalls != 1 {
		t.Fatalf("status=%d response=%s", status, got)
	}
}

func TestActionGatewayUnsupported(t *testing.T) {
	for _, tc := range []struct {
		name, action, code string
		status             int
		option             Option
	}{
		{"unknown", "nonexistent", "ACTION_NOT_FOUND", 404, nil},
		{"unconnected", "custom_skill_set", "ACTION_NOT_IMPLEMENTED", 501, nil},
		{"documented PvP inputs", "pvp_create", "ACTION_NOT_IMPLEMENTED", 501, nil},
		{"documented seal inputs", "blacksmith_seal", "ACTION_NOT_IMPLEMENTED", 501, nil},
		{"documented alchemy inputs", "alchemy_synthesize", "ACTION_NOT_IMPLEMENTED", 501, nil},
		{"unconfigured query", "bank_deposit", "ACTION_NOT_IMPLEMENTED", 501, WithPlayerContext(nil)},
		{"unconfigured adapter", "bank_withdraw", "ACTION_NOT_IMPLEMENTED", 501, withActionCommand[gatewayParams]("bank_withdraw", nil, nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatewayFixture(t)
			status, got := gatewayRequest(t, f.router("bank_deposit", timertest.NewMemoryService(), tc.option), "hero", "session", "application/json", `{"action":"`+tc.action+`","params":{"amount":1}}`, nil)
			if status != tc.status || f.executions != 0 || f.queryCalls != 0 || f.profileCalls != 0 {
				t.Fatalf("status=%d response=%s", status, got)
			}
			assertGatewayError(t, got, tc.code)
			if _, ok := got["context"]; ok {
				t.Fatal("unsupported action exposed context")
			}
		})
	}
	// This ticket does not connect any fake or real commands by default.
	f := newGatewayFixture(t)
	h, err := NewHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithPlayerContext(playercontext.NewService(f, f, timertest.NewMemoryService())))
	if err != nil {
		t.Fatal(err)
	}
	status, got := gatewayRequest(t, h.Router(), "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":1}}`, nil)
	if status != 501 || f.queryCalls != 0 {
		t.Fatalf("production command unexpectedly connected: %d %s", status, got)
	}
	assertGatewayError(t, got, "ACTION_NOT_IMPLEMENTED")
}

func TestActionGatewayPreflightFailure(t *testing.T) {
	for _, failure := range []string{"character", "scheduled", "sleep timer", "wake timer", "shared sleep guard", "owner", "cancellation"} {
		t.Run(failure, func(t *testing.T) {
			f := newGatewayFixture(t)
			timers := gatewayTimers{TimerReader: timertest.NewMemoryService()}
			ctx := context.Background()
			want := 500
			switch failure {
			case "character":
				f.characterErr = errors.New("secret character store")
			case "scheduled":
				f.queryErr = errors.New("secret scheduled store")
			case "sleep timer":
				timers.durationErr = errors.New("secret sleep store")
			case "wake timer":
				timers.asleepErr = errors.New("secret wake store")
			case "shared sleep guard":
				f.sleepErr = errors.New("secret sleep status")
			case "owner":
				f.queryOwner = "other"
				want = 403
			case "cancellation":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			status, got := gatewayRequest(t, f.router("bank_deposit", timers), "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":1}}`, ctx)
			if status != want || f.executions != 0 || f.queryCalls != 1 || f.profileCalls != 0 {
				t.Fatalf("status=%d response=%s", status, got)
			}
			if want == 500 {
				assertGatewayError(t, got, "ACTION_PREFLIGHT_FAILED")
			}
			if _, ok := got["context"]; ok {
				t.Fatal("failed preflight exposed context")
			}
		})
	}
}

func TestActionGatewayEntryExclusionAndSharedGuard(t *testing.T) {
	for _, condition := range []string{"no gold", "pending", "overdue processing", "sleeping", "pending wake", "shared sleeping", "shared pending wake"} {
		for _, refreshFails := range []bool{false, true} {
			t.Run(condition+map[bool]string{false: " refresh", true: " failed refresh"}[refreshFails], func(t *testing.T) {
				f := newGatewayFixture(t)
				timers := timertest.NewMemoryService()
				switch condition {
				case "no gold":
					f.char.Money = 0
				case "pending":
					f.actions = []scheduling.ScheduledAction{{ID: "work", State: scheduling.StatePending, ExecuteAt: time.Now().Add(time.Hour)}}
				case "overdue processing":
					f.actions = []scheduling.ScheduledAction{{ID: "work", State: scheduling.StateProcessing, ExecuteAt: time.Now().Add(-time.Hour)}}
				case "sleeping":
					if err := timers.SetLock(context.Background(), timer.CategorySleep, "hero", time.Hour); err != nil {
						t.Fatal(err)
					}
				case "pending wake":
					if err := timers.SetLock(context.Background(), timer.CategoryAsleep, "hero", time.Hour); err != nil {
						t.Fatal(err)
					}
				case "shared sleeping":
					f.sleep.Sleeping, f.sleep.RemainingSeconds = true, 305
				case "shared pending wake":
					f.sleep.CanWake = true
				}
				if refreshFails {
					f.profileErr = errors.New("profile store failed")
				}
				status, got := gatewayRequest(t, f.router("bank_deposit", timers), "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":1}}`, nil)
				if status != 409 || f.executions != 0 || f.queryCalls != 2 {
					t.Fatalf("status=%d response=%s", status, got)
				}
				wantCode := "ACTION_UNAVAILABLE"
				sleepMessage := map[string]string{
					"shared sleeping":     "眠っています。起きられるまであと5分05秒",
					"shared pending wake": "休息が終わりました。起きてください。",
				}[condition]
				if sleepMessage != "" {
					wantCode = "ACTION_SLEEPING"
					var detail ErrorDetail
					if err := json.Unmarshal(got["error"], &detail); err != nil || detail.Message != sleepMessage {
						t.Fatalf("message %q, want %q (%v)", detail.Message, sleepMessage, err)
					}
				}
				assertGatewayError(t, got, wantCode)
				if refreshFails {
					if string(got["context"]) != "null" || !strings.Contains(string(got["context_error"]), "CONTEXT_REFRESH_FAILED") {
						t.Fatalf("lost precondition rejection: %s", got)
					}
				} else {
					assertGatewayContext(t, got)
				}
			})
		}
	}
}

func TestActionGatewayNoInputAndRecoveryExceptions(t *testing.T) {
	for _, action := range []string{"home_sleep", "home_wake", "rescue_request"} {
		for _, params := range []string{"", `,"params":{}`} {
			t.Run(action+params, func(t *testing.T) {
				f := newGatewayFixture(t)
				timers := timertest.NewMemoryService()
				if action == "home_wake" {
					if err := timers.SetLock(context.Background(), timer.CategoryAsleep, "hero", time.Hour); err != nil {
						t.Fatal(err)
					}
				}
				if action == "home_sleep" {
					params = `,"params":{"target_home_id":"hero"}`
				}
				if action == "rescue_request" {
					params = `,"params":{"reason":"stuck"}`
					if err := timers.SetLock(context.Background(), timer.CategorySleep, "hero", time.Hour); err != nil {
						t.Fatal(err)
					}
					f.actions = []scheduling.ScheduledAction{{ID: "work", State: scheduling.StatePending}}
				}
				if action != "home_sleep" {
					f.sleepErr = errors.New("shared sleep guard must be bypassed")
				}
				status, got := gatewayRequest(t, f.router(action, timers), "hero", "session", "application/json", `{"action":"`+action+`"`+params+`}`, nil)
				if status != 200 || f.executions != 1 {
					t.Fatalf("status=%d response=%s", status, got)
				}
				if action != "home_sleep" && f.sleepCalls != 0 {
					t.Fatal("recovery command used ordinary sleep guard")
				}
				assertGatewayContext(t, got)
			})
		}
	}
	for _, params := range []string{`null`, `[]`, `{"character_id":"other"}`, `{"unknown":1}`} {
		f := newGatewayFixture(t)
		status, got := gatewayRequest(t, f.router("home_sleep", timertest.NewMemoryService()), "hero", "session", "application/json", `{"action":"home_sleep","params":`+params+`}`, nil)
		if status != 400 || f.executions != 0 {
			t.Fatalf("no-input params accepted: %d %s", status, got)
		}
		assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
	}
	// Premature Wake reaches the service, which owns the recovery check.
	f := newGatewayFixture(t)
	timers := timertest.NewMemoryService()
	if err := timers.SetLock(context.Background(), timer.CategorySleep, "hero", time.Hour); err != nil {
		t.Fatal(err)
	}
	status, got := gatewayRequest(t, f.router("home_wake", timers), "hero", "session", "application/json", `{"action":"home_wake"}`, nil)
	if status != 200 || f.executions != 1 {
		t.Fatalf("premature wake: %d %s", status, got)
	}
}

func TestActionGatewayServiceValidationAndMappings(t *testing.T) {
	for _, mappedStatus := range []int{400, 403, 404, 409, 422, 500} {
		f := newGatewayFixture(t)
		f.executionErr = gatewayRejected
		option := func(h *Handler) {
			c := h.actionCommands["bank_deposit"]
			c.reject = func(error) (int, ErrorDetail) {
				return mappedStatus, ErrorDetail{Code: "SERVICE_RULE", Message: "service rejection"}
			}
			h.actionCommands["bank_deposit"] = c
		}
		// Entry eligibility does not validate the exact requested amount.
		status, got := gatewayRequest(t, f.router("bank_deposit", timertest.NewMemoryService(), option), "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":999999}}`, nil)
		if status != mappedStatus || f.executions != 1 {
			t.Fatalf("mapped status=%d response=%s", status, got)
		}
		if mappedStatus == 500 {
			assertGatewayError(t, got, "EXECUTION_FAILED")
			if f.queryCalls != 1 {
				t.Fatal("unknown failure refreshed")
			}
		} else {
			assertGatewayError(t, got, "SERVICE_RULE")
			assertGatewayContext(t, got)
		}
	}
}

// A reader can fail either duration or pending wake reads independently.
type gatewayTimers struct {
	playercontext.TimerReader
	durationErr, asleepErr error
	check                  func(context.Context)
}

func (s gatewayTimers) GetRemainingLock(ctx context.Context, category, id string) (time.Duration, error) {
	if s.check != nil {
		s.check(ctx)
	}
	if s.durationErr != nil {
		return 0, s.durationErr
	}
	return s.TimerReader.GetRemainingLock(ctx, category, id)
}

func (s gatewayTimers) IsLocked(ctx context.Context, category, id string) (bool, error) {
	if s.check != nil {
		s.check(ctx)
	}
	if s.asleepErr != nil {
		return false, s.asleepErr
	}
	return s.TimerReader.IsLocked(ctx, category, id)
}

func TestActionGatewayContextRefreshFailureLogsCause(t *testing.T) {
	for _, stage := range []string{"query", "profile"} {
		for _, tc := range []struct {
			name  string
			level slog.Level
			cause string
		}{
			{"default redacts the cause", slog.LevelInfo, "refresh read failed: Duplicate entry '[REDACTED]'"},
			{"debug keeps the cause", slog.LevelDebug, "refresh read failed: Duplicate entry 'fixture-secret-value'"},
		} {
			t.Run(stage+"/"+tc.name, func(t *testing.T) {
				f := newGatewayFixture(t)
				causeErr := errors.New("refresh read failed: Duplicate entry 'fixture-secret-value'")
				f.afterExecute = func() {
					if stage == "query" {
						f.queryErr = causeErr
					} else {
						f.profileErr = causeErr
					}
				}
				var output bytes.Buffer
				status, got := gatewayRequest(
					t,
					f.router("bank_deposit", timertest.NewMemoryService(), WithLogger(logging.NewJSON(&output, tc.level))),
					"hero", "session", "application/json",
					`{"action":"bank_deposit","params":{"amount":10}}`,
					nil,
				)
				if status != http.StatusOK || string(got["context"]) != "null" {
					t.Fatalf("status=%d response=%s", status, got)
				}
				var detail ErrorDetail
				if err := json.Unmarshal(got["context_error"], &detail); err != nil || detail.Code != "CONTEXT_REFRESH_FAILED" {
					t.Fatalf("context_error=%s err=%v", got["context_error"], err)
				}

				lines := strings.Split(strings.TrimSpace(output.String()), "\n")
				if len(lines) != 1 || lines[0] == "" {
					t.Fatalf("expected exactly one log record, got %d: %s", len(lines), output.String())
				}
				var record struct {
					Level       string `json:"level"`
					Operation   string `json:"operation"`
					Action      string `json:"action"`
					CharacterID string `json:"character_id"`
					Error       string `json:"error"`
					Cause       string `json:"cause"`
				}
				if err := json.Unmarshal([]byte(lines[0]), &record); err != nil {
					t.Fatalf("decode log record: %v (%s)", err, lines[0])
				}
				wantCause := tc.cause
				if stage == "query" {
					wantCause = "load context scheduled actions: " + tc.cause
				}
				if record.Level != "ERROR" || record.Operation != "http.action.context_refresh" || record.Action != "bank_deposit" || record.CharacterID != "hero" || record.Error == "" || record.Cause != wantCause {
					t.Fatalf("got log %+v, want cause %q", record, wantCause)
				}
				if tc.level > slog.LevelDebug && strings.Contains(lines[0], "fixture-secret-value") {
					t.Fatalf("secret leaked in default log: %s", lines[0])
				}
			})
		}
	}
}

func TestActionGatewayRunBusyFallback(t *testing.T) {
	wrappedBusy := errors.Join(errors.New("private storage context"), runhost.ErrBusy)

	t.Run("unmapped facility reject maps runhost.ErrBusy to 409 RUN_BUSY", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			reject func(error) (int, ErrorDetail)
		}{
			{"homeActionRejection", homeActionRejection},
			{"nil reject", nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := newGatewayFixture(t)
				f.executionErr = wrappedBusy
				timers := timertest.NewMemoryService()
				option := func(h *Handler) {
					c := h.actionCommands["bank_deposit"]
					c.reject = tc.reject
					h.actionCommands["bank_deposit"] = c
				}
				status, got := gatewayRequest(t, f.router("bank_deposit", timers, option), "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":10}}`, nil)
				if status != http.StatusConflict || f.executions != 1 {
					t.Fatalf("status=%d executions=%d response=%s", status, f.executions, got)
				}
				assertGatewayError(t, got, runBusyCode)
				assertGatewayContext(t, got)
				var detail ErrorDetail
				if err := json.Unmarshal(got["error"], &detail); err != nil {
					t.Fatalf("decode error: %v", err)
				}
				if detail.Message != "A character has unfinished run work." || strings.Contains(detail.Message, "private storage context") {
					t.Fatalf("unexpected error detail: %+v", detail)
				}
				if rem, err := timers.GetRemainingLock(context.Background(), timer.CategoryActionWait, "hero"); err != nil || rem != 0 {
					t.Fatalf("action wait not released: rem=%v err=%v", rem, err)
				}
			})
		}
	})

	t.Run("home_sleep real handler maps runhost.ErrBusy to 409 RUN_BUSY", func(t *testing.T) {
		f := newHomeGatewayFixture(t)
		f.executionErr = wrappedBusy
		status, got := f.request(f.router(f.timers), "home_sleep", "")
		if status != http.StatusConflict || f.executions != 1 {
			t.Fatalf("status=%d executions=%d response=%s", status, f.executions, got)
		}
		assertGatewayError(t, got, runBusyCode)
		assertGatewayContext(t, got)
	})

	t.Run("feature-specific ErrBusy mappings take precedence", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			reject      func(error) (int, ErrorDetail)
			wantCode    string
			wantMessage string
		}{
			{"partyLobbyRejection", partyLobbyRejection, "PARTY_NOT_RECRUITING", "すでに進行中のため、途中からは参加できません。"},
			{"runRejection", runRejection, runBusyCode, "A participant has unfinished work."},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := newGatewayFixture(t)
				f.executionErr = runhost.ErrBusy
				option := func(h *Handler) {
					c := h.actionCommands["bank_deposit"]
					c.reject = tc.reject
					h.actionCommands["bank_deposit"] = c
				}
				status, got := gatewayRequest(t, f.router("bank_deposit", timertest.NewMemoryService(), option), "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":10}}`, nil)
				if status != http.StatusConflict {
					t.Fatalf("status=%d response=%s", status, got)
				}
				assertGatewayError(t, got, tc.wantCode)
				var detail ErrorDetail
				if err := json.Unmarshal(got["error"], &detail); err != nil || detail.Message != tc.wantMessage {
					t.Fatalf("got detail=%+v err=%v, want message=%q", detail, err, tc.wantMessage)
				}
			})
		}
	})

	t.Run("ErrRecovery joined with ErrBusy stays 500 EXECUTION_FAILED", func(t *testing.T) {
		f := newGatewayFixture(t)
		f.executionErr = errors.Join(runhost.ErrRecovery, runhost.ErrBusy)
		option := func(h *Handler) {
			c := h.actionCommands["bank_deposit"]
			c.reject = runRejection
			h.actionCommands["bank_deposit"] = c
		}
		status, got := gatewayRequest(t, f.router("bank_deposit", timertest.NewMemoryService(), option), "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":10}}`, nil)
		if status != http.StatusInternalServerError || f.queryCalls != 1 {
			t.Fatalf("status=%d queryCalls=%d response=%s", status, f.queryCalls, got)
		}
		assertGatewayError(t, got, "EXECUTION_FAILED")
	})
}
