package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/theme"
)

// activityTx stands in for the root transaction: a commit records the pending save.
type activityTx struct {
	saves []string
	err   error
}

func (a *activityTx) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	if err := fn(ctx); err != nil {
		return err
	}
	if pending := character.PendingActivity(ctx); pending != nil {
		if a.err != nil {
			return a.err
		}
		a.saves = append(a.saves, pending.CharacterID)
		pending.MarkSaved()
	}
	return nil
}

func (*activityTx) LastSave(context.Context, string) (time.Time, error) { return time.Time{}, nil }

func (a *activityTx) option(t *testing.T) Option {
	t.Helper()
	svc, err := character.NewActivityService(a, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	return WithActivity(svc)
}

// Legacy party.cgi saves after every rendered page, $mes rejections included;
// requests that never reach the game, and failed ones, do not save.
func TestActionGatewayRecordsGameplaySave(t *testing.T) {
	const deposit = `{"action":"bank_deposit","params":{"amount":1}}`
	for _, tt := range []struct {
		name, path, token, body string
		setup                   func(*gatewayFixture)
		status, saves           int
	}{
		{name: "success", path: "hero", token: "session", body: deposit, status: 200, saves: 1},
		{name: "refresh failure keeps the save", path: "hero", token: "session", body: deposit, setup: func(f *gatewayFixture) { f.profileErr = errors.New("down") }, status: 200, saves: 1},
		{name: "domain rejection", path: "hero", token: "session", body: deposit, setup: func(f *gatewayFixture) { f.executionErr = gatewayRejected }, status: 422, saves: 1},
		{name: "unavailable action", path: "hero", token: "session", body: deposit, setup: func(f *gatewayFixture) { f.sleep = home.SleepStatus{Sleeping: true, RemainingSeconds: 60} }, status: 409, saves: 1},
		{name: "unknown outcome", path: "hero", token: "session", body: deposit, setup: func(f *gatewayFixture) { f.executionErr = errors.New("storage down") }, status: 500},
		{name: "preflight failure", path: "hero", token: "session", body: deposit, setup: func(f *gatewayFixture) { f.characterErr = errors.New("storage down") }, status: 500},
		{name: "invalid params", path: "hero", token: "session", body: `{"action":"bank_deposit","params":{"amount":"x"}}`, status: 400},
		{name: "unknown action", path: "hero", token: "session", body: `{"action":"nope","params":{}}`, status: 404},
		{name: "unauthenticated", path: "hero", token: "bad", body: deposit, status: 401},
		{name: "another player's character", path: "other", token: "session", body: deposit, status: 403},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, activity := newGatewayFixture(t), &activityTx{}
			if tt.setup != nil {
				tt.setup(f)
			}
			router := f.router("bank_deposit", timertest.NewMemoryService(), activity.option(t))
			status, got := gatewayRequest(t, router, tt.path, tt.token, "application/json", tt.body, t.Context())
			if status != tt.status || len(activity.saves) != tt.saves {
				t.Fatalf("status %d, saves %v; want %d and %d: %s", status, activity.saves, tt.status, tt.saves, got)
			}
			if tt.saves == 1 && activity.saves[0] != "hero" {
				t.Fatalf("saved %v", activity.saves)
			}

			r := httptest.NewRequest(http.MethodGet, "/api/v1/characters/hero/context", nil)
			r.Header.Set("Authorization", "Bearer session")
			router.ServeHTTP(httptest.NewRecorder(), r)
			if len(activity.saves) != tt.saves {
				t.Fatal("GET context recorded a save")
			}
		})
	}
}

func TestActionGatewayReportsUnrecordedSaveAsUnknown(t *testing.T) {
	for _, executionErr := range []error{nil, gatewayRejected} {
		f, activity := newGatewayFixture(t), &activityTx{err: errors.New("clock storage down")}
		f.executionErr = executionErr
		var output bytes.Buffer
		status, got := gatewayRequest(t, f.router("bank_deposit", timertest.NewMemoryService(), activity.option(t), WithLogger(logging.NewJSON(&output, slog.LevelInfo))), "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":1}}`, t.Context())
		if status != http.StatusInternalServerError {
			t.Fatalf("status %d: %s", status, got)
		}
		assertGatewayError(t, got, "EXECUTION_FAILED")
		if !strings.Contains(output.String(), `"action":"bank_deposit"`) {
			t.Fatalf("log does not name the action: %s", &output)
		}
	}
}

// lib/profile.cgi:119-122 ends invalid input through &error, before write_user.
func TestInvalidProfileInputRecordsNoSave(t *testing.T) {
	for _, executionErr := range []error{character.ErrUnknownBioField, character.ErrBioValueTooLong, character.ErrBioValueInvalid} {
		f, activity := newGatewayFixture(t), &activityTx{}
		h := &Handler{logger: logging.Nop(), players: f, characters: f, homes: f, jobs: idleJobs{}, placeLog: idlePlaceLog{}, placeMembers: idlePlaceMembers{}, appearances: unadorned{}, statusHeader: plainStatusHeader{}, themes: theme.NewService(nil, false, nil), playerContext: contexttest.NewService(f, timertest.NewMemoryService(), StandingIn("town"))}
		activity.option(t)(h)
		status, detail := homeProfileRejection(executionErr)
		w := httptest.NewRecorder()
		h.writeActionRejection(w, httptest.NewRequest(http.MethodPost, "/", nil), "owner", "hero", "home_profile", status, detail)
		var body map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusBadRequest || len(activity.saves) != 0 {
			t.Fatalf("%v: status %d, saves %v", executionErr, w.Code, activity.saves)
		}
	}
}
