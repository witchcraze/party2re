package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/secretshop"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type shopSceneRepository struct {
	*gatewayFixture
	inv                      coreinventory.Inventory
	active                   []string
	helperErr, definitionErr error
	catalog                  *item.Catalog
	writes                   int
}

func (r *shopSceneRepository) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return r.FindByID(ctx, id)
}
func (r *shopSceneRepository) Update(_ context.Context, char corecharacter.Character) error {
	r.writes++
	r.char = char
	return nil
}
func (r *shopSceneRepository) FindByCharacterID(ctx context.Context, id string) (coreinventory.Inventory, error) {
	r.checkContext(ctx)
	if id != "hero" {
		r.t.Fatal("wrong inventory owner")
	}
	return r.inv, nil
}
func (r *shopSceneRepository) FindByCharacterIDForUpdate(ctx context.Context, id string) (coreinventory.Inventory, error) {
	return r.FindByCharacterID(ctx, id)
}
func (r *shopSceneRepository) Save(_ context.Context, inv coreinventory.Inventory) error {
	r.writes++
	r.inv = inv
	return nil
}
func (r *shopSceneRepository) GetActiveHelperItemIDs(ctx context.Context, _ time.Time) ([]string, error) {
	r.checkContext(ctx)
	return r.active, r.helperErr
}

type shopSceneDefinitions struct{ repo *shopSceneRepository }

func (d shopSceneDefinitions) FindByID(id string) (item.Definition, error) {
	if d.repo.definitionErr != nil {
		return item.Definition{}, d.repo.definitionErr
	}
	return d.repo.catalog.FindByID(id)
}

func shopSceneRouter(t *testing.T, options ...Option) (*shopSceneRepository, *gatewayNavigationStore, http.Handler) {
	t.Helper()
	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	f := &shopSceneRepository{gatewayFixture: newGatewayFixture(t), catalog: catalog, inv: coreinventory.Inventory{CharacterID: "hero"}}
	service, err := shop.NewService(f, f, shopSceneDefinitions{f}, tradetest.Shop(), shop.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	service.SetHelperProvider(f)
	store := &gatewayNavigationStore{}
	scenes := []playercontext.SceneDefinition{{ID: "town", Pageable: true}}
	for _, kind := range []shop.ShopType{shop.ShopTypeWeapon, shop.ShopTypeArmor, shop.ShopTypeItem, shop.ShopTypeAccessory} {
		scenes = append(scenes, playercontext.SceneDefinition{ID: "shop_" + string(kind), Parent: "town", SubjectKind: "item", Pageable: true,
			SubjectAvailable: func(ctx context.Context, actor, target string) (bool, error) {
				catalog, err := service.GetCatalog(ctx, kind, actor)
				return slices.ContainsFunc(catalog.Items, func(p shop.CatalogItem) bool { return p.ID == target }), err
			}})
	}
	scenes = append(scenes, playercontext.SceneDefinition{ID: "secretshop", Parent: "shop_item", ParentOnly: true, CanEnter: playercontext.ByCharacter(secretshop.CheckEligibility)})
	pc := contexttest.NewService(f.gatewayFixture, f.gatewayFixture, timertest.NewMemoryService(), testNavigation(store, scenes...))
	opts := []Option{WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture }}
	opts = append(opts, options...)
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, service, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return f, store, h.Router()
}

type shopSceneReadService struct {
	ShopService
	remove bool
}

func (s *shopSceneReadService) GetCatalog(ctx context.Context, kind shop.ShopType, actor string) (shop.ShopCatalog, error) {
	catalog, err := s.ShopService.GetCatalog(ctx, kind, actor)
	if s.remove {
		catalog.Items = nil
	}
	return catalog, err
}

func TestShopSceneProductDisappearingDuringProjection(t *testing.T) {
	var reads *shopSceneReadService
	f, store, router := shopSceneRouter(t, func(h *Handler) {
		reads = &shopSceneReadService{ShopService: h.shops}
		h.shops = reads
	})
	store.selection = playercontext.Selection{Destination: "shop_weapon", Subject: playercontext.Subject{Kind: "item", ID: "weapon-01"}}
	reads.remove = true
	status, response := navigationGET(t, router)
	if status != 200 || response.Scene.Kind != "selection_unavailable" || response.Scene.Subject == nil || response.Scene.Subject.ID != "weapon-01" || !slices.Equal(actionIDs(response.AvailableActions), []string{"scene_enter", "scene_back", "player_inspect", "rescue_request", "presence_enter", "presence_refresh"}) || f.writes != 0 || store.writes != 0 {
		t.Fatalf("projection race: %d %+v", status, response)
	}
	reads.remove = false
	if status, response := navigationGET(t, router); status != 200 || response.Scene.Kind != "subject" {
		t.Fatalf("GET recovery: %d %+v", status, response)
	}
}

func TestShopScenesUseRealCatalogAndExplicitSelection(t *testing.T) {
	for _, kind := range []shop.ShopType{shop.ShopTypeWeapon, shop.ShopTypeArmor, shop.ShopTypeItem, shop.ShopTypeAccessory} {
		for _, level := range []int{0, 1, 3, 5, 7, 11, 12, 49, 50, 99, 100} {
			t.Run(fmt.Sprintf("%s/%d", kind, level), func(t *testing.T) {
				f, store, router := shopSceneRouter(t)
				f.char.JobLevel, f.char.Money = level, 1
				store.selection.Destination = "shop_" + string(kind)
				status, response := navigationGET(t, router)
				if status != 200 || response.Scene.Support.Observation != "details" {
					t.Fatalf("catalog: %d %+v", status, response)
				}
				data := decodeSceneData[ShopCatalogSceneData](t, response)
				ids, err := shop.GetSalesItemIDs(kind, level)
				if err != nil {
					t.Fatal(err)
				}
				slices.Sort(ids)
				if len(data.Items) != min(20, len(ids)) || data.Items == nil || data.ShopType != kind || data.Quantity.Minimum != 1 || data.Quantity.Maximum != shop.MaxTransactionQuantity {
					t.Fatalf("projection: %+v", data)
				}
				for i, p := range data.Items {
					def, err := f.catalog.FindByID(ids[i])
					if err != nil {
						t.Fatal(err)
					}
					multiplier := 2
					if kind == shop.ShopTypeAccessory {
						multiplier = 10
						if def.ID == "item-150" || def.ID == "item-151" {
							multiplier = 1000
						}
					}
					if p.ID != def.ID || p.BasePrice != def.Price || p.RetailPrice != def.Price*multiplier || p.Slot != def.Slot || p.PurchaseParams.ItemDefinitionID != p.ID || p.SelectParams != (playercontext.Subject{Kind: "item", ID: p.ID}) {
						t.Fatalf("product: %+v / %+v", p, def)
					}
				}
				commands := []string{"shop_purchase", "shop_batch_purchase"}
				if kind == shop.ShopTypeAccessory {
					commands = []string{"shop_purchase", "shop_synthesize"}
				}
				for _, command := range commands {
					i := slices.IndexFunc(response.AvailableActions, func(a ContextAction) bool { return a.Action == command })
					if i < 0 || (command != "shop_synthesize" && response.AvailableActions[i].ParamsTemplate["shop_type"] != string(kind)) {
						t.Fatalf("%s not offered for this shop: %+v", command, response.AvailableActions)
					}
				}
				if data.SaleOffer != nil || slices.ContainsFunc(response.AvailableActions, func(a ContextAction) bool { return a.Action == "shop_sell" }) {
					t.Fatalf("sale offered with an empty hand: %+v", data.SaleOffer)
				}
				if (len(data.Recipes) > 0) != (kind == shop.ShopTypeAccessory) {
					t.Fatalf("recipes: %d", len(data.Recipes))
				}
				if kind == shop.ShopTypeAccessory {
					if len(data.Recipes) != 48 {
						t.Fatalf("accessory recipes = %d, want 48", len(data.Recipes))
					}
					rawScene, err := json.Marshal(response.Scene.Data)
					if err != nil {
						t.Fatal(err)
					}
					if strings.Contains(string(rawScene), `"legacy_name"`) {
						t.Fatalf("accessory scene exposed legacy_name: %s", rawScene)
					}
					for _, rec := range data.Recipes {
						def, err := f.catalog.FindByID(rec.ProductDefinitionID)
						if err != nil {
							t.Fatalf("recipe %s product %s: %v", rec.ID, rec.ProductDefinitionID, err)
						}
						if rec.ProductName != def.Name || !strings.HasPrefix(rec.Target, def.Name) {
							t.Fatalf("recipe %s exposed non-catalog name: %+v (catalog=%q)", rec.ID, rec, def.Name)
						}
					}
				}
				for _, p := range data.Items {
					var power, weight int
					switch kind {
					case shop.ShopTypeWeapon:
						power, weight = item.NominalWeaponStats(p.ID)
					case shop.ShopTypeArmor:
						power, weight = item.NominalArmorStats(p.ID)
					}
					if p.Power != power || p.Weight != weight {
						t.Fatalf("stats %s: %d/%d want %d/%d", p.ID, p.Power, p.Weight, power, weight)
					}
				}
				body, err := json.Marshal(map[string]any{"action": "scene_select", "params": data.Items[0].SelectParams})
				if err != nil {
					t.Fatal(err)
				}
				status, raw := gatewayRequest(t, router, "hero", "session", "application/json", string(body), nil)
				if status != 200 || string(raw["success"]) != "true" {
					t.Fatalf("select: %d %s", status, raw)
				}
				var refreshed PlayerContextResponse
				if err := json.Unmarshal(raw["context"], &refreshed); err != nil {
					t.Fatal(err)
				}
				status, observed := navigationGET(t, router)
				if status != 200 || !reflect.DeepEqual(refreshed.Scene, observed.Scene) {
					t.Fatalf("GET differs: %d %+v / %+v", status, refreshed.Scene, observed.Scene)
				}
				detail := decodeSceneData[ShopProductSceneData](t, observed)
				if observed.Scene.Kind != "subject" || detail.Product.ID != data.Items[0].ID || slices.ContainsFunc(observed.AvailableActions, func(a ContextAction) bool { return a.Action == "scene_page" || a.Action == "scene_select" }) || store.writes != 1 || f.writes != 0 {
					t.Fatalf("detail mutated or did not narrow: %+v", observed)
				}
			})
		}
	}
}

func TestShopScenePagesFiltersAndMissingProducts(t *testing.T) {
	f, store, router := shopSceneRouter(t)
	f.char.JobLevel = 100
	store.selection.Destination = "shop_accessory"
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_page","params":{"destination":"shop_accessory","offset":0,"limit":1}}`, nil)
	if status != 200 {
		t.Fatalf("page: %d %s", status, raw)
	}
	status, response := navigationGET(t, router)
	data := decodeSceneData[ShopCatalogSceneData](t, response)
	if status != 200 || len(data.Items) != 1 || data.Items[0].ID != "item-143" || data.Page.Next == nil || data.Page.Next.Offset != 1 || data.Page.Next.Limit != 1 {
		t.Fatalf("page: %+v", data)
	}
	index := slices.IndexFunc(response.AvailableActions, func(a ContextAction) bool { return a.Action == "scene_page" })
	if index < 0 || response.AvailableActions[index].ParamsTemplate["offset"] != float64(1) || response.AvailableActions[index].ParamsTemplate["limit"] != float64(1) {
		t.Fatalf("next template: %+v", response)
	}
	body, err := json.Marshal(map[string]any{"action": "scene_page", "params": data.Page.Next})
	if err != nil {
		t.Fatal(err)
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", string(body), nil); status != 200 {
		t.Fatalf("next: %d %s", status, raw)
	}
	_, response = navigationGET(t, router)
	if data := decodeSceneData[ShopCatalogSceneData](t, response); data.Items[0].ID != "item-144" {
		t.Fatalf("next: %+v", data)
	}
	for _, p := range []string{`{"destination":"shop_accessory","cursor":""}`, `{"destination":"shop_weapon","offset":0}`} {
		if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_page","params":`+p+`}`, nil); status != 400 {
			t.Fatalf("invalid page: %d", status)
		}
	}
	ids, err := shop.GetSalesItemIDs(shop.ShopTypeAccessory, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int{len(ids) - 1, 1000000} {
		store.selection.Offset, store.selection.Limit = offset, 100
		status, response := navigationGET(t, router)
		data := decodeSceneData[ShopCatalogSceneData](t, response)
		if status != 200 || data.Items == nil || len(data.Items) != max(0, len(ids)-offset) || data.Page.Next != nil {
			t.Fatalf("end page: %+v", data)
		}
	}
	store.selection = playercontext.Selection{Destination: "shop_accessory"}
	f.active, err = shop.GetSalesItemIDs(shop.ShopTypeAccessory, 100)
	if err != nil {
		t.Fatal(err)
	}
	status, response = navigationGET(t, router)
	if data := decodeSceneData[ShopCatalogSceneData](t, response); status != 200 || data.Items == nil || len(data.Items) != 0 || data.Page.Next != nil {
		t.Fatalf("empty filtered list: %+v", response)
	}
	if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_select","params":{"target_kind":"item","target_id":"item-143"}}`, nil); status != 404 {
		t.Fatalf("excluded selectable: %d", status)
	}
	store.selection.Subject = playercontext.Subject{Kind: "item", ID: "item-143"}
	status, response = navigationGET(t, router)
	if status != 200 || response.Scene.Kind != "selection_unavailable" || store.writes != 2 || f.writes != 0 {
		t.Fatalf("unavailable fallback mutated state: %d %+v", status, response)
	}
	store.selection = playercontext.Selection{Destination: "shop_weapon"}
	if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_select","params":{"target_kind":"item","target_id":"item-143"}}`, nil); status != 404 {
		t.Fatalf("cross-shop selectable: %d", status)
	}
}

func TestShopSceneRequiredFailuresAndGETOnlyRecovery(t *testing.T) {
	for _, fail := range []string{"helper", "definition", "character"} {
		t.Run(fail, func(t *testing.T) {
			f, store, router := shopSceneRouter(t)
			setError := func(err error) {
				switch fail {
				case "helper":
					f.helperErr = err
				case "definition":
					f.definitionErr = err
				case "character":
					f.characterErr = err
				}
			}
			store.selection.Destination = "shop_item"
			setError(errors.New("required source failed"))
			if status, _ := navigationGET(t, router); status != 500 {
				t.Fatalf("partial observation: %d", status)
			}
			setError(nil)
			store.selection.Destination = "town"
			store.afterSave = func() { setError(errors.New("refresh failed")) }
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_enter","params":{"destination":"shop_item"}}`, nil)
			if status != 200 || string(raw["success"]) != "true" || string(raw["context"]) != "null" || store.writes != 1 || f.writes != 0 {
				t.Fatalf("lost known outcome: %d %s", status, raw)
			}
			setError(nil)
			if status, response := navigationGET(t, router); status != 200 || response.Scene.Support.Observation != "details" || store.writes != 1 || f.writes != 0 {
				t.Fatalf("GET recovery: %d %+v", status, response)
			}
		})
	}
}

func TestShopSceneActorOwnershipAndExplicitPurchase(t *testing.T) {
	f, store, router := shopSceneRouter(t)
	store.selection = playercontext.Selection{Destination: "shop_weapon", Subject: playercontext.Subject{Kind: "item", ID: "weapon-01"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.expectedContext = ctx
	r := httptest.NewRequest(http.MethodGet, "/api/v1/characters/hero/context", nil).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer session")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("request context: %d %s", w.Code, w.Body.String())
	}
	f.expectedContext = nil
	for _, tc := range []struct {
		actor, token string
		status       int
	}{{"hero", "", 401}, {"other", "session", 403}, {"missing", "session", 404}} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/characters/"+tc.actor+"/context", nil)
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != tc.status || f.writes != 0 || store.writes != 0 {
			t.Fatalf("ownership: %d %s", w.Code, w.Body.String())
		}
	}
	_, response := navigationGET(t, router)
	product := decodeSceneData[ShopProductSceneData](t, response).Product
	i := slices.IndexFunc(response.AvailableActions, func(a ContextAction) bool { return a.Action == "shop_purchase" })
	if i < 0 || response.AvailableActions[i].ParamsTemplate["item_definition_id"] != "weapon-01" {
		t.Fatalf("purchase template: %+v", response.AvailableActions)
	}
	params := response.AvailableActions[i].ParamsTemplate
	body, err := json.Marshal(map[string]any{"action": "shop_purchase", "params": params})
	if err != nil {
		t.Fatal(err)
	}
	// Once the selection moves, the earlier offer no longer matches the scene.
	observed := store.selection
	store.selection = playercontext.Selection{Destination: "shop_item", Subject: playercontext.Subject{Kind: "item", ID: "item-001"}}
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", string(body), nil)
	if status != 409 || len(f.inv.Items) != 0 || f.char.Money != 100 {
		t.Fatalf("stale offer executed: %d %s", status, raw)
	}
	assertGatewayError(t, raw, "ACTION_UNAVAILABLE")
	store.selection = observed
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", string(body), nil)
	var result shopPurchaseResponse
	if err := json.Unmarshal(raw["result"], &result); err != nil {
		t.Fatal(err)
	}
	if status != 200 || len(f.inv.Items) != 1 || f.inv.Items[0].DefinitionID != "weapon-01" || f.char.Money != 100-product.RetailPrice || store.writes != 0 ||
		result.NPCMessage != "ありがとうよ！ほら、ヒノキの棒だ。しっかり握っていきな！" || result.TransferredToDepot {
		t.Fatalf("purchase redirected: %d %s %+v", status, raw, f.inv)
	}
}

// item.cgi himitsunomise: the hidden ＠ひみつのみせ moves a character with job
// level 7 or more from the item shop into the secret shop; nothing else enters it.
// Only the keeper's inspection offers it, to every character (shiraberu_npc).
func TestShopSecretShopEntryFromItemShopOnly(t *testing.T) {
	f, store, router := shopSceneRouter(t)
	f.char.JobLevel = 6
	store.selection = playercontext.Selection{Destination: "shop_item"}
	_, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("npc_inspect", `{}`), nil)
	if r := npcResult(t, raw); r.OfferedAction == nil || r.OfferedAction.Action != "shop_secretshop" {
		t.Fatalf("keeper inspection must offer ＠ひみつのみせ: %+v", r)
	}
	if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("shop_secretshop", `{}`), nil); status != 403 || store.selection.Destination != "shop_item" {
		t.Fatalf("unqualified move: %d %+v", status, store.selection)
	}

	f.char.JobLevel = 7
	if _, observation := navigationGET(t, router); offered(observation, "shop_secretshop") || slices.Contains(enterDestinations(t, observation), "secretshop") {
		t.Fatal("secret shop listed as a scene command or scene_enter destination")
	}
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("shop_secretshop", `{}`), nil)
	if got := tavernResult[HiddenEntryResult](t, raw); status != 200 || got.Message != "秘密の店への入り口を見つけました。" || store.selection.Destination != "secretshop" {
		t.Fatalf("secret shop move: %d %+v", status, got)
	}

	for _, scene := range []string{"shop_weapon", "town"} {
		store.selection = playercontext.Selection{Destination: scene}
		if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("shop_secretshop", `{}`), nil); status != 409 || store.selection.Destination != scene {
			t.Fatalf("move from %s: %d %+v", scene, status, store.selection)
		}
		if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("scene_enter", `{"destination":"secretshop"}`), nil); status != 403 || store.selection.Destination != scene {
			t.Fatalf("direct entry from %s: %d %+v", scene, status, store.selection)
		}
	}
}

// Shop talk uses each shop's original lines, filling in the actor's facts and
// a product from the actor's sales tier.
func TestShopWordsUseOriginalLinesWithLiveFacts(t *testing.T) {
	char := corecharacter.Character{Name: "勇者", Level: 12, JobLevel: 3, Stats: corecharacter.Stats{Attack: 40, Defense: 25}}
	for kind, want := range map[shop.ShopType][]string{
		shop.ShopTypeWeapon:    {"武器屋へようこそ！手ぶらじゃ魔物と渡り合えないぜ", "勇者、攻撃力40か。Lv.12の腕前としては大したもんだぜ！", "勇者はもう3回も転職してるんだな。場数を踏んだ相手には、とっておきの品も出してやるぜ！"},
		shop.ShopTypeArmor:     {"勇者さんの守備力は25ッスか！頼もしい守りッスね！"},
		shop.ShopTypeItem:      {"ようこそぉ、道具屋へいらっしゃいニャ！", "勇者たんはお野菜ばっかり食べる派ですかぁ？"},
		shop.ShopTypeAccessory: {"アクセサリー屋へようこそ。よそじゃお目にかかれない品ばかり揃えてあるわ"},
	} {
		words, err := shopWords(kind)(nil, context.Background(), char)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range want {
			if !slices.Contains(words, line) {
				t.Errorf("%s words lack %q: %v", kind, line, words)
			}
		}
		ids, _ := shop.GetSalesItemIDs(kind, char.JobLevel)
		catalog, _ := item.DefaultCatalog()
		if !slices.ContainsFunc(words, func(w string) bool {
			return slices.ContainsFunc(ids, func(id string) bool {
				def, err := catalog.FindByID(id)
				return err == nil && strings.Contains(w, def.Name)
			})
		}) {
			t.Errorf("%s words name no product of the actor's tier: %v", kind, words)
		}
	}
}

func TestShopSceneHidesSellWhenToolHandAmbiguous(t *testing.T) {
	f, store, router := shopSceneRouter(t)
	herb, _ := item.NewInstance("item-001", 1)
	hiyaku, _ := item.NewInstance("item-180", 1)
	f.inv.Items = []item.Instance{herb, hiyaku}
	for _, dest := range []string{"shop_item", "shop_accessory"} {
		store.selection = playercontext.Selection{Destination: dest}
		status, observation := navigationGET(t, router)
		if status != 200 {
			t.Fatalf("%s status = %d, want 200", dest, status)
		}
		if offered(observation, "shop_sell") {
			t.Fatalf("%s offered shop_sell with ambiguous tool hand", dest)
		}
		if data := decodeSceneData[ShopCatalogSceneData](t, observation); data.SaleOffer != nil {
			t.Fatalf("%s sale_offer = %+v, want nil", dest, data.SaleOffer)
		}
	}
}
