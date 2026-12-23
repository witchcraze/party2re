package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

func TestSelectedScenesAndConnectedChoices(t *testing.T) {
	f, store, available := newGatewayFixture(t), &gatewayNavigationStore{}, true
	var readErr error
	router := navigationRouter(t, f, store, &available, &readErr)
	status, town := navigationGET(t, router)
	if status != 200 || town.Scene.Kind != "town" || town.Scene.Subject != nil {
		t.Fatalf("town: %d %+v", status, town.Scene)
	}
	if !slices.EqualFunc(town.AvailableActions, []string{"scene_enter", "npc_talk", "npc_inspect", "park_divinate"}, func(a ContextAction, id string) bool { return a.Action == id }) {
		t.Fatalf("unconnected or irrelevant commands offered: %+v", town.AvailableActions)
	}
	data := decodeSceneData[TownSceneData](t, town)
	if len(data.Destinations) != 2 || data.Page.Limit != 20 || data.Page.Mode != "offset" || data.Page.Next != nil {
		t.Fatalf("town collection: %+v", data)
	}
	store.selection = playercontext.Selection{Destination: "shop_weapon", Subject: playercontext.Subject{Kind: "item", ID: "weapon-01"}}
	status, selected := navigationGET(t, router)
	if status != 200 || selected.Scene.Kind != "subject" || selected.Scene.LocationID != "shop_weapon" || selected.Scene.Subject == nil || *selected.Scene.Subject != store.selection.Subject {
		t.Fatalf("selected: %d %+v", status, selected.Scene)
	}
	if got := actionIDs(selected.AvailableActions); !slices.Equal(got, []string{"scene_enter", "scene_back", "npc_talk", "npc_inspect", "shop_purchase"}) {
		t.Fatalf("detail choices: %v", got)
	}
	available = false
	status, missing := navigationGET(t, router)
	if status != 200 || missing.Scene.Kind != "selection_unavailable" || store.writes != 0 {
		t.Fatalf("missing: %d %+v", status, missing.Scene)
	}
	readErr = errors.New("required read failed")
	if status, _ := navigationGET(t, router); status != 500 {
		t.Fatalf("required read: %d", status)
	}
	store.selection = playercontext.Selection{Destination: "retired_facility"}
	status, missing = navigationGET(t, router)
	if status != 200 || missing.Scene.Kind != "selection_unavailable" || len(missing.AvailableActions) != 1 || missing.AvailableActions[0].Action != "scene_enter" || store.writes != 0 {
		t.Fatalf("removed registration has no safe parent: %d %+v", status, missing)
	}
}

func TestSceneCollectionPagingAndEmptyArrays(t *testing.T) {
	rows := make([]SceneDestination, 101)
	for i := range rows {
		rows[i] = SceneDestination{ID: fmt.Sprintf("destination-%03d", i)}
	}
	for _, tc := range []struct {
		name                          string
		offset, limit, wantLimit, cnt int
		next                          bool
	}{
		{name: "first default limit", offset: 0, limit: 0, wantLimit: 20, cnt: 20, next: true},
		{name: "first explicit limit", offset: 0, limit: 100, wantLimit: 100, cnt: 100, next: true},
		{name: "exactly full", offset: 81, limit: 20, wantLimit: 20, cnt: 20, next: false},
		{name: "last partial", offset: 100, limit: 100, wantLimit: 100, cnt: 1, next: false},
		{name: "past end", offset: 1000000, limit: 20, wantLimit: 20, cnt: 0, next: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, page := sliceScenePage(rows, playercontext.Selection{Destination: "town", Offset: tc.offset, Limit: tc.limit})
			if got == nil || len(got) != tc.cnt || page.Mode != "offset" || page.Offset != tc.offset || page.Limit != tc.wantLimit || (page.Next != nil) != tc.next {
				t.Fatalf("got %d rows, page %+v", len(got), page)
			}
			if tc.cnt > 0 && !slices.Equal(got, rows[tc.offset:tc.offset+tc.cnt]) {
				t.Fatalf("rows mismatch: got %+v", got)
			}
			if tc.next && (page.Next.Destination != "town" || page.Next.Offset != tc.offset+tc.cnt || page.Next.Limit != tc.wantLimit) {
				t.Fatalf("next: %+v", page.Next)
			}
		})
	}
	if got, page := sliceScenePage[SceneDestination](nil, playercontext.Selection{}); got == nil || len(got) != 0 || page.Limit != 20 || page.Offset != 0 || page.Next != nil {
		t.Fatalf("empty: %+v %+v", got, page)
	}
}

func TestTownNextInputsDriveSharedSceneComposition(t *testing.T) {
	f, store, available := newGatewayFixture(t), &gatewayNavigationStore{}, true
	var readErr error
	router := navigationRouter(t, f, store, &available, &readErr)
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_page","params":{"destination":"town","offset":0,"limit":1}}`, nil)
	if status != 200 {
		t.Fatalf("page: %d %s", status, raw)
	}
	var response PlayerContextResponse
	if err := json.Unmarshal(raw["context"], &response); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(response.Scene.Data)
	if err != nil {
		t.Fatal(err)
	}
	var data TownSceneData
	if err := json.Unmarshal(encoded, &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Destinations) != 1 || data.Destinations[0].ID != "bank" || data.Page.Next == nil || data.Page.Next.Offset != 1 {
		t.Fatalf("first page: %+v", data)
	}
	index := slices.IndexFunc(response.AvailableActions, func(a ContextAction) bool { return a.Action == "scene_page" })
	if index < 0 || response.AvailableActions[index].ParamsTemplate["destination"] != "town" || response.AvailableActions[index].ParamsTemplate["offset"] != float64(1) {
		t.Fatalf("next offer: %+v", response.AvailableActions)
	}
	body, err := json.Marshal(map[string]any{"action": "scene_page", "params": data.Page.Next})
	if err != nil {
		t.Fatal(err)
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", string(body), nil); status != 200 {
		t.Fatalf("next: %d %s", status, raw)
	}
	status, response = navigationGET(t, router)
	if status != 200 || store.writes != 2 {
		t.Fatalf("GET wrote: %d %d", status, store.writes)
	}
	encoded, err = json.Marshal(response.Scene.Data)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Destinations) != 1 || data.Destinations[0].ID != "shop_weapon" || data.Page.Next != nil {
		t.Fatalf("second page: %+v", data)
	}
}

func TestSceneAdapterFailureAndMissingConnection(t *testing.T) {
	f, store := newGatewayFixture(t), &gatewayNavigationStore{selection: playercontext.Selection{Destination: "bank"}}
	service := playercontext.NewService(f, f, timertest.NewMemoryService(), playercontext.WithNavigation(store,
		playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "bank", Parent: "town"}))
	h, err := NewHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithPlayerContext(service))
	if err != nil {
		t.Fatal(err)
	}
	status, response := navigationGET(t, h.Router())
	if status != http.StatusNotImplemented {
		t.Fatalf("missing Bank service: %d %+v", status, response)
	}
	h.bank = newBankGatewayFixture(t).service
	status, response = navigationGET(t, h.Router())
	if got := actionIDs(response.AvailableActions); status != 200 || !slices.Equal(got, []string{"scene_enter", "scene_back", "npc_talk", "npc_inspect"}) {
		t.Fatalf("bank: %d %v", status, got)
	}
	if !slices.ContainsFunc(response.Scene.Support.Actions, func(a SceneActionSupport) bool { return a.Action == "bank_deposit" && a.EntryEligible && !a.Connected }) {
		t.Fatalf("connection vs entry: %+v", response.Scene.Support)
	}
	adapter := h.sceneAdapters["bank"]
	adapter.read = nil
	h.sceneAdapters["bank"] = adapter
	if status, _ := navigationGET(t, h.Router()); status != http.StatusNotImplemented {
		t.Fatalf("unconfigured: %d", status)
	}
	adapter.read = func(context.Context, playercontext.Result) (any, error) {
		return nil, errors.New("required adapter failure")
	}
	h.sceneAdapters["bank"] = adapter
	if status, _ := navigationGET(t, h.Router()); status != 500 {
		t.Fatalf("read failure: %d", status)
	}
	store.selection.Destination = "town"
	store.afterSave = func() { adapter.read = nil; h.sceneAdapters["bank"] = adapter }
	status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", `{"action":"scene_enter","params":{"destination":"bank"}}`, nil)
	if status != 200 || string(raw["success"]) != "true" || string(raw["context"]) != "null" || store.writes != 1 {
		t.Fatalf("known result: %d %s", status, raw)
	}
	adapter.read = h.bankSceneData
	h.sceneAdapters["bank"] = adapter
	if status, response := navigationGET(t, h.Router()); status != 200 || response.Scene.Kind != "facility" || store.writes != 1 {
		t.Fatalf("GET recovery: %d %+v", status, response)
	}
}

func TestHomeSleepIsBoundToTheObservedHome(t *testing.T) {
	f, store, router := homeSceneRouter(t)
	status, observed := navigationGET(t, router)
	if status != 200 {
		t.Fatalf("status: %d", status)
	}
	action := observed.AvailableActions[slices.IndexFunc(observed.AvailableActions, func(a ContextAction) bool { return a.Action == "home_sleep" })]
	if action.ParamsTemplate["target_home_id"] != "hero" || !slices.Equal(action.RequiredParams, []string{"target_home_id"}) {
		t.Fatalf("full Home contract: %+v", action)
	}
	for _, selection := range []playercontext.Selection{{Destination: "home"}, {Destination: "town"}} {
		store.selection = selection
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"home_sleep","params":{"target_home_id":"other"}}`, nil)
		if status != 409 || f.executions != 0 {
			t.Fatalf("slept in an unobserved home from %+v: %d %s", selection, status, raw)
		}
		assertGatewayError(t, raw, "ACTION_UNAVAILABLE")
	}
	store.selection = playercontext.Selection{Destination: "home", Subject: playercontext.Subject{Kind: "home", ID: "other"}}
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"home_sleep","params":{"target_home_id":"other"}}`, nil)
	if status != 200 || string(raw["success"]) != "true" || f.target != "other" || f.executions != 1 || store.writes != 0 {
		t.Fatalf("visited home rejected: %d %s", status, raw)
	}
}

func TestOfferedParamsReuseGatewaySchemaAndKeepCompleteInputs(t *testing.T) {
	h := &Handler{}
	a, err := h.contextAction(context.Background(), "scene_page", map[string]any{"destination": "shop_weapon", "offset": 20, "limit": 20}, playercontext.Result{})
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Type                 string   `json:"type"`
		AdditionalProperties bool     `json:"additionalProperties"`
		Required             []string `json:"required"`
		Properties           map[string]struct {
			Const any `json:"const"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(a.ParamsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Type != "object" || schema.AdditionalProperties || !slices.Equal(a.RequiredParams, []string{"destination"}) || !slices.Equal(schema.Required, a.RequiredParams) || schema.Properties["destination"].Const != "shop_weapon" {
		t.Fatalf("schema/template: %+v / %+v", a, schema)
	}
}

func actionIDs(actions []ContextAction) []string {
	ids := make([]string, 0, len(actions))
	for _, a := range actions {
		ids = append(ids, a.Action)
	}
	return ids
}

func decodeSceneData[T any](t *testing.T, response PlayerContextResponse) T {
	t.Helper()
	raw, err := json.Marshal(response.Scene.Data)
	if err != nil {
		t.Fatal(err)
	}
	var data T
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSelectionNotFoundPreservesSceneHome(t *testing.T) {
	const destination = "custom_facility"
	adapter := sceneAdapter{
		facility: facility{title: "default"},
		read: func(context.Context, playercontext.Result) (any, error) {
			return nil, playercontext.ErrSelectionNotFound
		},
	}
	h := &Handler{sceneAdapters: map[string]sceneAdapter{destination: adapter}, actionCommands: map[string]actionCommand{}}
	for _, id := range []string{"scene_home", "scene_back", "shop_sell"} {
		h.actionCommands[id] = actionCommand{prepare: func(json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
			return nil, nil
		}}
	}
	r := playercontext.Result{
		Snapshot: playercontext.Snapshot{
			LocationID:   destination,
			SceneActions: []string{"scene_home", "scene_back", "shop_sell"},
		},
		AvailableActions: []string{"scene_home", "scene_back", "shop_sell"},
		Navigation:       &playercontext.NavigationObservation{Selection: playercontext.Selection{Destination: destination}},
	}
	var response PlayerContextResponse
	if err := h.composeSelectedScene(context.Background(), r, &response); err != nil {
		t.Fatal(err)
	}
	if response.Scene.Kind != "selection_unavailable" {
		t.Fatalf("scene kind = %q, want selection_unavailable", response.Scene.Kind)
	}
	if got := actionIDs(response.AvailableActions); !slices.Equal(got, []string{"scene_home", "scene_back"}) {
		t.Fatalf("available actions = %v, want [scene_home scene_back]", got)
	}
	hasSupport := func(id string) bool {
		return slices.ContainsFunc(response.Scene.Support.Actions, func(a SceneActionSupport) bool { return a.Action == id })
	}
	if !hasSupport("scene_home") || !hasSupport("scene_back") || hasSupport("shop_sell") {
		t.Fatalf("support actions = %+v", response.Scene.Support.Actions)
	}
}
