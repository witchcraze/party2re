package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/eventplaza"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

var plazaHerb = eventplaza.BazaarItem{ItemID: "item-081", Name: "魔法の粉", Price: 3600, Tier: 1}

// plazaFixture is a plaza whose stored rows select tier until a visit cleans
// them up, after which they select nextTier.
type plazaFixture struct {
	*gatewayFixture
	log            *fakePlaceLog
	members        *fakePlaceMembers
	tier, nextTier int
	visits         int
	depot          bool
	visitErr       error
}

type fixtureVisitTierKey struct{}

func (f *plazaFixture) Visit(ctx context.Context) (context.Context, bool, error) {
	arrivals := 0
	for _, p := range f.members.refreshed {
		if p.ID == "eventplaza" {
			arrivals++
		}
	}
	if arrivals != f.visits {
		f.t.Fatal("the actor was refreshed before the plaza counted its rows")
	}
	f.visits++
	tier := f.tier
	f.tier = f.nextTier
	return context.WithValue(ctx, fixtureVisitTierKey{}, tier), tier > 0, f.visitErr
}

func (f *plazaFixture) Observe(context.Context) (eventplaza.Plaza, error) {
	p := eventplaza.Plaza{Tier: f.tier, Crowd: []eventplaza.Presence{{Name: "祝賀客 01", Icon: "chr_007"}}}
	if f.tier > 0 {
		p.Goods = []eventplaza.BazaarItem{plazaHerb}
	}
	return p, nil
}

func (f *plazaFixture) PurchaseBazaarItem(ctx context.Context, actor, itemID string) (eventplaza.BazaarPurchaseResult, error) {
	tier, _ := ctx.Value(fixtureVisitTierKey{}).(int)
	if tier == 0 {
		return eventplaza.BazaarPurchaseResult{}, eventplaza.ErrMerchantNotPresent
	}
	if _, err := f.execute(ctx, actor, 0); err != nil {
		return eventplaza.BazaarPurchaseResult{}, err
	}
	res := eventplaza.BazaarPurchaseResult{Item: plazaHerb, RemainingGold: 400, TransferredToDepot: f.depot}
	if !f.depot {
		res.Registered = []string{"旅人の服"}
	}
	return res, nil
}

func newPlazaFixture(t *testing.T, tier, nextTier int) *plazaFixture {
	f := &plazaFixture{gatewayFixture: newGatewayFixture(t), log: &fakePlaceLog{}, tier: tier, nextTier: nextTier,
		members: &fakePlaceMembers{byPlace: map[placelog.Place][]placelog.Member{}}}
	f.char.Name, f.char.JobID, f.char.Money = "勇者", "job-01", 4000
	return f
}

func (f *plazaFixture) router(t *testing.T, destination string, options ...Option) (*gatewayNavigationStore, http.Handler) {
	t.Helper()
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: destination}}
	pc := contexttest.NewService(f.gatewayFixture, timertest.NewMemoryService(), testNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true}, playercontext.SceneDefinition{ID: "eventplaza", Parent: "town"}))
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
		append([]Option{WithPlayerContext(pc), WithPlaceLog(f.log), WithPlaceMembers(f.members), WithEventPlaza(f),
			func(h *Handler) { h.homes, h.jobs = f.gatewayFixture, &townJobs{} }}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	return store, h.Router()
}

func memberNames(members []PlaceMember) string {
	names := []string{}
	for _, m := range members {
		names = append(names, m.Kind+":"+m.Name)
	}
	return strings.Join(names, ",")
}

// Arriving loads the plaza's page, which counts a visit (event.cgi:14-24).
func TestEnteringTheEventPlazaCountsAsAVisit(t *testing.T) {
	f := newPlazaFixture(t, 0, 0)
	_, router := f.router(t, "town")
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_enter","params":{"destination":"eventplaza"}}`, nil)
	var moved PlayerContextResponse
	if err := json.Unmarshal(raw["context"], &moved); err != nil || status != 200 {
		t.Fatalf("enter: %d %s %v", status, raw, err)
	}
	if got := memberNames(moved.Scene.Members); f.visits != 1 || got != "npc:祝賀客 01,character:勇者" {
		t.Fatalf("visits %d, members %s", f.visits, got)
	}
}

func TestEventPlazaSceneObservesTheMerchant(t *testing.T) {
	for _, tc := range []struct {
		tier    int
		goods   int
		members string
	}{
		{0, 0, "npc:祝賀客 01"},
		{1, 1, "npc:@旅の商人,npc:祝賀客 01"},
	} {
		t.Run(fmt.Sprint(tc.tier), func(t *testing.T) {
			f := newPlazaFixture(t, tc.tier, tc.tier)
			store, router := f.router(t, "eventplaza")
			status, observation := navigationGET(t, router)
			data := decodeSceneData[EventPlazaSceneData](t, observation)
			if status != 200 || observation.Scene.Title != "イベント広場" || data.Parent != "town" || data.MerchantTier != tc.tier || data.Goods == nil || len(data.Goods) != tc.goods {
				t.Fatalf("%d %+v", status, data)
			}
			if tc.goods > 0 && data.Goods[0] != (EventPlazaGood{ItemID: "item-081", Name: "魔法の粉", Price: 3600}) {
				t.Fatalf("goods %+v", data.Goods)
			}
			if got := memberNames(observation.Scene.Members); got != tc.members {
				t.Fatalf("members %s, want %s", got, tc.members)
			}
			if offered(observation, "eventplaza_buy") != (tc.tier > 0) || !offered(observation, "npc_talk") || !offered(observation, "place_say") {
				t.Fatalf("actions at tier %d: %+v", tc.tier, observation.AvailableActions)
			}
			if store.writes != 0 || f.visits != 0 || f.log.writes != 0 {
				t.Fatal("GET mutated")
			}
		})
	}
}

// The request sells from the rows counted before its own visit, and answers with
// the plaza that visit left (event.cgi:14-56, party.cgi:17-29).
func TestEventPlazaBuyUsesTheTierBeforeItsVisit(t *testing.T) {
	for _, tc := range []struct {
		depot bool
		reply string
	}{{false, "魔法の粉、お受け取りください。毎度どうも！\nアイテム図鑑に旅人の服が加わりました。"}, {true, "魔法の粉なら預かり所に届けました。勇者さん、そちらでお受け取りくださいね。"}} {
		f := newPlazaFixture(t, 1, 0)
		f.depot = tc.depot
		_, router := f.router(t, "eventplaza")
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("eventplaza_buy", `{"item_id":"item-081"}`), nil)
		want := EventPlazaBuyResult{ItemID: "item-081", Price: 3600, RemainingGold: 400, TransferredToDepot: tc.depot, Message: tc.reply}
		if got := tavernResult[EventPlazaBuyResult](t, raw); status != 200 || got != want {
			t.Fatalf("%d %+v", status, got)
		}
		if len(f.log.rows) != 2 || f.log.rows[1].Text != "＠かう>魔法の粉" || f.log.rows[0].Name != "@旅の商人" || f.log.rows[0].Text != tc.reply {
			t.Fatalf("place log %+v", f.log.rows)
		}
		if f.visits != 1 || len(f.members.refreshed) != 1 || !strings.Contains(string(raw["context"]), `"merchant_tier":0`) {
			t.Fatalf("visits=%d refreshed=%v context=%s", f.visits, f.members.refreshed, raw["context"])
		}
	}
}

func TestEventPlazaBuyErrors(t *testing.T) {
	for _, tc := range []struct {
		err        error
		code, text string
		status     int
	}{
		{eventplaza.ErrItemUnavailable, "EVENTPLAZA_ITEM_UNAVAILABLE", "", 409},
		{eventplaza.ErrInsufficientGold, "EVENTPLAZA_INSUFFICIENT_GOLD", "Insufficient gold.", 409},
		{eventplaza.ErrCharacterNotFound, "CHARACTER_NOT_FOUND", "", 404},
		{corecharacter.ErrNotFound, "CHARACTER_NOT_FOUND", "", 404},
		{errors.New("storage"), "EXECUTION_FAILED", "", 500},
	} {
		t.Run(tc.code, func(t *testing.T) {
			f := newPlazaFixture(t, 1, 1)
			f.executionErr = fmt.Errorf("private wrapped: %w", tc.err)
			_, router := f.router(t, "eventplaza")
			status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("eventplaza_buy", `{"item_id":"item-081"}`), nil)
			assertGatewayError(t, got, tc.code)
			if status != tc.status || strings.Contains(fmt.Sprint(got), "private") || !strings.Contains(string(got["error"]), tc.text) {
				t.Fatalf("%d %s", status, got)
			}
			if f.log.writes != 0 || f.visits != 1 || len(f.members.refreshed) != 1 {
				t.Fatal("a rejected purchase must record the visit and nothing else")
			}
		})
	}
}

// Without a merchant when the request arrives there is nobody to deal with,
// even if the actor's own refresh attracts one for the next request.
func TestEventPlazaWithoutMerchant(t *testing.T) {
	f := newPlazaFixture(t, 0, 0)
	_, router := f.router(t, "eventplaza")
	status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("eventplaza_buy", `{"item_id":"item-081"}`), nil)
	assertGatewayError(t, got, "EVENTPLAZA_MERCHANT_ABSENT")
	if status != 409 || f.executions != 0 {
		t.Fatalf("%d", status)
	}
	for action, want := range map[string]string{"npc_talk": npcNoWords, "npc_inspect": npcInspectDefault} {
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(action, `{}`), nil)
		if reply := tavernResult[NPCResult](t, raw); status != 200 || reply != (NPCResult{Dialogue: want, Private: true}) {
			t.Fatalf("%s: %d %+v", action, status, reply)
		}
	}
	if f.log.writes != 0 {
		t.Fatal("nobody answered, yet the log was written")
	}
}

func TestEventPlazaMerchantTalks(t *testing.T) {
	f := newPlazaFixture(t, 1, 1)
	_, router := f.router(t, "eventplaza")
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("npc_inspect", `{}`), nil)
	if reply := tavernResult[NPCResult](t, raw); status != 200 || !strings.Contains(reply.Dialogue, "薬草") || !reply.Private {
		t.Fatalf("%d %+v", status, reply)
	}
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("npc_talk", `{}`), nil)
	if reply := tavernResult[NPCResult](t, raw); status != 200 || reply.NPCName != "@旅の商人" || reply.Private || len(f.log.rows) != 2 {
		t.Fatalf("%d %+v", status, reply)
	}
}

// The merchant does not depend on the optional member list.
func TestEventPlazaMerchantWithoutPlaceMembers(t *testing.T) {
	for action, params := range map[string]string{"eventplaza_buy": `{"item_id":"item-081"}`, "npc_talk": `{}`} {
		f := newPlazaFixture(t, 1, 1)
		_, router := f.router(t, "eventplaza", WithPlaceMembers(nil))
		status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(action, params), nil)
		if status != 200 || f.visits != 1 || len(f.log.rows) != 2 || f.log.rows[0].Name != "@旅の商人" {
			t.Fatalf("%s: %d %s", action, status, got)
		}
	}
}

func TestEventPlazaVisitFailureRunsNothing(t *testing.T) {
	f := newPlazaFixture(t, 1, 1)
	f.visitErr = errors.New("private store failure")
	_, router := f.router(t, "eventplaza")
	status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("eventplaza_buy", `{"item_id":"item-081"}`), nil)
	assertGatewayError(t, got, "ACTION_PREFLIGHT_FAILED")
	if status != 500 || f.executions != 0 || len(f.members.refreshed) != 0 {
		t.Fatalf("%d", status)
	}
}

func TestEventPlazaNeedsTheScene(t *testing.T) {
	f := newPlazaFixture(t, 1, 1)
	_, router := f.router(t, "town")
	status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("eventplaza_buy", `{"item_id":"item-081"}`), nil)
	assertGatewayError(t, got, "ACTION_UNAVAILABLE")
	if status != 409 || f.executions != 0 || f.visits != 0 {
		t.Fatalf("%d", status)
	}
}

func TestEventPlazaRetiredRoutes(t *testing.T) {
	f := newPlazaFixture(t, 1, 1)
	_, router := f.router(t, "eventplaza")
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/eventplaza"}, {http.MethodPost, "/eventplaza/presence"},
		{http.MethodGet, "/eventplaza/merchant/items"}, {http.MethodPost, "/eventplaza/merchant/purchase"},
		{http.MethodGet, "/eventplaza/banquets"}, {http.MethodPost, "/eventplaza/banquets/retired/toast"},
	} {
		req := httptest.NewRequest(route.method, route.path, strings.NewReader(`{"character_id":"hero","item_id":"item-081"}`))
		req.Header.Set("Authorization", "Bearer session")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound || f.executions != 0 || f.visits != 0 {
			t.Fatalf("%s %s: %d", route.method, route.path, rec.Code)
		}
	}
}
