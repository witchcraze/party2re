package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/bank"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

func actionWaitRouter(t *testing.T, destination string) (*bankGatewayFixture, timer.Service, http.Handler) {
	t.Helper()
	return actionWaitRouterWith(t, destination, timertest.NewMemoryService(), playercontext.DefaultActionWait)
}

func actionWaitRouterWith(t *testing.T, destination string, timers timer.Service, wait time.Duration, opts ...Option) (*bankGatewayFixture, timer.Service, http.Handler) {
	t.Helper()
	f := newBankGatewayFixture(t)
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: destination}}
	pc := contexttest.NewService(f.gatewayFixture, timers,
		testNavigation(store, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "bank", Parent: "town"}),
		playercontext.WithActionWait(timers, wait))
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
		append([]Option{WithBank(&bankSceneService{BankService: f, service: f.service}), WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture }}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return f, timers, h.Router()
}

func actionErrorCode(t *testing.T, raw map[string]json.RawMessage) string {
	t.Helper()
	var detail ErrorDetail
	if err := json.Unmarshal(raw["error"], &detail); err != nil {
		t.Fatal(err)
	}
	return detail.Code
}

func waitMS(t *testing.T, raw map[string]json.RawMessage) int64 {
	t.Helper()
	var observation PlayerContextResponse
	if err := json.Unmarshal(raw["context"], &observation); err != nil {
		t.Fatal(err)
	}
	return observation.Character.ActionWaitMS
}

const depositOne = `{"action":"bank_deposit","params":{"amount":1}}`

func TestSuccessfulCommandStartsActionWaitThatBlocksEveryAction(t *testing.T) {
	f, timers, router := actionWaitRouter(t, "bank")
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", depositOne, nil)
	if status != 200 {
		t.Fatalf("first deposit: %d %s", status, raw["error"])
	}
	if ms := waitMS(t, raw); ms <= 0 || ms > playercontext.DefaultActionWait.Milliseconds() {
		t.Fatalf("refreshed context action_wait_ms = %d", ms)
	}
	for _, body := range []string{depositOne, `{"action":"scene_back","params":{}}`} {
		status, raw = gatewayRequest(t, router, "hero", "session", "application/json", body, nil)
		if status != http.StatusConflict || actionErrorCode(t, raw) != "ACTION_WAIT" {
			t.Fatalf("%s during wait: %d %s", body, status, raw["error"])
		}
	}
	if f.depositCalls != 1 {
		t.Fatalf("a waiting command reached the service: %d calls", f.depositCalls)
	}
	if err := timers.ReleaseLock(context.Background(), timer.CategoryActionWait, "hero"); err != nil {
		t.Fatal(err)
	}
	if status, raw = gatewayRequest(t, router, "hero", "session", "application/json", depositOne, nil); status != 200 || f.depositCalls != 2 {
		t.Fatalf("after the wait: %d %s", status, raw["error"])
	}
}

func TestRejectedCommandAndMoveActionWait(t *testing.T) {
	f, timers, router := actionWaitRouter(t, "town")
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", depositOne, nil); status != 409 || actionErrorCode(t, raw) != "ACTION_UNAVAILABLE" || waitMS(t, raw) != 0 || f.depositCalls != 0 {
		t.Fatalf("deposit from town: %d %s (calls %d)", status, raw["error"], f.depositCalls)
	}
	// Rejected move never starts the wait.
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_enter","params":{"destination":"invented"}}`, nil); status != 400 || waitMS(t, raw) != 0 {
		t.Fatalf("rejected scene_enter: %d %s", status, raw["error"])
	}
	// Successful move to bank starts the wait and blocks immediate deposit.
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_enter","params":{"destination":"bank"}}`, nil); status != 200 || waitMS(t, raw) <= 0 {
		t.Fatalf("scene_enter bank must start wait: %d wait=%d %s", status, waitMS(t, raw), raw["error"])
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", depositOne, nil); status != http.StatusConflict || actionErrorCode(t, raw) != "ACTION_WAIT" || f.depositCalls != 0 {
		t.Fatalf("deposit during move wait: %d %s (calls %d)", status, raw["error"], f.depositCalls)
	}
	if err := timers.ReleaseLock(context.Background(), timer.CategoryActionWait, "hero"); err != nil {
		t.Fatal(err)
	}
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":999999}}`, nil)
	if status < 400 || status >= 500 || actionErrorCode(t, raw) == "ACTION_WAIT" {
		t.Fatalf("expected a known service rejection, got %d %s", status, raw["error"])
	}
	if remaining, err := timers.GetRemainingLock(context.Background(), timer.CategoryActionWait, "hero"); err != nil || remaining != 0 {
		t.Fatalf("rejection started a wait: %v %v", remaining, err)
	}
	if status, raw = gatewayRequest(t, router, "hero", "session", "application/json", depositOne, nil); status != 200 || f.depositCalls != 2 {
		t.Fatalf("deposit after rejection: %d %s (calls %d)", status, raw["error"], f.depositCalls)
	}
}

func TestNavigationActionWaitMatrix(t *testing.T) {
	f := newBankGatewayFixture(t)
	timers := timertest.NewMemoryService()
	store := &gatewayNavigationStore{}
	anyAvailable := func(context.Context, string, string) (bool, error) { return true, nil }
	ownedHome := func(_ context.Context, actorID, target string) (bool, error) { return actorID == target, nil }
	scenes := []playercontext.SceneDefinition{
		{ID: "town", Pageable: true},
		{ID: "bank", Parent: "town"},
		{ID: "oracle", Parent: "town"},
		{ID: "blackmarket", Parent: "oracle", ParentOnly: true, Pageable: true},
		{ID: "shop_item", Parent: "town", SubjectKind: "item", Pageable: true, SubjectAvailable: anyAvailable},
		{ID: "secretshop", Parent: "shop_item", ParentOnly: true, SubjectKind: "item", Pageable: true, SubjectAvailable: anyAvailable},
		{ID: "shop_weapon", Parent: "town", SubjectKind: "item", Pageable: true, SubjectAvailable: anyAvailable},
		{ID: "join_guild", Parent: "town", SubjectKind: "guild", Pageable: true, SubjectAvailable: anyAvailable},
		{ID: "guild", Parent: "town"},
		{ID: "quest", Parent: "town", SubjectKind: "party", Pageable: true, SubjectAvailable: anyAvailable},
		{ID: "spectate", Parent: "quest", SubjectKind: "room", Confined: true, ObserveSubject: func(context.Context, string, string) (any, error) { return struct{}{}, nil },
			AdmitSubject: func(context.Context, string, string) error { return nil }},
		{ID: "replay", Parent: "quest", Pageable: true},
		{ID: "casino", Parent: "town", SubjectKind: "room", Pageable: true, SubjectAvailable: anyAvailable},
		{ID: "town1", Parent: "town", SubjectKind: "store", SubjectAvailable: anyAvailable},
		{ID: "home", Parent: "town", SubjectKind: "home", SubjectAvailable: anyAvailable, SubjectOwned: ownedHome},
		{ID: "home_collection", Parent: "home", InheritsSubject: true},
		{ID: "home_monster_book", Parent: "home", InheritsSubject: true},
		{ID: "home_job_master", Parent: "home", InheritsSubject: true},
		{ID: "home_profile", Parent: "home", InheritsSubject: true},
		{ID: "home_adventure_record", Parent: "home", InheritsSubject: true},
		{ID: "home_custom_skill", Parent: "home", OwnedParentOnly: true},
		{ID: "home_image", Parent: "home", OwnedParentOnly: true},
		{ID: "home_inbox", Parent: "home", OwnedParentOnly: true, Pageable: true, CursorPageable: true},
		{ID: "home_outbox", Parent: "home", OwnedParentOnly: true, Pageable: true, CursorPageable: true},
		{ID: "home_notices", Parent: "home", OwnedParentOnly: true, Pageable: true, CursorPageable: true},
	}
	pc := contexttest.NewService(f.gatewayFixture, timers,
		testNavigation(store, scenes...),
		playercontext.WithEntryEffects(playercontext.EntryEffects{OpenOwnRecord: func(context.Context, string, string) (any, error) {
			return adventure.RecordEntryResult{NewlyUnlocked: []string{}}, nil
		}}),
		playercontext.WithActionWait(timers, playercontext.DefaultActionWait), playercontext.WithCharacterNames(fakeCharacterNames{"Hero": "hero", "Other": "other"}))
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
		WithBank(&bankSceneService{BankService: f, service: f.service}),
		WithPlayerContext(pc),
		func(h *Handler) {
			h.homes = f.gatewayFixture
		})
	if err != nil {
		t.Fatal(err)
	}
	for id, a := range h.sceneAdapters {
		a.read = func(context.Context, playercontext.Result) (any, error) { return nil, nil }
		a.present = nil
		a.place = nil
		h.sceneAdapters[id] = a
	}
	router := h.Router()
	postAction := func(t *testing.T, body string) (int, map[string]json.RawMessage) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/characters/hero/actions", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer session")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var out map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("status=%d body=%s: %v", w.Code, w.Body.String(), err)
		}
		return w.Code, out
	}

	type navCase struct {
		name     string
		start    playercontext.Selection
		body     string
		wantWait bool
	}
	cases := []navCase{
		// Facility, town, town hub, home, guild, hidden shops (auto_reload -> waits).
		{"enter facility", playercontext.Selection{Destination: "town"}, `{"action":"scene_enter","params":{"destination":"bank"}}`, true},
		{"enter town1", playercontext.Selection{Destination: "town"}, `{"action":"scene_enter","params":{"destination":"town1"}}`, true},
		{"enter town hub", playercontext.Selection{Destination: "bank"}, `{"action":"scene_enter","params":{"destination":"town"}}`, true},
		{"enter own home", playercontext.Selection{Destination: "town"}, `{"action":"scene_enter","params":{"destination":"home"}}`, true},
		{"enter own home while already home", playercontext.Selection{Destination: "home"}, `{"action":"scene_enter","params":{"destination":"home"}}`, true},
		{"enter guild", playercontext.Selection{Destination: "town"}, `{"action":"scene_enter","params":{"destination":"guild"}}`, true},
		{"enter guild while already in guild", playercontext.Selection{Destination: "guild"}, `{"action":"scene_enter","params":{"destination":"guild"}}`, true},
		{"enter blackmarket from oracle", playercontext.Selection{Destination: "oracle"}, `{"action":"scene_enter","params":{"destination":"blackmarket"}}`, true},
		{"enter secretshop from shop_item", playercontext.Selection{Destination: "shop_item"}, `{"action":"scene_enter","params":{"destination":"secretshop"}}`, true},
		{"enter town1 from store inside town1", playercontext.Selection{Destination: "town1", Subject: playercontext.Subject{Kind: "store", ID: "s1"}}, `{"action":"scene_enter","params":{"destination":"town1"}}`, true},
		{"scene_home own", playercontext.Selection{Destination: "town"}, `{"action":"scene_home","params":{"owner_name":"Hero"}}`, true},
		{"scene_home visited", playercontext.Selection{Destination: "town"}, `{"action":"scene_home","params":{"owner_name":"Other"}}`, true},

		// Home child views that call auto_reload -> waits.
		{"enter home_collection", playercontext.Selection{Destination: "home"}, `{"action":"scene_enter","params":{"destination":"home_collection"}}`, true},
		{"re-enter home_collection from visited home", playercontext.Selection{Destination: "home_collection", Subject: playercontext.Subject{Kind: "home", ID: "other"}}, `{"action":"scene_enter","params":{"destination":"home_collection"}}`, true},
		{"enter home_job_master", playercontext.Selection{Destination: "home"}, `{"action":"scene_enter","params":{"destination":"home_job_master"}}`, true},
		{"enter home_profile", playercontext.Selection{Destination: "home"}, `{"action":"scene_enter","params":{"destination":"home_profile"}}`, true},
		{"enter home_adventure_record", playercontext.Selection{Destination: "home"}, `{"action":"scene_enter","params":{"destination":"home_adventure_record"}}`, true},
		{"enter home_custom_skill", playercontext.Selection{Destination: "home"}, `{"action":"scene_enter","params":{"destination":"home_custom_skill"}}`, true},
		{"enter home_image", playercontext.Selection{Destination: "home"}, `{"action":"scene_enter","params":{"destination":"home_image"}}`, true},

		// Home non-auto_reload views, Replay, same-place, paging -> no wait.
		{"enter home_monster_book", playercontext.Selection{Destination: "home"}, `{"action":"scene_enter","params":{"destination":"home_monster_book"}}`, false},
		{"enter home_inbox", playercontext.Selection{Destination: "home"}, `{"action":"scene_enter","params":{"destination":"home_inbox"}}`, false},
		{"enter home_outbox", playercontext.Selection{Destination: "home"}, `{"action":"scene_enter","params":{"destination":"home_outbox"}}`, false},
		{"enter home_notices", playercontext.Selection{Destination: "home"}, `{"action":"scene_enter","params":{"destination":"home_notices"}}`, false},
		{"enter replay", playercontext.Selection{Destination: "quest"}, `{"action":"scene_enter","params":{"destination":"replay"}}`, false},
		{"enter same facility", playercontext.Selection{Destination: "bank"}, `{"action":"scene_enter","params":{"destination":"bank"}}`, false},
		{"enter same town", playercontext.Selection{Destination: "town1"}, `{"action":"scene_enter","params":{"destination":"town1"}}`, false},
		{"enter same shop with item selected", playercontext.Selection{Destination: "shop_weapon", Subject: playercontext.Subject{Kind: "item", ID: "w1"}}, `{"action":"scene_enter","params":{"destination":"shop_weapon"}}`, false},
		{"scene_page town", playercontext.Selection{Destination: "town"}, `{"action":"scene_page","params":{"destination":"town","offset":20,"limit":20}}`, false},
		{"scene_page shop", playercontext.Selection{Destination: "shop_weapon"}, `{"action":"scene_page","params":{"destination":"shop_weapon","offset":20,"limit":20}}`, false},

		// Every scene_select target_kind -> no wait.
		{"select item in shop", playercontext.Selection{Destination: "shop_weapon"}, `{"action":"scene_select","params":{"target_kind":"item","target_id":"w1"}}`, false},
		{"select item in secretshop", playercontext.Selection{Destination: "secretshop"}, `{"action":"scene_select","params":{"target_kind":"item","target_id":"s1"}}`, false},
		{"select guild in join_guild", playercontext.Selection{Destination: "join_guild"}, `{"action":"scene_select","params":{"target_kind":"guild","target_id":"g1"}}`, false},
		{"select party in quest", playercontext.Selection{Destination: "quest"}, `{"action":"scene_select","params":{"target_kind":"party","target_id":"p1"}}`, false},
		{"select room in casino", playercontext.Selection{Destination: "casino"}, `{"action":"scene_select","params":{"target_kind":"room","target_id":"r1"}}`, false},
		{"select store in town1 (＠はいる)", playercontext.Selection{Destination: "town1"}, `{"action":"scene_select","params":{"target_kind":"store","target_id":"st1"}}`, false},

		// Every scene_back parent and subject deselection.
		{"back facility to town", playercontext.Selection{Destination: "bank"}, `{"action":"scene_back","params":{}}`, true},
		{"back town1 to town", playercontext.Selection{Destination: "town1"}, `{"action":"scene_back","params":{}}`, true},
		{"back own home to town", playercontext.Selection{Destination: "home"}, `{"action":"scene_back","params":{}}`, true},
		{"back guild to town", playercontext.Selection{Destination: "guild"}, `{"action":"scene_back","params":{}}`, true},
		{"back blackmarket to oracle", playercontext.Selection{Destination: "blackmarket"}, `{"action":"scene_back","params":{}}`, true},
		{"back secretshop to shop_item", playercontext.Selection{Destination: "secretshop"}, `{"action":"scene_back","params":{}}`, true},
		{"back spectate to quest (＠にげる)", playercontext.Selection{Destination: "spectate", Subject: playercontext.Subject{Kind: "room", ID: "r1"}}, `{"action":"scene_back","params":{}}`, true},
		{"back visited home to own home", playercontext.Selection{Destination: "home", Subject: playercontext.Subject{Kind: "home", ID: "other"}}, `{"action":"scene_back","params":{}}`, true},
		{"back store to town1", playercontext.Selection{Destination: "town1", Subject: playercontext.Subject{Kind: "store", ID: "st1"}}, `{"action":"scene_back","params":{}}`, true},
		{"back home_collection own to home", playercontext.Selection{Destination: "home_collection"}, `{"action":"scene_back","params":{}}`, false},
		{"back home_collection visited to home", playercontext.Selection{Destination: "home_collection", Subject: playercontext.Subject{Kind: "home", ID: "other"}}, `{"action":"scene_back","params":{}}`, false},
		{"back home_job_master to home", playercontext.Selection{Destination: "home_job_master"}, `{"action":"scene_back","params":{}}`, false},
		{"back home_profile to home", playercontext.Selection{Destination: "home_profile"}, `{"action":"scene_back","params":{}}`, false},
		{"back home_adventure_record to home", playercontext.Selection{Destination: "home_adventure_record"}, `{"action":"scene_back","params":{}}`, false},
		{"back home_custom_skill to home", playercontext.Selection{Destination: "home_custom_skill"}, `{"action":"scene_back","params":{}}`, false},
		{"back home_image to home", playercontext.Selection{Destination: "home_image"}, `{"action":"scene_back","params":{}}`, false},
		{"back home_monster_book to home", playercontext.Selection{Destination: "home_monster_book"}, `{"action":"scene_back","params":{}}`, false},
		{"back home_inbox to home", playercontext.Selection{Destination: "home_inbox"}, `{"action":"scene_back","params":{}}`, false},
		{"back home_outbox to home", playercontext.Selection{Destination: "home_outbox"}, `{"action":"scene_back","params":{}}`, false},
		{"back home_notices to home", playercontext.Selection{Destination: "home_notices"}, `{"action":"scene_back","params":{}}`, false},
		{"back replay to quest", playercontext.Selection{Destination: "replay"}, `{"action":"scene_back","params":{}}`, false},
		{"back deselect shop item", playercontext.Selection{Destination: "shop_weapon", Subject: playercontext.Subject{Kind: "item", ID: "w1"}}, `{"action":"scene_back","params":{}}`, false},
		{"back deselect secretshop item", playercontext.Selection{Destination: "secretshop", Subject: playercontext.Subject{Kind: "item", ID: "s1"}}, `{"action":"scene_back","params":{}}`, false},
		{"back deselect guild", playercontext.Selection{Destination: "join_guild", Subject: playercontext.Subject{Kind: "guild", ID: "g1"}}, `{"action":"scene_back","params":{}}`, false},
		{"back deselect party", playercontext.Selection{Destination: "quest", Subject: playercontext.Subject{Kind: "party", ID: "p1"}}, `{"action":"scene_back","params":{}}`, false},
		{"back deselect casino room", playercontext.Selection{Destination: "casino", Subject: playercontext.Subject{Kind: "room", ID: "r1"}}, `{"action":"scene_back","params":{}}`, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := timers.ReleaseLock(context.Background(), timer.CategoryActionWait, "hero"); err != nil {
				t.Fatal(err)
			}
			store.selection = tc.start
			status, raw := postAction(t, tc.body)
			if status != http.StatusOK {
				t.Fatalf("status=%d err=%s", status, raw["error"])
			}
			remaining, err := timers.GetRemainingLock(context.Background(), timer.CategoryActionWait, "hero")
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantWait && remaining <= 0 {
				t.Fatalf("expected action wait to start, got remaining=%v", remaining)
			}
			if !tc.wantWait && remaining != 0 {
				t.Fatalf("expected no action wait, got remaining=%v", remaining)
			}
			if tc.wantWait {
				// While wait runs, every navigation move is rejected with ACTION_WAIT.
				s2, raw2 := postAction(t, `{"action":"scene_enter","params":{"destination":"bank"}}`)
				if s2 != http.StatusConflict || actionErrorCode(t, raw2) != "ACTION_WAIT" {
					t.Fatalf("move during wait: %d %s", s2, raw2["error"])
				}
			}
		})
	}

	t.Run("rejected moves never start wait", func(t *testing.T) {
		rejected := []struct {
			start playercontext.Selection
			body  string
		}{
			{playercontext.Selection{Destination: "town"}, `{"action":"scene_enter","params":{"destination":"blackmarket"}}`},
			{playercontext.Selection{Destination: "town"}, `{"action":"scene_home","params":{"owner_name":""}}`},
			{playercontext.Selection{Destination: "town"}, `{"action":"scene_back","params":{}}`},
			{playercontext.Selection{Destination: "shop_weapon"}, `{"action":"scene_select","params":{"target_kind":"store","target_id":"st1"}}`},
		}
		for _, tc := range rejected {
			if err := timers.ReleaseLock(context.Background(), timer.CategoryActionWait, "hero"); err != nil {
				t.Fatal(err)
			}
			store.selection = tc.start
			status, raw := postAction(t, tc.body)
			if status < 400 || status >= 500 {
				t.Fatalf("%s: expected 4xx, got %d %s", tc.body, status, raw["error"])
			}
			if remaining, err := timers.GetRemainingLock(context.Background(), timer.CategoryActionWait, "hero"); err != nil || remaining != 0 {
				t.Fatalf("%s started a wait: %v %v", tc.body, remaining, err)
			}
		}
	})

	t.Run("moves during active wait are rejected with ACTION_WAIT", func(t *testing.T) {
		if err := timers.SetLock(context.Background(), timer.CategoryActionWait, "hero", time.Minute); err != nil {
			t.Fatal(err)
		}
		store.selection = playercontext.Selection{Destination: "shop_weapon"}
		for _, body := range []string{
			`{"action":"scene_enter","params":{"destination":"bank"}}`,
			`{"action":"scene_home","params":{"owner_name":"Hero"}}`,
			`{"action":"scene_select","params":{"target_kind":"item","target_id":"w1"}}`,
			`{"action":"scene_page","params":{"destination":"shop_weapon","offset":20,"limit":20}}`,
			`{"action":"scene_back","params":{}}`,
		} {
			status, raw := postAction(t, body)
			if status != http.StatusConflict || actionErrorCode(t, raw) != "ACTION_WAIT" {
				t.Fatalf("%s during wait: %d %s", body, status, raw["error"])
			}
		}
	})
}

func TestActionWaitIsReadOnlyForGET(t *testing.T) {
	_, timers, router := actionWaitRouter(t, "bank")
	if err := timers.SetLock(context.Background(), timer.CategoryActionWait, "hero", time.Minute); err != nil {
		t.Fatal(err)
	}
	status, observation := navigationGET(t, router)
	if status != 200 || observation.Character.ActionWaitMS <= 0 {
		t.Fatalf("GET during wait: %d %+v", status, observation.Character)
	}
	waits := make(map[string]bool)
	for _, a := range observation.AvailableActions {
		waits[a.Action] = a.Waits
	}
	for action, want := range map[string]bool{"bank_deposit": true, "scene_back": true, "place_say": false, "presence_refresh": false} {
		if got, offered := waits[action]; !offered || got != want {
			t.Errorf("%s during the wait: offered %v, waits %v, want %v", action, offered, got, want)
		}
	}
	if remaining, _ := timers.GetRemainingLock(context.Background(), timer.CategoryActionWait, "hero"); remaining <= 30*time.Second {
		t.Fatalf("GET changed the wait: %v", remaining)
	}
}

// Real Valkey: SET NX EX claim, rejection during the wait, release on a
// rejected command and expiry, across sequential commands.
func TestActionWaitWithRealValkey(t *testing.T) {
	client := testutil.OpenValkey(t)
	timers := timer.NewService(client)
	ctx := context.Background()
	if err := timers.ReleaseLock(ctx, timer.CategoryActionWait, "hero"); err != nil {
		t.Fatalf("reset action_wait lock hero: %v", err)
	}
	t.Cleanup(func() {
		if err := timers.ReleaseLock(context.Background(), timer.CategoryActionWait, "hero"); err != nil {
			t.Errorf("cleanup ReleaseLock action_wait hero: %v", err)
		}
	})
	f, _, router := actionWaitRouterWith(t, "bank", timers, time.Second)

	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":999999}}`, nil)
	if status < 400 || status >= 500 || actionErrorCode(t, raw) == "ACTION_WAIT" {
		t.Fatalf("expected a service rejection: %d %s", status, raw["error"])
	}
	if status, raw = gatewayRequest(t, router, "hero", "session", "application/json", depositOne, nil); status != 200 {
		t.Fatalf("a rejected command must release its claim: %d %s", status, raw["error"])
	}
	if status, raw = gatewayRequest(t, router, "hero", "session", "application/json", depositOne, nil); status != http.StatusConflict || actionErrorCode(t, raw) != "ACTION_WAIT" {
		t.Fatalf("during the wait: %d %s", status, raw["error"])
	}
	time.Sleep(1200 * time.Millisecond)
	if status, raw = gatewayRequest(t, router, "hero", "session", "application/json", depositOne, nil); status != 200 || f.depositCalls != 3 {
		t.Fatalf("after expiry: %d %s (calls %d)", status, raw["error"], f.depositCalls)
	}
}

type failingWaitTimer struct {
	timer.Service
	tryOK  bool
	tryErr error
}

func (t failingWaitTimer) TryLockWithToken(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error) {
	if category == timer.CategoryActionWait {
		if t.tryErr != nil {
			return false, t.tryErr
		}
		return t.tryOK, nil
	}
	return t.Service.TryLockWithToken(ctx, category, targetID, token, duration)
}

func TestGatewayActionWaitUnknownOutcomeFailedClaimTokenOwnershipAndConcurrency(t *testing.T) {
	ctx := context.Background()

	t.Run("unknown execution error releases wait claim", func(t *testing.T) {
		f, timers, router := actionWaitRouter(t, "bank")
		f.repositoryErr = errors.New("unexpected bank write failure")
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", depositOne, nil)
		if status != http.StatusInternalServerError || actionErrorCode(t, raw) != "EXECUTION_FAILED" {
			t.Fatalf("unexpected status=%d err=%s", status, raw["error"])
		}
		if rem, err := timers.GetRemainingLock(ctx, timer.CategoryActionWait, "hero"); err != nil || rem != 0 {
			t.Fatalf("unknown outcome kept wait claim: rem=%v err=%v", rem, err)
		}
	})

	t.Run("failed claim returns ACTION_WAIT and claim store error returns ACTION_PREFLIGHT_FAILED", func(t *testing.T) {
		base := timertest.NewMemoryService()
		f, _, router := actionWaitRouterWith(t, "bank", failingWaitTimer{Service: base, tryOK: false}, playercontext.DefaultActionWait)
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", depositOne, nil)
		if status != http.StatusConflict || actionErrorCode(t, raw) != "ACTION_WAIT" || f.depositCalls != 0 {
			t.Fatalf("lost claim: status=%d calls=%d err=%s", status, f.depositCalls, raw["error"])
		}

		f2, _, router2 := actionWaitRouterWith(t, "bank", failingWaitTimer{Service: base, tryErr: errors.New("valkey down")}, playercontext.DefaultActionWait)
		status, raw = gatewayRequest(t, router2, "hero", "session", "application/json", depositOne, nil)
		if status != http.StatusInternalServerError || actionErrorCode(t, raw) != "ACTION_PREFLIGHT_FAILED" || f2.depositCalls != 0 {
			t.Fatalf("claim error: status=%d calls=%d err=%s", status, f2.depositCalls, raw["error"])
		}
	})

	t.Run("token ownership preserves superseding wait when failing command releases", func(t *testing.T) {
		f, timers, router := actionWaitRouter(t, "bank")
		f.repositoryErr = errors.New("boom")
		f.afterExecute = func() {
			imposer := playercontext.NewActionWaitImposer(timers, time.Minute)
			if err := imposer.ImposeActionWaitUntil(ctx, "hero", time.Now().Add(time.Minute)); err != nil {
				t.Errorf("impose: %v", err)
			}
		}
		status, _ := gatewayRequest(t, router, "hero", "session", "application/json", depositOne, nil)
		if status != http.StatusInternalServerError {
			t.Fatalf("status=%d, want 500", status)
		}
		if rem, err := timers.GetRemainingLock(ctx, timer.CategoryActionWait, "hero"); err != nil || rem <= 0 {
			t.Fatalf("failing command released superseding lock: rem=%v err=%v", rem, err)
		}
	})

	t.Run("concurrent gateway commands race on atomic claim and admit one", func(t *testing.T) {
		f := &concurrentWaitFixture{char: corecharacter.Character{ID: "hero", PlayerID: "owner", Name: "Hero", Money: 100, Stats: corecharacter.Stats{HP: 50}}}
		timers := timertest.NewMemoryService()
		pc := contexttest.NewService(f, timers,
			testNavigation(f, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "bank", Parent: "town"}),
			playercontext.WithActionWait(timers, playercontext.DefaultActionWait))
		h, err := NewTestHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithBank(f), WithPlayerContext(pc))
		if err != nil {
			t.Fatal(err)
		}
		router := h.Router()
		var wins, waits atomic.Int32
		fns := make([]func() error, 12)
		for i := range fns {
			fns[i] = func() error {
				r := httptest.NewRequest(http.MethodPost, "/api/v1/characters/hero/actions", strings.NewReader(depositOne))
				r.Header.Set("Authorization", "Bearer session")
				r.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				switch w.Code {
				case http.StatusOK:
					wins.Add(1)
				case http.StatusConflict:
					var raw map[string]json.RawMessage
					if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
						return err
					}
					if actionErrorCode(t, raw) != "ACTION_WAIT" {
						return errors.New("unexpected conflict code: " + actionErrorCode(t, raw))
					}
					waits.Add(1)
				default:
					return errors.New("unexpected status: " + http.StatusText(w.Code))
				}
				return nil
			}
		}
		for _, err := range testutil.RunRace(fns...) {
			if err != nil {
				t.Fatal(err)
			}
		}
		if wins.Load() != 1 || waits.Load() != 11 || f.deposits.Load() != 1 {
			t.Fatalf("wins=%d waits=%d depositCalls=%d, want 1/11/1", wins.Load(), waits.Load(), f.deposits.Load())
		}
	})
}

type concurrentWaitFixture struct {
	PlayerService
	CharacterService
	BankService
	char     corecharacter.Character
	deposits atomic.Int32
}

func (f *concurrentWaitFixture) Authenticate(context.Context, string) (coreplayer.Player, error) {
	return coreplayer.Player{ID: "owner"}, nil
}
func (f *concurrentWaitFixture) Get(context.Context, string) (corecharacter.Character, error) {
	return f.char, nil
}
func (f *concurrentWaitFixture) FindByID(context.Context, string) (corecharacter.Character, error) {
	return f.char, nil
}
func (f *concurrentWaitFixture) GetProfile(context.Context, string) (character.ProfileView, error) {
	return character.ProfileView{Character: f.char, Profile: character.Profile{AvatarURL: "avatar"}}, nil
}
func (f *concurrentWaitFixture) GetState(context.Context, string) (bank.State, error) {
	return bank.State{}, nil
}
func (f *concurrentWaitFixture) Deposit(_ context.Context, actorID string, amount int64) (bank.DepositResult, error) {
	f.deposits.Add(1)
	return bank.DepositResult{CharacterID: actorID, Money: f.char.Money - int(amount), Deposit: amount, Amount: amount}, nil
}
func (*concurrentWaitFixture) Load(context.Context, string) (playercontext.Selection, error) {
	return playercontext.Selection{Destination: "bank"}, nil
}
func (*concurrentWaitFixture) Save(context.Context, string, playercontext.Selection) error {
	return nil
}
