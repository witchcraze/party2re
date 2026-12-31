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

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/wallpaper"
)

type oracleFixture struct {
	*gatewayFixture
	status      store.OracleStatus
	statusErr   error
	deliveredTo string
}

func (f *oracleFixture) GetOracleStatus(context.Context, string) (*store.OracleStatus, error) {
	if f.statusErr != nil {
		return nil, f.statusErr
	}
	return &f.status, nil
}

func (f *oracleFixture) BuyCostumeItem(ctx context.Context, actor string, itemNo int) (*store.CostumeBuyResult, error) {
	_, err := f.execute(ctx, actor, 0)
	res := &store.CostumeBuyResult{ItemNo: itemNo, ItemName: "ネコミミメイド", Price: 300, DeliveredTo: f.deliveredTo}
	if f.deliveredTo == string(depot.DeliveredToInventory) {
		res.Registered = []string{"旅人の服"}
	}
	return res, err
}

func (f *oracleFixture) BuyHomeWallpaper(ctx context.Context, actor, id string) (*store.HomeWallpaperResult, error) {
	_, err := f.execute(ctx, actor, 0)
	return &store.HomeWallpaperResult{Wallpaper: id}, err
}

func (f *oracleFixture) router(t *testing.T, destination string, options ...Option) (*gatewayNavigationStore, http.Handler) {
	t.Helper()
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: destination}}
	pc := contexttest.NewService(f.gatewayFixture, timertest.NewMemoryService(), testNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true}, playercontext.SceneDefinition{ID: "bank", Parent: "town"},
		playercontext.SceneDefinition{ID: "oracle", Parent: "town"},
		playercontext.SceneDefinition{ID: "blackmarket", Parent: "oracle", ParentOnly: true, CanEnter: playercontext.ByCharacter(func(c corecharacter.Character) bool { return c.JobLevel >= 15 })}))
	opts := append([]Option{WithOracleShop(f), WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture }}, options...)
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return store, h.Router()
}

func newOracleFixture(t *testing.T) *oracleFixture {
	items, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	costumes, err := store.AvailableCostumes(items, 3)
	if err != nil {
		t.Fatal(err)
	}
	f := &oracleFixture{gatewayFixture: newGatewayFixture(t), deliveredTo: string(depot.DeliveredToInventory),
		status: store.OracleStatus{CharacterID: "hero", AvailableCostumes: costumes, AvailableWallpapers: []wallpaper.Choice{{Wallpaper: "bg_goods", Name: "goods", Price: 1000}}}}
	f.char.Name = "勇者"
	return f
}

func TestOracleSceneObservesCatalogAndGatesTheBlackMarket(t *testing.T) {
	f := newOracleFixture(t)
	store, router := f.router(t, "oracle", WithPlaceLog(&fakePlaceLog{}))
	status, observation := navigationGET(t, router)
	data := decodeSceneData[OracleSceneData](t, observation)
	if status != 200 || observation.Scene.Title != "オラクル屋" || observation.Scene.Support.Observation != "details" ||
		data.Parent != "town" || len(data.AvailableCostumes) != 5 || data.ActiveCostume != nil {
		t.Fatalf("oracle: %d %+v", status, data)
	}
	for _, action := range []string{"oracle_buy", "oracle_wallpaper", "npc_talk", "npc_inspect", "place_say", "scene_back"} {
		if !offered(observation, action) {
			t.Fatalf("missing choice %s", action)
		}
	}
	// goods.cgi: only the inspection offers ＠やみいちば, to every character.
	f.char.JobLevel = 15
	if _, observation = navigationGET(t, router); offered(observation, "oracle_blackmarket") {
		t.Fatal("black market listed as a scene command")
	}
	_, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("npc_inspect", `{}`), nil)
	if r := npcResult(t, raw); r.OfferedAction == nil || r.OfferedAction.Action != "oracle_blackmarket" {
		t.Fatalf("inspection must offer ＠やみいちば: %+v", r)
	}
	f.statusErr = errors.New("private costume read")
	if status, observation := navigationGET(t, router); status != 500 || observation.Scene.Data != nil {
		t.Fatalf("partial observation: %d", status)
	}
	if store.writes != 0 || f.executions != 0 {
		t.Fatalf("GET wrote: %d %d", store.writes, f.executions)
	}
}

func TestOracleTownListOmitsTheBlackMarket(t *testing.T) {
	f := newOracleFixture(t)
	f.char.JobLevel = 30
	_, router := f.router(t, "town")
	_, observation := navigationGET(t, router)
	data := decodeSceneData[TownSceneData](t, observation)
	for _, d := range data.Destinations {
		if d.ID == "blackmarket" {
			t.Fatal("the black market is listed in town; legacy reaches it only through ＠やみいちば")
		}
	}
}

func TestOraclePurchaseReplies(t *testing.T) {
	for _, tc := range []struct{ action, params, deliveredTo, actor, want string }{
		{"oracle_buy", `{"item_no":47}`, string(depot.DeliveredToInventory), "＠かう>ネコミミメイド", "ネコミミメイドだね。さあ、受け取りな\nアイテム図鑑に旅人の服が加わりました。"},
		{"oracle_buy", `{"item_no":47}`, string(depot.DeliveredToDepot), "＠かう>ネコミミメイド", "ネコミミメイドは勇者の預かり所へ届けておいたよん"},
		{"oracle_wallpaper", `{"wallpaper":"bg_goods"}`, "", "＠かべがみ>goods", "勇者の自宅の壁紙を「goods」に仕上げておいたよん"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			f := newOracleFixture(t)
			f.deliveredTo = tc.deliveredTo
			log := &fakePlaceLog{}
			_, router := f.router(t, "oracle", WithPlaceLog(log))
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
			assertEcho(t, log, status, raw, echoCase{action: tc.action, actor: tc.actor, reply: tc.want})
			got := tavernResult[struct{ Message string }](t, raw)
			if status != 200 || got.Message != tc.want {
				t.Fatalf("%s: %d %q", tc.action, status, got.Message)
			}
		})
	}
}

func TestOracleCommandErrors(t *testing.T) {
	for _, tc := range []struct {
		action, params string
		err            error
		code, text     string
		status         int
	}{
		{"oracle_buy", `{"item_no":47}`, store.ErrInsufficientFunds, "ORACLE_INSUFFICIENT_GOLD", "勇者 does not have enough gold.", 409},
		{"oracle_wallpaper", `{"wallpaper":"bg_goods"}`, store.ErrInsufficientFunds, "ORACLE_INSUFFICIENT_GOLD", "勇者 does not have enough gold.", 409},
		{"oracle_buy", `{"item_no":141}`, store.ErrCostumeNotAvailable, "ORACLE_COSTUME_UNAVAILABLE", "", 400},
		{"oracle_buy", `{"item_no":47}`, store.ErrItemUnavailableInHelperQuest, "ORACLE_COSTUME_UNAVAILABLE", "", 400},
		{"oracle_wallpaper", `{"wallpaper":"x"}`, store.ErrInvalidWallpaper, "ORACLE_INVALID_WALLPAPER", "", 400},
		{"oracle_buy", `{"item_no":47}`, errors.New("private storage failure"), "EXECUTION_FAILED", "", 500},
	} {
		t.Run(tc.action+tc.code, func(t *testing.T) {
			f := newOracleFixture(t)
			f.executionErr = fmt.Errorf("private wrapped: %w", tc.err)
			_, router := f.router(t, "oracle")
			status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
			assertGatewayError(t, got, tc.code)
			if status != tc.status || strings.Contains(fmt.Sprint(got), "private") || !strings.Contains(string(got["error"]), tc.text) {
				t.Fatalf("error mapping: %d %s", status, got)
			}
		})
	}
}

func TestOracleBlackMarketMovesQualifiedCharacters(t *testing.T) {
	f := newOracleFixture(t)
	f.char.JobLevel = 15
	store, router := f.router(t, "oracle")
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("oracle_blackmarket", `{}`), nil)
	if got := tavernResult[HiddenEntryResult](t, raw); status != 200 || got.Message != "闇市場への入り口を見つけました。" ||
		got.Selection.Destination != "blackmarket" || store.selection.Destination != "blackmarket" {
		t.Fatalf("black market move: %d %+v", status, got)
	}

	f.char.JobLevel = 14
	store.selection = playercontext.Selection{Destination: "oracle"}
	if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("oracle_blackmarket", `{}`), nil); status != 403 || store.selection.Destination != "oracle" {
		t.Fatalf("unqualified move: %d %+v", status, store.selection)
	}

	f.char.JobLevel = 30
	for _, scene := range []string{"bank", "town"} {
		store.selection = playercontext.Selection{Destination: scene}
		if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("oracle_blackmarket", `{}`), nil); status != 409 || store.selection.Destination != scene {
			t.Fatalf("move from %s: %d %+v", scene, status, store.selection)
		}
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("scene_enter", `{"destination":"blackmarket"}`), nil)
		if status != 403 || store.selection.Destination != scene {
			t.Fatalf("direct entry from %s: %d %+v", scene, status, store.selection)
		}
		assertGatewayError(t, raw, "SCENE_ACCESS_DENIED")
	}
}

// The offered scene_enter destinations are the ones Enter admits from the observed scene.
// enterDestinations is the scene_enter destination enum the context offers.
func enterDestinations(t *testing.T, observation PlayerContextResponse) []string {
	t.Helper()
	enter := observation.AvailableActions[slices.IndexFunc(observation.AvailableActions, func(a ContextAction) bool { return a.Action == "scene_enter" })]
	var schema struct {
		Properties map[string]struct{ Enum []string }
	}
	if err := json.Unmarshal(enter.ParamsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	return schema.Properties["destination"].Enum
}

// Only the Oracle's inspection offers the black market (goods.cgi
// shiraberu_npc); scene_enter never lists it, and entry keeps its qualification.
func TestBlackMarketEntryHiddenFromSceneEnter(t *testing.T) {
	for _, tc := range []struct {
		scene      string
		jobLevel   int
		executable bool
	}{{"town", 30, false}, {"oracle", 14, false}, {"oracle", 15, true}} {
		f := newOracleFixture(t)
		f.char.JobLevel = tc.jobLevel
		store, router := f.router(t, tc.scene)
		_, observation := navigationGET(t, router)
		status, _ := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("scene_enter", `{"destination":"blackmarket"}`), nil)
		if slices.Contains(enterDestinations(t, observation), "blackmarket") || (status == 200) != tc.executable {
			t.Fatalf("%s job %d: listed or status=%d", tc.scene, tc.jobLevel, status)
		}
		if !tc.executable {
			continue
		}
		if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("scene_back", `{}`), nil); status != 200 || store.selection.Destination != "oracle" {
			t.Fatalf("back: %d %+v", status, store.selection)
		}
	}
}
