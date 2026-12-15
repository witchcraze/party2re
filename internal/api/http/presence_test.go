package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type fakePresence struct {
	rows    []character.PresenceSnapshot
	err     error
	entries []*string
}

func (f *fakePresence) Observe(context.Context) (character.PresenceObservation, error) {
	if f.err != nil {
		return character.PresenceObservation{}, f.err
	}
	return character.PresenceObservation{ObservedAt: time.Unix(1700000000, 0).UTC(), OnlineCount: len(f.rows), LoginLimit: character.LoginLimit, Characters: f.rows}, nil
}

func (f *fakePresence) Enter(_ context.Context, playerID, characterID string, message *string) error {
	if playerID != "owner" || characterID != "hero" {
		return errors.New("wrong actor")
	}
	f.entries = append(f.entries, message)
	return f.err
}

func getPresence(t *testing.T, opts ...Option) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	newGatewayFixture(t).router("rescue_request", timertest.NewMemoryService(), opts...).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/presence", nil))
	return w
}

func TestGetPresence(t *testing.T) {
	const text = `<img src=x onerror="alert(1)">' OR 1=1;--`
	w := getPresence(t, WithPresence(&fakePresence{rows: []character.PresenceSnapshot{{CharacterID: "c1", Name: "Hero", Color: "#ffffff", LoginMessage: text}}}))
	var got character.PresenceObservation
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s: %v", w.Code, w.Body, err)
	}
	if got.OnlineCount != 1 || got.LoginLimit != 999 || got.Characters[0].LoginMessage != text || strings.Contains(w.Body.String(), "<img") {
		t.Fatalf("text is not safe JSON data: %s", w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("presence is cacheable")
	}

	// An unreadable or unsafe list is an error, never an empty one.
	w = getPresence(t, WithPresence(&fakePresence{err: character.ErrUnsafePresenceData}))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "online_count") || strings.Contains(w.Body.String(), "presence") {
		t.Fatalf("failed observation: %d %s", w.Code, w.Body)
	}
	if w = getPresence(t); w.Code != http.StatusNotImplemented {
		t.Fatalf("unconfigured service: %d", w.Code)
	}
}

func TestPresenceEnterMessage(t *testing.T) {
	const combining = `がé 　,;<>&\"👋`
	for _, tc := range []struct {
		name, params string
		ok           bool
		want         string // "-" is an omitted message
	}{
		{"omitted", `{}`, true, "-"},
		{"cleared", `{"login_message":""}`, true, ""},
		{"verbatim", `{"login_message":"` + combining + `"}`, true, "がé 　,;<>&\"👋"},
		{"59 code points", `{"login_message":"` + strings.Repeat("あ", 59) + `"}`, true, strings.Repeat("あ", 59)},
		{"60 code points", `{"login_message":"` + strings.Repeat("あ", 60) + `"}`, true, strings.Repeat("あ", 60)},
		{"61 code points", `{"login_message":"` + strings.Repeat("あ", 61) + `"}`, false, ""},
		{"null", `{"login_message":null}`, false, ""},
		{"number", `{"login_message":1}`, false, ""},
		{"unknown parameter", `{"message":"x"}`, false, ""},
		{"line break", `{"login_message":"a\nb"}`, false, ""},
		{"line separator", `{"login_message":"a b"}`, false, ""},
		{"tab", `{"login_message":"a\tb"}`, false, ""},
		{"zero width", `{"login_message":"a​b"}`, false, ""},
		{"bidi override", `{"login_message":"a‮b"}`, false, ""},
		{"unpaired surrogate", `{"login_message":"a\ud800"}`, false, ""},
		{"invalid UTF-8", "{\"login_message\":\"a\xff\"}", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, presence, activity := newGatewayFixture(t), &fakePresence{}, &activityTx{}
			// Entry works in a state that stops ordinary commands, and changes none of it.
			f.char.Stats.HP = 0
			f.sleep = home.SleepStatus{Sleeping: true, RemainingSeconds: 60}
			router := f.router("rescue_request", timertest.NewMemoryService(), WithPresence(presence), activity.option(t))
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"presence_enter","params":`+tc.params+`}`, t.Context())
			if !tc.ok {
				if status != http.StatusBadRequest || len(presence.entries) != 0 || len(activity.saves) != 0 {
					t.Fatalf("%d %s: entries %d, saves %d", status, raw["error"], len(presence.entries), len(activity.saves))
				}
				return
			}
			if status != http.StatusOK || len(presence.entries) != 1 || len(activity.saves) != 1 {
				t.Fatalf("%d %s: entries %d, saves %d", status, raw["error"], len(presence.entries), len(activity.saves))
			}
			if got := presence.entries[0]; (got == nil) != (tc.want == "-") || (got != nil && *got != tc.want) {
				t.Fatalf("message = %v, want %q", got, tc.want)
			}
		})
	}
}

func TestPresenceEnterFailureIsUnknown(t *testing.T) {
	router := newGatewayFixture(t).router("rescue_request", timertest.NewMemoryService(), WithPresence(&fakePresence{err: errors.New("storage down")}))
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"presence_enter"}`, t.Context())
	if status != http.StatusInternalServerError || actionErrorCode(t, raw) != "EXECUTION_FAILED" {
		t.Fatalf("%d %s", status, raw["error"])
	}
}

func TestPresenceEnterWithoutServiceIsNotImplemented(t *testing.T) {
	router := newGatewayFixture(t).router("rescue_request", timertest.NewMemoryService(), WithPresence(nil))
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"presence_enter"}`, t.Context())
	if status != http.StatusNotImplemented || actionErrorCode(t, raw) != "ACTION_NOT_IMPLEMENTED" {
		t.Fatalf("%d %s", status, raw["error"])
	}
}

func TestPresenceEnterRejectsVanishedOrForeignCharacter(t *testing.T) {
	t.Parallel()
	for err, want := range map[error]int{
		character.ErrNotFound:    http.StatusNotFound,
		character.ErrForbidden:   http.StatusForbidden,
		errors.New("store down"): http.StatusInternalServerError,
	} {
		router := newGatewayFixture(t).router("rescue_request", timertest.NewMemoryService(), WithPresence(&fakePresence{err: err}))
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"presence_enter","params":{}}`, t.Context())
		if status != want {
			t.Errorf("%v: %d %s", err, status, raw["error"])
		}
	}
}
