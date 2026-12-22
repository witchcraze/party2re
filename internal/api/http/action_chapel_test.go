package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/chapel"
	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type chapelGatewayFixture struct {
	*gatewayFixture
	ChapelService
	log         fakePlaceLog
	blessing    chapel.CharacterBlessing
	blessingErr error
}

func (f *chapelGatewayFixture) GetBlessing(ctx context.Context, actor string) (chapel.CharacterBlessing, error) {
	f.checkContext(ctx)
	if actor != f.char.ID {
		f.t.Fatal("wrong Chapel reader")
	}
	return f.blessing, f.blessingErr
}

func (f *chapelGatewayFixture) SelectBlessing(ctx context.Context, actor string, kind chapel.BlessingType) (chapel.CharacterBlessing, error) {
	f.checkContext(ctx)
	if actor != f.char.ID {
		f.t.Fatal("wrong Chapel mutation actor")
	}
	f.executions++
	if f.executionErr == nil {
		f.blessing.ActiveBlessing, f.blessing.PrayedAt = kind, time.Now().UTC()
	}
	if f.afterExecute != nil {
		f.afterExecute()
	}
	return f.blessing, f.executionErr
}

func chapelGatewayRouter(t *testing.T, configured bool) (*chapelGatewayFixture, *gatewayNavigationStore, timer.Service, http.Handler) {
	t.Helper()
	f := &chapelGatewayFixture{gatewayFixture: newGatewayFixture(t), blessing: chapel.CharacterBlessing{CharacterID: "hero", ActiveBlessing: chapel.BlessingNone}}
	f.char.Money = 0
	f.char.Name = "Hero"
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "chapel"}}
	timers := timertest.NewMemoryService()
	pc := playercontext.NewService(f.gatewayFixture, f.gatewayFixture, timers, playercontext.WithActionWait(timers, time.Minute), playercontext.WithNavigation(store,
		playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "chapel", Parent: "town"}, playercontext.SceneDefinition{ID: "bank", Parent: "town"}))
	var service ChapelService
	if configured {
		service = f
	}
	h, err := NewHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
		WithChapel(service), WithPlaceLog(&f.log), WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture })
	if err != nil {
		t.Fatal(err)
	}
	return f, store, timers, h.Router()
}

func TestChapelGatewayObservationAndPrayer(t *testing.T) {
	messages := map[chapel.BlessingType]string{
		chapel.BlessingGold:    "Heroの「お金がほしい」という願い、私も一緒にお祈りしました。",
		chapel.BlessingExp:     "Heroの「強くなりたい」という願い、私も一緒にお祈りしました。",
		chapel.BlessingMonster: "Heroの「モンスターと仲良くしたい」という願い、私も一緒にお祈りしました。",
		chapel.BlessingDrop:    "Heroの「宝箱がほしい」という願い、私も一緒にお祈りしました。",
		chapel.BlessingCasino:  "Heroの「コインがほしい」という願い、私も一緒にお祈りしました。",
	}
	for _, tc := range []struct {
		input string
		want  chapel.BlessingType
	}{
		{"GOLD", chapel.BlessingGold},
		{"EXP", chapel.BlessingExp},
		{"MONSTER", chapel.BlessingMonster},
		{"DROP", chapel.BlessingDrop},
		{"CASINO", chapel.BlessingCasino},
		{"1", chapel.BlessingGold},
		{"2", chapel.BlessingExp},
		{"3", chapel.BlessingMonster},
		{"4", chapel.BlessingDrop},
		{"5", chapel.BlessingCasino},
		{"お金がほしい", chapel.BlessingGold},
		{"強くなりたい", chapel.BlessingExp},
		{"モンスターと仲良くしたい", chapel.BlessingMonster},
		{"宝箱がほしい", chapel.BlessingDrop},
		{"コインがほしい", chapel.BlessingCasino},
		{"gold_wish", chapel.BlessingGold},
		{"exp_wish", chapel.BlessingExp},
		{"monster_wish", chapel.BlessingMonster},
		{"treasure_wish", chapel.BlessingDrop},
		{"casino_wish", chapel.BlessingCasino},
		{" gold ", chapel.BlessingGold},
	} {
		t.Run(tc.input, func(t *testing.T) {
			f, store, _, router := chapelGatewayRouter(t, true)
			status, observed := navigationGET(t, router)
			data := decodeSceneData[ChapelSceneData](t, observed)
			if status != 200 || data.Parent != "town" || data.Blessing.CharacterID != "hero" || len(data.AvailableBlessings) != 5 || observed.Scene.Support.Observation != "details" {
				t.Fatalf("missing owned Chapel: %d %+v", status, observed)
			}
			idx := slices.IndexFunc(observed.AvailableActions, func(a ContextAction) bool { return a.Action == "chapel_pray" })
			if idx < 0 || !slices.Equal(observed.AvailableActions[idx].RequiredParams, []string{"blessing"}) || !strings.Contains(string(observed.AvailableActions[idx].ParamsSchema), `"additionalProperties":false`) {
				t.Fatalf("missing strict free prayer choice: %+v", observed.AvailableActions)
			}
			for i, info := range data.AvailableBlessings {
				if info.Type != chapel.AvailableBlessings[i].Type {
					t.Fatalf("lost explicit blessing value: %+v", info)
				}
			}
			f.expectedContext = context.WithValue(context.Background(), struct{}{}, "prayer")
			body, err := json.Marshal(map[string]any{"action": "chapel_pray", "params": map[string]string{"blessing": tc.input}})
			if err != nil {
				t.Fatal(err)
			}
			status, got := gatewayRequest(t, router, "hero", "session", "application/json", string(body), f.expectedContext)
			var result chapelBlessingResponse
			if err := json.Unmarshal(got["result"], &result); err != nil {
				t.Fatal(err)
			}
			if status != 200 || f.executions != 1 || result.Blessing.ActiveBlessing != tc.want || result.Blessing.CharacterID != "hero" || result.Message != messages[tc.want] || f.char.Money != 0 || store.writes != 0 {
				t.Fatalf("incorrect free prayer: %d %s", status, got)
			}
			assertGatewayContext(t, got)
		})
	}
}

func TestChapelGatewayNavigationDoesNotPray(t *testing.T) {
	f, store, _, router := chapelGatewayRouter(t, true)
	store.selection.Destination = "town"
	status, observed := navigationGET(t, router)
	town := decodeSceneData[TownSceneData](t, observed)
	if status != 200 || !slices.ContainsFunc(town.Destinations, func(d SceneDestination) bool { return d.ID == "chapel" && d.Supported }) {
		t.Fatalf("Chapel is not discoverable from town: %d %+v", status, observed)
	}
	status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_enter","params":{"destination":"chapel"}}`, nil)
	if status != 200 || store.selection.Destination != "chapel" || store.writes != 1 || f.executions != 0 || f.blessing.ActiveBlessing != chapel.BlessingNone {
		t.Fatalf("navigation prayed: %d %s", status, got)
	}
	assertGatewayContext(t, got)
	status, got = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_back"}`, nil)
	if status != 200 || store.selection.Destination != "town" || store.writes != 2 || f.executions != 0 {
		t.Fatalf("back changed gameplay: %d %s", status, got)
	}
}

func TestChapelGatewayInputsAndGuards(t *testing.T) {
	for _, params := range []string{"", `null`, `[]`, `{}`, `{"blessing":null}`, `{"blessing":1}`, `{"blessing":"GOLD","character_id":"other"}`, `{"blessing":"GOLD","fee":0}`} {
		t.Run(params, func(t *testing.T) {
			f, _, _, router := chapelGatewayRouter(t, true)
			body := `{"action":"chapel_pray"`
			if params != "" {
				body += `,"params":` + params
			}
			status, got := gatewayRequest(t, router, "hero", "session", "application/json", body+`}`, nil)
			if status != 400 || f.executions != 0 || f.queryCalls != 0 {
				t.Fatalf("invalid params reached service: %d %s", status, got)
			}
			assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
		})
	}
	for _, value := range []string{"NONE", "0", "", "revive"} {
		f, _, _, router := chapelGatewayRouter(t, true)
		status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"chapel_pray","params":{"blessing":"`+value+`"}}`, nil)
		if status != 400 || f.executions != 0 {
			t.Fatalf("invalid blessing executed: %d %s", status, got)
		}
		assertGatewayError(t, got, "CHAPEL_INVALID_BLESSING")
	}
	for _, condition := range []string{"anonymous", "foreign", "wrong location", "sleep", "wake", "work", "unconfigured", "shared sleep", "shared wake", "sleep read error"} {
		t.Run(condition, func(t *testing.T) {
			f, store, timers, router := chapelGatewayRouter(t, condition != "unconfigured")
			actor, token, want := "hero", "session", 409
			switch condition {
			case "anonymous":
				token, want = "", 401
			case "foreign":
				actor, want = "other", 403
			case "wrong location":
				store.selection.Destination = "bank"
			case "sleep":
				if err := timers.SetLock(context.Background(), timer.CategorySleep, "hero", time.Hour); err != nil {
					t.Fatal(err)
				}
			case "wake":
				f.char.PendingWake = true
			case "work":
				f.actions = []scheduling.ScheduledAction{{ID: "work", State: scheduling.StateProcessing, ExecuteAt: time.Now().Add(-time.Hour)}}
			case "unconfigured":
				want = 501
			case "shared sleep":
				f.sleep.Sleeping = true
			case "shared wake":
				f.sleep.CanWake = true
			case "sleep read error":
				f.sleepErr, want = errors.New("sleep read failed"), 500
			}
			status, got := gatewayRequest(t, router, actor, token, "application/json", `{"action":"chapel_pray","params":{"blessing":"GOLD"}}`, nil)
			if status != want || f.executions != 0 || store.writes != 0 {
				t.Fatalf("guard bypass: %d %s", status, got)
			}
		})
	}
}

func TestChapelGatewayOutcomeAndReadRecovery(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		for _, failure := range []string{"", "query", "blessing"} {
			t.Run(fmt.Sprintf("%t/%s", repeat, failure), func(t *testing.T) {
				f, store, _, router := chapelGatewayRouter(t, true)
				wantBlessing, wantMessage := chapel.BlessingDrop, "Heroの「宝箱がほしい」という願い、私も一緒にお祈りしました。"
				if repeat {
					f.executionErr = fmt.Errorf("wrapped: %w", chapel.ErrAlreadyPrayed)
					f.blessing.ActiveBlessing = chapel.BlessingGold
					wantBlessing, wantMessage = chapel.BlessingGold, "もうお祈りは済んでいますよ。最初の願いを大切になさってくださいね。"
				}
				f.afterExecute = func() {
					f.char.Name = "Renamed after prayer"
					switch failure {
					case "query":
						f.queryErr = errors.New("private query")
					case "blessing":
						f.blessingErr = errors.New("private blessing")
					}
				}
				status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"chapel_pray","params":{"blessing":"DROP"}}`, nil)
				if repeat && failure == "blessing" {
					if status != 500 || f.log.writes != 0 {
						t.Fatalf("missing blessing: %d %+v", status, f.log.rows)
					}
					return
				}
				if status != 200 || f.executions != 1 {
					t.Fatalf("lost outcome: %d %s", status, got)
				}
				result := tavernResult[chapelBlessingResponse](t, got)
				if result.Blessing.ActiveBlessing != wantBlessing || result.Message != wantMessage || f.characterCalls != 2 {
					t.Fatalf("prayer: %+v reads=%d", result, f.characterCalls)
				}
				assertEcho(t, &f.log, status, got, echoCase{action: "chapel_pray", actor: "＠いのる>宝箱がほしい", reply: wantMessage})
				if failure == "" {
					if waitMS(t, got) == 0 {
						t.Fatal("public prayer released wait")
					}
					assertGatewayContext(t, got)
				} else {
					assertLoopRefreshFailure(t, got)
				}
				f.queryErr, f.blessingErr = nil, nil
				status, observed := navigationGET(t, router)
				data := decodeSceneData[ChapelSceneData](t, observed)
				if status != 200 || f.executions != 1 || store.writes != 0 || data.Blessing.ActiveBlessing != f.blessing.ActiveBlessing {
					t.Fatalf("GET recovery: %d %+v", status, observed)
				}
			})
		}
	}
	f, store, _, router := chapelGatewayRouter(t, true)
	f.blessingErr = errors.New("private blessing")
	status, observed := navigationGET(t, router)
	if status != 500 || observed.Scene.Data != nil || f.executions != 0 || store.writes != 0 {
		t.Fatalf("partial scene on read error: %d %+v", status, observed)
	}
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{chapel.ErrInvalidBlessing, 400, "CHAPEL_INVALID_BLESSING"},
		{chapel.ErrInvalidCharacterID, 400, "CHAPEL_INVALID_CHARACTER_ID"},
		{errors.New("private write failure"), 500, "EXECUTION_FAILED"},
		{context.Canceled, 500, "EXECUTION_FAILED"},
	} {
		f, _, _, router := chapelGatewayRouter(t, true)
		f.executionErr = fmt.Errorf("wrapped: %w", tc.err)
		status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"chapel_pray","params":{"blessing":"GOLD"}}`, nil)
		if status != tc.status || f.executions != 1 {
			t.Fatalf("error mapping: %d %s", status, got)
		}
		assertGatewayError(t, got, tc.code)
		if status == 500 && (got["context"] != nil || strings.Contains(string(got["error"]), "private")) {
			t.Fatalf("unknown outcome refreshed/leaked: %s", got)
		}
	}
}
