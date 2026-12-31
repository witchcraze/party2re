package http

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/openapitest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

func TestActiveScenesOverrideSelectionAndNeverMutate(t *testing.T) {
	for _, tc := range []struct {
		kind, title string
	}{
		{"party", "パーティー"},
		{"adventure", "冒険"},
		{"pvp", "対戦部屋"},
		{"gvg", "ギルド戦"},
		{"casino", "卓 レート10枚（現在0枚、上限0枚）"},
	} {
		kind := tc.kind
		t.Run(kind, func(t *testing.T) {
			f := newGatewayFixture(t)
			store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "bank"}, loadErr: errors.New("selection unavailable")}
			facts := []playercontext.Activity{{Kind: kind, ID: "active", Role: "member", Phase: "in_progress", Actions: []string{}}}
			var readErr error
			reads := 0
			read := func(ctx context.Context, owner, actor string) ([]playercontext.Activity, error) {
				f.checkContext(ctx)
				reads++
				if owner != "owner" || actor != "hero" {
					t.Fatal("lost owner/actor identity")
				}
				return facts, readErr
			}
			pc := contexttest.NewService(f, timertest.NewMemoryService(), testNavigation(store, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "bank", Parent: "town"}), playercontext.WithActivities(read))
			opts := []Option{WithPlayerContext(pc)}
			if kind == "casino" {
				opts = append(opts, WithCasino(&casinoActivityProjection{view: &casino.RoomView{
					Room: casino.RoomObservation{RoomSummary: casino.RoomSummary{
						ID: "active", Name: "卓", LeaderName: "Hero", MemberNames: []string{"Hero"}, GameType: casino.GameTypeIndian, Speed: casino.SpeedNormal, MaxPlayers: 4, Rate: 10, Status: casino.RoomStatusInProgress,
					}},
					Members: []casino.MemberObservation{{CharacterID: "hero", Action: "fold"}},
				}}))
			}
			router := f.router("rescue_request", timertest.NewMemoryService(), opts...)
			status, observed := navigationGET(t, router)
			if status != 200 || observed.Scene.Kind != "activity" || observed.Scene.LocationID != kind || observed.Scene.Title != tc.title || observed.Scene.Subject != nil || observed.Scene.Speaker != nil || observed.Scene.Bgimg != map[string]string{"casino": "bg_casino"}[kind] || observed.AvailableActions == nil || observed.OngoingActions == nil || store.writes != 0 || f.executions != 0 {
				t.Fatalf("active GET: %d %+v", status, observed)
			}
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"rescue_request","params":{"reason":"stuck"}}`, nil)
			var refreshed PlayerContextResponse
			if err := json.Unmarshal(raw["context"], &refreshed); err != nil {
				t.Fatal(err)
			}
			if status != 200 || !reflect.DeepEqual(observed.Scene, refreshed.Scene) || f.executions != 1 {
				t.Fatalf("GET/refresh: %d %s", status, raw)
			}
			readErr = errors.New("required activity read failed")
			if status, _ := navigationGET(t, router); status != 500 {
				t.Fatalf("hidden activity error: %d", status)
			}
			before := reads
			status, _ = gatewayRequest(t, router, "other", "session", "application/json", `{"action":"rescue_request","params":{"reason":"stuck"}}`, nil)
			if status != 403 || reads != before {
				t.Fatalf("unowned feature read: %d reads=%d", status, reads-before)
			}
		})
	}
}

// composeActivityScene refuses a location without a title, so a scene the
// server can emit is one OpenAPI names and the browser must give a view.
func TestActivityLocationsAreNamedInOpenAPI(t *testing.T) {
	spec := sourceSpec(t)
	for location := range activitySceneTitles {
		if location != "activity_conflict" && !openapitest.HasScene(spec, "activity", location) {
			t.Errorf("SceneSnapshot does not name activity location %q", location)
		}
	}
	f := newGatewayFixture(t)
	pc := contexttest.NewService(f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
		return []playercontext.Activity{{Kind: "unnamed", ID: "a", Role: "member", Phase: "active", Actions: []string{}}}, nil
	}))
	if status, _ := navigationGET(t, f.router("rescue_request", timertest.NewMemoryService(), WithPlayerContext(pc))); status != 500 {
		t.Fatalf("an unnamed activity location was presented: %d", status)
	}
}

func TestWaitingRoomScene(t *testing.T) {
	for _, kind := range []string{"pvp", "gvg"} {
		t.Run(kind, func(t *testing.T) {
			f := newGatewayFixture(t)
			room := &playercontext.MatchRoom{Name: "arena", TargetWins: 2, Actors: []runhost.ObservedActor{
				{ID: "hero", Name: "Hero", TeamID: "#FF3333", HP: 999, MaxHP: 1000, MP: 0, MaxMP: 6},
				{ID: "peer", Name: "Peer", HP: 1000, MaxHP: 1000, MP: 5, MaxMP: 7, Leader: true},
				{ID: "fallen", Name: "Fallen", HP: 0, MaxHP: 1000},
			}}
			facts := []playercontext.Activity{{Kind: kind, ID: "room", Role: "member", Phase: "recruiting", Actions: []string{}, MatchRoom: room}}
			timers := timertest.NewMemoryService()
			pc := contexttest.NewService(f, timers, StandingIn("town"), WithTestSleepStatus(f), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) { return facts, nil }))
			router := f.router("rescue_request", timers, WithPlayerContext(pc))

			status, observed := navigationGET(t, router)
			data := decodeSceneData[ActivitySceneData](t, observed)
			got, other := data.PvP, data.GvG
			if kind == "gvg" {
				got, other = other, got
			}
			want := &MatchRoomView{RoomName: "arena", TargetWins: 2, Actors: []RunActorView{
				{ID: "hero", Name: "Hero", TeamID: "#FF3333", IconURL: "avatar", HP: new(999), HPPercent: 99},
				{ID: "peer", Name: "Peer", IconURL: "avatar", HPPercent: 100, Leader: true},
			}, SelfVitality: &RunVitalityView{HP: 999, MaxHP: 1000, MaxMP: 6, Gems: []string{}}, KickTargets: []casino.KickTarget{{CharacterID: "peer", Name: "Peer"}}}
			if status != 200 || observed.Scene.Title != "arena(2先勝) 0回戦目" || other != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("waiting room: %d %q %+v", status, observed.Scene.Title, data)
			}

			// A room pending recovery is no longer observable.
			facts[0].Phase, facts[0].MatchRoom = "recovery_pending", nil
			status, observed = navigationGET(t, router)
			data = decodeSceneData[ActivitySceneData](t, observed)
			if status != 200 || data.PvP != nil || data.GvG != nil || observed.Scene.Title != activitySceneTitles[kind] {
				t.Fatalf("recovery: %d %q %+v", status, observed.Scene.Title, data)
			}
		})
	}

	t.Run("party", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			header    any
			wantTitle string
		}{
			{"adventure", party.WaitingRoomHeader{Kind: "normal", StageName: "はじまりの森"}, "はじまりの森 0階"},
			{"challenge", party.WaitingRoomHeader{Kind: party.KindChallenge, StageName: "怒羊牧場"}, "怒羊牧場 Lv.0"},
			{"dungeon", party.WaitingRoomHeader{Kind: party.KindDungeon, StageName: "落穴の塔１階", RoundLimit: 30}, "落穴の塔１階 限界ターン 0/30"},
			{"fallback", nil, activitySceneTitles["party"]},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := newGatewayFixture(t)
				room := &playercontext.MatchRoom{Name: "lobby", Room: tc.header, Actors: []runhost.ObservedActor{
					{ID: "hero", Name: "Hero", TeamID: "allies", HP: 999, MaxHP: 1000, MP: 0, MaxMP: 6},
					{ID: "peer", Name: "Peer", TeamID: "allies", HP: 1000, MaxHP: 1000, Leader: true},
					{ID: "fallen", Name: "Fallen", TeamID: "allies", HP: 0, MaxHP: 1000},
				}}
				facts := []playercontext.Activity{{Kind: "party", ID: "room", Role: "member", Phase: "recruiting", Actions: []string{}, MatchRoom: room}}
				timers := timertest.NewMemoryService()
				pc := contexttest.NewService(f, timers, StandingIn("town"), WithTestSleepStatus(f), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) { return facts, nil }))
				router := f.router("rescue_request", timers, WithPlayerContext(pc))

				status, observed := navigationGET(t, router)
				data := decodeSceneData[ActivitySceneData](t, observed)
				want := &MatchRoomView{RoomName: "lobby", Actors: []RunActorView{
					{ID: "hero", Name: "Hero", TeamID: "allies", IconURL: "avatar", HP: new(999), HPPercent: 99},
					{ID: "peer", Name: "Peer", TeamID: "allies", IconURL: "avatar", HPPercent: 100, Leader: true},
					{ID: "fallen", Name: "Fallen", TeamID: "allies", HP: new(0), HPPercent: 0},
				}, SelfVitality: &RunVitalityView{HP: 999, MaxHP: 1000, MaxMP: 6, Gems: []string{}}, KickTargets: []casino.KickTarget{{CharacterID: "peer", Name: "Peer"}, {CharacterID: "fallen", Name: "Fallen"}}}
				rawParty, _ := json.Marshal(data.Party)
				if status != 200 || observed.Scene.Title != tc.wantTitle || !reflect.DeepEqual(data.Party, want) || strings.Contains(string(rawParty), `"target_wins"`) {
					t.Fatalf("party waiting room: %d %q %s %+v", status, observed.Scene.Title, rawParty, data)
				}
			})
		}
	})
}

func TestVerifiedContinuationAndConflictRecovery(t *testing.T) {
	f := newGatewayFixture(t)
	facts := []playercontext.Activity{{Kind: "gvg", ID: "room", Role: "leader", Phase: "recruiting", Actions: []string{"gvg_start", "gvg_leave"}}}
	var readErr error
	timers := timertest.NewMemoryService()
	pc := contexttest.NewService(f, timers, StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) { return facts, readErr }))
	type roomParams struct {
		RoomID string `json:"room_id"`
	}
	startExec := func(ctx context.Context, actor string, p roomParams) (any, error) {
		if p.RoomID != "room" {
			t.Fatal("lost explicit room")
		}
		_, err := f.execute(ctx, actor, 0)
		return RunReceiptResponse{RunID: "run", CommandID: "enroll", Version: 1, Tames: []monsterTameResponse{}}, err
	}
	leaveExec := func(ctx context.Context, actor string, p roomParams) (any, error) {
		if p.RoomID != "room" {
			t.Fatal("lost explicit room")
		}
		_, err := f.execute(ctx, actor, 0)
		return leaveResponse{Message: escapeMessage}, err
	}
	router := f.router("rescue_request", timers, WithPlayerContext(pc), withActionCommand("gvg_start", startExec, gatewayRejection), withActionCommand("gvg_leave", leaveExec, gatewayRejection))
	status, obs := navigationGET(t, router)
	if status != 200 || !slices.ContainsFunc(obs.AvailableActions, func(a ContextAction) bool {
		return a.Action == "gvg_start" && a.ParamsTemplate["room_id"] == "room"
	}) {
		t.Fatalf("continuation schema: %d %+v", status, obs)
	}
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"gvg_start","params":{"room_id":"room"}}`, nil)
	if status != 200 || string(raw["success"]) != "true" || f.executions != 1 {
		t.Fatalf("legal continuation: %d %s", status, raw)
	}
	facts = append(facts, playercontext.Activity{Kind: "pvp", ID: "other", Role: "member", Phase: "recruiting", Actions: []string{}})
	f.char.PendingWake = true
	status, obs = navigationGET(t, router)
	if status != 200 || obs.Scene.Kind != "activity_conflict" || len(decodeSceneData[ActivitySceneData](t, obs).Activities) != 3 || len(obs.OngoingActions) != 1 || !obs.OngoingActions[0].IsReady || slices.ContainsFunc(obs.AvailableActions, func(a ContextAction) bool { return a.Action == "gvg_start" }) {
		t.Fatalf("conflict preserves every activity: %d %+v", status, obs)
	}
	if len(facts) != 2 || len(facts[0].Actions) != 2 {
		t.Fatal("observation mutated feature input")
	}
	data := decodeSceneData[ActivitySceneData](t, obs)
	if len(data.Activities[0].Actions) != 1 || data.Activities[0].Actions[0] != "gvg_leave" {
		t.Fatalf("conflict exposed continuation: %+v", data)
	}
	// Verified leave is not blocked by sleep or the conflicting room.
	f.afterExecute = func() { readErr = errors.New("refresh failed after confirmed leave") }
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"gvg_leave","params":{"room_id":"room"}}`, nil)
	if status != 200 || string(raw["success"]) != "true" || string(raw["context"]) != "null" || f.executions != 2 || raw["result"] == nil {
		t.Fatalf("lost confirmed leave: %d %s", status, raw)
	}
	var detail ErrorDetail
	if err := json.Unmarshal(raw["context_error"], &detail); err != nil || detail.Code != "CONTEXT_REFRESH_FAILED" {
		t.Fatalf("refresh recovery: %s %v", raw, err)
	}
	readErr = nil
	if status, _ := navigationGET(t, router); status != 200 || f.executions != 2 {
		t.Fatalf("GET recovery replayed operation: %d", status)
	}
}

func TestConfirmedRoomEntrySurvivesSelectionFailure(t *testing.T) {
	f := newGatewayFixture(t)
	store := &gatewayNavigationStore{}
	facts := []playercontext.Activity{}
	pc := contexttest.NewService(f, timertest.NewMemoryService(), testNavigation(store, playercontext.SceneDefinition{ID: "town", Actions: []string{"pvp_create"}}), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) { return facts, nil }))
	f.afterExecute = func() {
		facts = []playercontext.Activity{{Kind: "pvp", ID: "room", Role: "leader", Phase: "recruiting", Actions: []string{"pvp_team", "pvp_leave"}}}
		store.loadErr = errors.New("selector failed")
	}
	router := f.router("pvp_create", timertest.NewMemoryService(), WithPlayerContext(pc))
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"pvp_create","params":{"name":"Test","bet":10}}`, nil)
	var observed PlayerContextResponse
	if err := json.Unmarshal(raw["context"], &observed); err != nil {
		t.Fatal(err)
	}
	if status != 200 || string(raw["success"]) != "true" || f.executions != 1 || observed.Scene.LocationID != "pvp" || store.writes != 0 {
		t.Fatalf("lost confirmed entry: %d %s", status, raw)
	}
	if status, observed := navigationGET(t, router); status != 200 || observed.Scene.LocationID != "pvp" || f.executions != 1 {
		t.Fatalf("GET replayed entry: %d %+v", status, observed)
	}
}

func TestSleepPreemptsLiveLobbyAndWakesBackIntoRoom(t *testing.T) {
	f := newGatewayFixture(t)
	facts := []playercontext.Activity{{Kind: "gvg", ID: "room", Role: "leader", Phase: "recruiting", Actions: []string{"gvg_start", "gvg_leave"}}}
	timers := timertest.NewMemoryService()
	f.char.PendingWake = true
	if err := timers.SetLock(context.Background(), timer.CategorySleep, "hero", time.Hour); err != nil {
		t.Fatal(err)
	}
	pc := contexttest.NewService(f, timers, StandingIn("town"), WithTestSleepStatus(f), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) { return facts, nil }))
	type roomParams struct {
		RoomID string `json:"room_id"`
	}
	leaveExec := func(ctx context.Context, actor string, _ roomParams) (any, error) {
		_, err := f.execute(ctx, actor, 0)
		return leaveResponse{Message: escapeMessage}, err
	}
	wakeExec := func(ctx context.Context, actor string, _ struct{}) (any, error) {
		_, err := f.execute(ctx, actor, 0)
		if err == nil {
			f.char.PendingWake = false
		}
		return newWakeResponse(home.WakeResult{Recovered: true, Character: f.char}), err
	}
	router := f.router("rescue_request", timers,
		WithPlayerContext(pc),
		withActionCommand("gvg_leave", leaveExec, gatewayRejection),
		withActionCommand("home_wake", wakeExec, gatewayRejection),
	)

	status, obs := navigationGET(t, router)
	if status != 200 || obs.Scene.Kind != "activity" || obs.Scene.LocationID != "sleep" {
		t.Fatalf("sleeping live room scene = %d %+v", status, obs.Scene)
	}
	for _, id := range []string{"gvg_start", "gvg_leave", "home_wake"} {
		if slices.ContainsFunc(obs.AvailableActions, func(a ContextAction) bool { return a.Action == id }) {
			t.Fatalf("action %s offered while sleeping: %+v", id, obs.AvailableActions)
		}
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"gvg_leave","params":{"room_id":"room"}}`, nil); status != 409 || f.executions != 0 {
		t.Fatalf("sleeping gvg_leave = %d %s", status, raw)
	}

	if err := timers.ReleaseLock(context.Background(), timer.CategorySleep, "hero"); err != nil {
		t.Fatal(err)
	}
	status, obs = navigationGET(t, router)
	if status != 200 || obs.Scene.LocationID != "sleep" || !slices.ContainsFunc(obs.AvailableActions, func(a ContextAction) bool { return a.Action == "home_wake" }) {
		t.Fatalf("wakeable scene = %d %+v", status, obs)
	}
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"home_wake"}`, nil)
	if status != 200 || string(raw["success"]) != "true" || f.executions != 1 {
		t.Fatalf("home_wake = %d %s", status, raw)
	}
	status, obs = navigationGET(t, router)
	if status != 200 || obs.Scene.LocationID != "gvg" || !slices.ContainsFunc(obs.AvailableActions, func(a ContextAction) bool { return a.Action == "gvg_leave" }) {
		t.Fatalf("resumed room scene = %d %+v", status, obs)
	}

	// Preflight sleep check also rejects an ordinary live leave if sleep begins concurrently.
	f.sleep = home.SleepStatus{Sleeping: true, RemainingSeconds: 60}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"gvg_leave","params":{"room_id":"room"}}`, nil); status != 409 || f.executions != 1 {
		t.Fatalf("concurrent sleep gvg_leave = %d %s", status, raw)
	}
}

func TestSleepPreemptsIdleRunExit(t *testing.T) {
	f := newRunGatewayFixture(t)
	f.runs.obs.IdleDue = true
	f.facts[0] = playercontext.RunActivity(f.runs.obs)
	f.sleep = home.SleepStatus{Sleeping: true, RemainingSeconds: 60}
	router := f.router()

	// Cover sleep seen in the snapshot and sleep first detected at preflight.
	for _, pending := range []bool{true, false} {
		f.char.PendingWake = pending
		status, got := f.post(router, "run_exit", `{"run_id":"run","version":3,"command_id":"leave"}`)
		if status != 409 || len(f.runs.commands) != 0 {
			t.Fatalf("exit with pending wake %t: %d %s", pending, status, got)
		}
		wantCode := "ACTION_SLEEPING"
		if pending {
			wantCode = "ACTION_UNAVAILABLE"
		}
		assertGatewayError(t, got, wantCode)
	}
	f.char.PendingWake = true
	if status, got := f.post(router, "run_recover", `{"run_id":"run","version":3,"command_id":"recover"}`); status != 200 || len(f.runs.commands) != 1 || f.runs.commands[0].Action != "cleanup" {
		t.Fatalf("idle recovery: %d %s", status, got)
	}
}

// Whom a match's member fights follows from the teams, as nobody is the room's own enemy there.
func TestRunActivityDataMarksTheOtherTeamsOfAMatch(t *testing.T) {
	enemies := func(room any, role, viewer string) []string {
		t.Helper()
		obs := &runhost.Observation{ActorRun: runhost.ActorRun{RunID: "run", Role: role}, Room: room, Actors: []runhost.ObservedActor{
			{ID: "hero", TeamID: "red", HP: 1, MaxHP: 1}, {ID: "ally", TeamID: "red", HP: 1, MaxHP: 1},
			{ID: "rival", TeamID: "blue", HP: 1, MaxHP: 1}, {ID: "other", TeamID: "green", HP: 1, MaxHP: 1},
		}}
		var result playercontext.Result
		result.Run, result.Snapshot.Character.ID = obs, viewer
		data, err := (&Handler{characters: &roomMembersCharStub{}}).runActivityData(t.Context(), result)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, a := range data.Actors {
			if a.Enemy {
				ids = append(ids, a.ID)
			}
		}
		return ids
	}
	for _, tc := range []struct {
		name         string
		room         any
		role, viewer string
		want         []string
	}{
		{"arena", pvp.MatchObservation{}, "member", "hero", []string{"rival", "other"}},
		{"arena from the other side", pvp.MatchObservation{}, "member", "rival", []string{"hero", "ally", "other"}},
		{"guild battle", gvg.MatchObservation{}, "member", "hero", []string{"rival", "other"}},
		{"spectator", pvp.MatchObservation{}, runhost.RoleSpectator, "hero", nil},
		{"adventure", nil, "member", "hero", nil},
	} {
		if got := enemies(tc.room, tc.role, tc.viewer); !slices.Equal(got, tc.want) {
			t.Errorf("%s: enemies %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRunActorViewsRequiresNonEmptyTeamForAlliedFallen(t *testing.T) {
	actors := []runhost.ObservedActor{
		{ID: "hero", Name: "Hero", TeamID: "", HP: 100, MaxHP: 100},
		{ID: "fallen", Name: "Fallen", TeamID: "", HP: 0, MaxHP: 100},
		{ID: "ally", Name: "Ally", TeamID: "t1", HP: 100, MaxHP: 100},
		{ID: "fallen-ally", Name: "FallenAlly", TeamID: "t1", HP: 0, MaxHP: 100},
	}

	h := &Handler{characters: &roomMembersCharStub{}}
	views, self, err := h.runActorViews(t.Context(), actors, "hero")
	if err != nil || self == nil || len(views) != 2 || views[0].ID != "hero" || views[1].ID != "ally" {
		t.Fatalf("empty team viewer got views=%+v self=%+v", views, self)
	}

	views, self, err = h.runActorViews(t.Context(), actors, "ally")
	if err != nil || self == nil || len(views) != 3 || views[2].ID != "fallen-ally" {
		t.Fatalf("teamed viewer got views=%+v self=%+v", views, self)
	}
}
