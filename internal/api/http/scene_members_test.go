package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/bank"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type fakePlaceMembers struct {
	rows              []placelog.Member
	readErr, writeErr error
	leaveErr          error
	refreshed         []placelog.Place
	refreshedAs       []placelog.Member
	left              []string
	reads             int
	byPlace           map[placelog.Place][]placelog.Member
}

func (f *fakePlaceMembers) Refresh(_ context.Context, p placelog.Place, m placelog.Member, _ time.Time) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	f.refreshed, f.refreshedAs = append(f.refreshed, p), append(f.refreshedAs, m)
	if f.byPlace != nil {
		for place, rows := range f.byPlace {
			f.byPlace[place] = slices.DeleteFunc(rows, func(row placelog.Member) bool { return row.CharacterID == m.CharacterID })
		}
		f.byPlace[p] = append(f.byPlace[p], m)
	}
	return nil
}

func (f *fakePlaceMembers) Leave(_ context.Context, characterID string) error {
	f.left = append(f.left, characterID)
	if f.leaveErr != nil {
		return f.leaveErr
	}
	if f.byPlace != nil && f.writeErr == nil {
		for place, rows := range f.byPlace {
			f.byPlace[place] = slices.DeleteFunc(rows, func(row placelog.Member) bool { return row.CharacterID == characterID })
		}
	}
	return f.writeErr
}

func (f *fakePlaceMembers) Read(_ context.Context, place placelog.Place, _ time.Time) ([]placelog.Member, error) {
	f.reads++
	if f.byPlace != nil {
		return f.byPlace[place], f.readErr
	}
	return f.rows, f.readErr
}

func TestFacilitySceneObservesMembersWithoutWriting(t *testing.T) {
	members := &fakePlaceMembers{rows: []placelog.Member{
		{CharacterID: "other", Name: "B", Color: "#00ff00", Icon: "job_1_m", IconURL: "https://i.imgur.com/abcde.gif", AuraEffect: 3},
	}}
	_, _, _, router := bankSceneRouter(t, WithPlaceMembers(members))
	status, observation := navigationGET(t, router)
	want := []PlaceMember{
		{Kind: "npc", Name: bank.NPCName, Color: npcColor, Icon: "chr_027"},
		{Kind: "character", Name: "B", Color: "#00ff00", Icon: "job_1_m", IconURL: "https://i.imgur.com/abcde.gif", AuraEffect: 3},
	}
	if status != 200 || observation.Scene.Bgimg != "bg_bank" || len(observation.Scene.Members) != 2 || observation.Scene.Members[0] != want[0] || observation.Scene.Members[1] != want[1] {
		t.Fatalf("members = %d %+v", status, observation.Scene.Members)
	}
	if len(members.refreshed) != 0 || len(members.left) != 0 {
		t.Fatalf("GET wrote: refreshed %v, left %v", members.refreshed, members.left)
	}
	raw, _ := json.Marshal(observation.Scene.Members)
	if bytes.Contains(raw, []byte("other")) || bytes.Contains(raw, []byte("character_id")) {
		t.Fatalf("members leak character IDs: %s", raw)
	}

	_, _, _, router = bankSceneRouter(t, WithPlaceMembers(&fakePlaceMembers{readErr: errors.New("valkey down")}))
	if status, _ := navigationGET(t, router); status != 500 {
		t.Fatalf("member read failure must fail the observation, got %d", status)
	}
}

func TestCommandsRefreshMembershipBeforeRunning(t *testing.T) {
	members := &fakePlaceMembers{}
	f, timers, router := actionWaitRouterWith(t, "bank", timertest.NewMemoryService(), playercontext.DefaultActionWait, WithPlaceMembers(members))
	f.char.Name, f.char.Color = "Hero", "#123456"

	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":10}}`, nil); status != 200 {
		t.Fatalf("deposit: %d %s", status, raw["error"])
	}
	wantPlace := placelog.Place{Kind: placelog.KindFacility, ID: "bank"}
	wantMember := placelog.Member{CharacterID: "hero", Name: "Hero", Color: "#123456", Icon: "chr_098", IconURL: "avatar"}
	if len(members.refreshed) != 1 || members.refreshed[0] != wantPlace || members.refreshedAs[0] != wantMember {
		t.Fatalf("refresh = %+v as %+v", members.refreshed, members.refreshedAs)
	}

	// A command rejected by the wait still refreshes, as read_member precedes the action.
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":10}}`, nil); status != 409 || actionErrorCode(t, raw) != "ACTION_WAIT" {
		t.Fatalf("second deposit: %d %s", status, raw["error"])
	}
	if len(members.refreshed) != 2 {
		t.Fatalf("rejected command did not refresh: %d", len(members.refreshed))
	}

	// presence_refresh passes the wait, refreshes and starts no wait.
	before, _ := timers.GetRemainingLock(context.Background(), timer.CategoryActionWait, "hero")
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"presence_refresh"}`, nil); status != 200 {
		t.Fatalf("presence_refresh during the wait: %d %s", status, raw["error"])
	}
	if len(members.refreshed) != 3 || f.depositCalls != 1 {
		t.Fatalf("presence_refresh: refreshes %d, deposits %d", len(members.refreshed), f.depositCalls)
	}
	if after, _ := timers.GetRemainingLock(context.Background(), timer.CategoryActionWait, "hero"); after > before {
		t.Fatalf("presence_refresh restarted the wait: %v -> %v", before, after)
	}
	if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"presence_refresh","params":{"x":1}}`, nil); status != 400 {
		t.Fatalf("unknown params must be rejected, got %d", status)
	}
}

func TestMemberRefreshFailureFailsThePreflight(t *testing.T) {
	f, _, router := actionWaitRouterWith(t, "bank", timertest.NewMemoryService(), playercontext.DefaultActionWait, WithPlaceMembers(&fakePlaceMembers{writeErr: errors.New("valkey down")}))
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":10}}`, nil)
	if status != 500 || actionErrorCode(t, raw) != "ACTION_PREFLIGHT_FAILED" || f.depositCalls != 0 {
		t.Fatalf("refresh failure: %d %s, deposits %d", status, raw["error"], f.depositCalls)
	}
}

func TestMovingLeavesThePlace(t *testing.T) {
	members := &fakePlaceMembers{}
	_, _, router := actionWaitRouterWith(t, "bank", timertest.NewMemoryService(), playercontext.DefaultActionWait, WithPlaceMembers(members))
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_back"}`, nil); status != 200 {
		t.Fatalf("scene_back: %d %s", status, raw["error"])
	}
	if len(members.left) != 1 || members.left[0] != "hero" {
		t.Fatalf("left = %v", members.left)
	}
}

// A move lists the actor in the new place at once, as legacy auto_reload loads
// that place (lib/system.cgi idou); the GET that follows writes nothing.
func TestMovingListsTheActorInTheNewPlace(t *testing.T) {
	facility := func(id string) placelog.Place { return placelog.Place{Kind: placelog.KindFacility, ID: id} }
	home := func(owner string) placelog.Place { return placelog.Place{Kind: "home", ID: owner} }
	for _, tc := range []struct {
		name, body string
		from       playercontext.Selection
		left, want placelog.Place
	}{
		{"scene_enter", `{"action":"scene_enter","params":{"destination":"home"}}`, playercontext.Selection{Destination: "town"}, facility("town"), home("hero")},
		{"scene_home", `{"action":"scene_home","params":{"owner_name":"Other"}}`, playercontext.Selection{Destination: "town"}, facility("town"), home("other")},
		{"scene_back", `{"action":"scene_back"}`, playercontext.Selection{Destination: "home"}, home("hero"), facility("town")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			members := &fakePlaceMembers{byPlace: map[placelog.Place][]placelog.Member{}}
			_, store, router := homeSceneRouter(t, WithPlaceMembers(members))
			store.selection = tc.from
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", tc.body, nil)
			if status != 200 {
				t.Fatalf("move: %d %s", status, raw["error"])
			}
			if !slices.Equal(members.refreshed, []placelog.Place{tc.left, tc.want}) || len(members.byPlace[tc.left]) != 0 {
				t.Fatalf("refreshed %v, left behind %v", members.refreshed, members.byPlace[tc.left])
			}
			var moved PlayerContextResponse
			if err := json.Unmarshal(raw["context"], &moved); err != nil {
				t.Fatal(err)
			}
			status, observed := navigationGET(t, router)
			for source, got := range map[string][]PlaceMember{"response": moved.Scene.Members, "GET": observed.Scene.Members} {
				characters := slices.DeleteFunc(slices.Clone(got), func(m PlaceMember) bool { return m.Kind != "character" })
				if status != 200 || len(characters) != 1 || characters[0].Name != members.refreshedAs[1].Name {
					t.Fatalf("%s: %d %+v", source, status, got)
				}
			}
			if len(members.refreshed) != 2 {
				t.Fatalf("GET wrote: %v", members.refreshed)
			}
		})
	}
}

// closedPlace refuses new entries to one place.
type closedPlace struct {
	*fakePlaceMembers
	place placelog.Place
}

func (c closedPlace) Refresh(ctx context.Context, p placelog.Place, m placelog.Member, now time.Time) error {
	if p == c.place {
		return errors.New("valkey down")
	}
	return c.fakePlaceMembers.Refresh(ctx, p, m, now)
}

// The move has committed, so a failed arrival reports only the lost observation.
func TestArrivalRefreshFailureKeepsTheMove(t *testing.T) {
	members := closedPlace{&fakePlaceMembers{}, placelog.Place{Kind: placelog.KindFacility, ID: "town"}}
	_, _, router := actionWaitRouterWith(t, "bank", timertest.NewMemoryService(), playercontext.DefaultActionWait, WithPlaceMembers(members))
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_back"}`, nil)
	var detail ErrorDetail
	if err := json.Unmarshal(raw["context_error"], &detail); err != nil || status != 200 || detail.Code != "CONTEXT_REFRESH_FAILED" || string(raw["context"]) != "null" {
		t.Fatalf("arrival failure: %d %s %v", status, raw, err)
	}
}

func TestActivitySceneOffersPresenceRefreshAndEmptyMembers(t *testing.T) {
	f := newGatewayFixture(t)
	facts := []playercontext.Activity{{Kind: "gvg", ID: "run", Role: "member", Phase: "in_progress", Actions: []string{}}}
	pc := contexttest.NewService(f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) { return facts, nil }))
	router := f.router("rescue_request", timertest.NewMemoryService(), WithPlayerContext(pc), WithPlaceMembers(&fakePlaceMembers{}))
	status, obs := navigationGET(t, router)
	if status != 200 || obs.Scene.Kind != "activity" || obs.Scene.Members == nil || len(obs.Scene.Members) != 0 {
		t.Fatalf("activity scene: %d kind=%q members=%v", status, obs.Scene.Kind, obs.Scene.Members)
	}
	if !slices.ContainsFunc(obs.AvailableActions, func(a ContextAction) bool { return a.Action == "presence_refresh" }) {
		t.Fatalf("presence_refresh not offered during an activity: %+v", obs.AvailableActions)
	}
	if !slices.Contains(obs.Scene.Support.Actions, SceneActionSupport{Action: "presence_refresh", EntryEligible: true}) {
		t.Fatalf("support: %+v", obs.Scene.Support.Actions)
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"presence_refresh"}`, nil); status != 200 {
		t.Fatalf("presence_refresh during an activity: %d %s", status, raw["error"])
	}
}
