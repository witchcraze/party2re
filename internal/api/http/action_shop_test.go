package http

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/altar"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/secretshop"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestShopSellUsesObservedHandOffer(t *testing.T) {
	f, store, router := shopSceneRouter(t)
	weapon, _ := coreitem.NewInstance("weapon-01", 1)
	f.inv.Items = []coreitem.Instance{weapon}
	f.char.Money = 1
	store.selection.Destination = "shop_armor"
	if _, response := navigationGET(t, router); slices.ContainsFunc(response.AvailableActions, func(a ContextAction) bool { return a.Action == "shop_sell" }) {
		t.Fatal("armor shop offered to buy a weapon")
	}
	store.selection.Destination = "shop_weapon"
	_, response := navigationGET(t, router)
	data := decodeSceneData[ShopCatalogSceneData](t, response)
	i := slices.IndexFunc(response.AvailableActions, func(a ContextAction) bool { return a.Action == "shop_sell" })
	if data.SaleOffer == nil || *data.SaleOffer != (shop.SaleOffer{ItemInstanceID: weapon.ID, ItemDefinitionID: "weapon-01", Name: "ヒノキの棒", Payout: 5}) ||
		i < 0 || response.AvailableActions[i].ParamsTemplate["item_instance_id"] != weapon.ID || response.AvailableActions[i].ParamsTemplate["shop_type"] != "weapon" {
		t.Fatalf("sale offer: %+v %+v", data.SaleOffer, response.AvailableActions)
	}
	// The weapon shop's scene fixes shop_type, so another shop cannot be named from it.
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"shop_sell","params":{"shop_type":"item","item_instance_id":"`+weapon.ID+`"}}`, nil)
	if status != 409 || !strings.Contains(string(raw["error"]), "ACTION_UNAVAILABLE") || len(f.inv.Items) != 1 || f.char.Money != 1 {
		t.Fatalf("weapon shop sold through the item shop: %d %s", status, raw)
	}
	store.selection.Destination = "shop_item"
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"shop_sell","params":{"shop_type":"item","item_instance_id":"`+weapon.ID+`"}}`, nil)
	if status != 409 || !strings.Contains(string(raw["error"]), "SHOP_ITEM_NOT_IN_HAND") || len(f.inv.Items) != 1 || f.char.Money != 1 {
		t.Fatalf("item shop bought a weapon: %d %s", status, raw)
	}
	store.selection.Destination = "shop_weapon"
	body, err := json.Marshal(map[string]any{"action": "shop_sell", "params": response.AvailableActions[i].ParamsTemplate})
	if err != nil {
		t.Fatal(err)
	}
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", string(body), nil)
	var result shopSaleResponse
	if err := json.Unmarshal(raw["result"], &result); err != nil {
		t.Fatal(err)
	}
	if status != 200 || len(f.inv.Items) != 0 || f.char.Money != 6 || result != (shopSaleResponse{ItemInstanceID: weapon.ID, Quantity: 1, TotalPayout: 5, NPCMessage: "ヒノキの棒は5 Gで引き取ったぜ。ほら、代金だ！"}) {
		t.Fatalf("sale: %d %s", status, raw)
	}
}

func TestShopSellRejectsAmbiguousToolHand(t *testing.T) {
	f, store, router := shopSceneRouter(t)
	herb, _ := coreitem.NewInstance("item-001", 1)
	hiyaku, _ := coreitem.NewInstance("item-180", 1)
	f.inv.Items = []coreitem.Instance{herb, hiyaku}
	f.char.Money = 100
	for _, tc := range []struct {
		scene    string
		shopType string
	}{
		{"shop_item", "item"},
		{"shop_accessory", "accessory"},
	} {
		store.selection.Destination = tc.scene
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"shop_sell","params":{"shop_type":"`+tc.shopType+`","item_instance_id":"`+herb.ID+`"}}`, nil)
		if status != 409 || !strings.Contains(string(raw["error"]), "SHOP_AMBIGUOUS_TOOL_HAND") || f.writes != 0 || f.char.Money != 100 || len(f.inv.Items) != 2 {
			t.Fatalf("%s ambiguous shop_sell: %d %s", tc.scene, status, raw)
		}
	}
}

type shopCommandService struct {
	ShopService
	batch      []shop.BatchPurchaseItemRequest
	synthesize string
	registered []string
	err        error
}

func (s *shopCommandService) PurchaseInShop(context.Context, string, shop.ShopType, string) (shop.PurchaseResult, error) {
	return shop.PurchaseResult{ItemName: "銅の剣", Registered: s.registered}, s.err
}

func (s *shopCommandService) BatchPurchase(_ context.Context, _ string, kind shop.ShopType, items []shop.BatchPurchaseItemRequest) (shop.BatchPurchaseResult, error) {
	s.batch = items
	purchased := make([]coreitem.Instance, len(items))
	for i, it := range items {
		purchased[i] = coreitem.Instance{DefinitionID: it.ItemDefinitionID, Quantity: it.Quantity}
	}
	return shop.BatchPurchaseResult{
		Character: corecharacter.Character{Name: "Hero"}, TotalPrice: 40,
		Purchased: purchased, ItemNames: map[string]string{"item-001": "薬草"},
	}, s.err
}

func (s *shopCommandService) Synthesize(_ context.Context, _ string, target string) (shop.SynthesisResult, error) {
	s.synthesize = target
	return shop.SynthesisResult{Recipe: shop.SynthesisRecipe{ProductName: "ルビーのうでわ"}, Success: true, UsedHiyaku: true}, s.err
}

var nbsp12 = strings.Repeat("\u00a0", 12)

func TestShopBatchPurchaseAndSynthesisCommands(t *testing.T) {
	stub := &shopCommandService{}
	f, store, router := shopSceneRouter(t, func(h *Handler) {
		stub.ShopService = h.shops
		h.shops = stub
	})
	f.char.Name = "Hero"
	for _, tc := range []struct {
		scene, body, message string
	}{
		{"shop_item", `{"action":"shop_batch_purchase","params":{"shop_type":"item","items":[{"item_definition_id":"item-001","quantity":2}]}}`, "お買い上げありがとうニャ！全部まとめてHeroニャンの預かり所へ届けておいたニャ。\n-------購入リスト-------\n" + nbsp12 + "薬草\n" + nbsp12 + "薬草\n---------------------\n" + nbsp12 + "計：40 G"},
		{"shop_accessory", `{"action":"shop_synthesize","params":{"recipe_target":"ruby"}}`, "合成の秘薬のおかげで、ルビーのうでわが仕上がったわ。預かり所に届けてあるから確認してね。"},
	} {
		store.selection = playercontext.Selection{Destination: tc.scene}
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", tc.body, nil)
		var result struct {
			PurchasedCount int    `json:"purchased_count"`
			NPCMessage     string `json:"npc_message"`
		}
		if err := json.Unmarshal(raw["result"], &result); err != nil {
			t.Fatal(err)
		}
		if status != 200 || result.NPCMessage != tc.message {
			t.Fatalf("%s: %d %s", tc.body, status, raw)
		}
		if tc.scene == "shop_item" && result.PurchasedCount != 2 {
			t.Fatalf("purchased_count = %d, want 2", result.PurchasedCount)
		}
	}
	if len(stub.batch) != 1 || stub.batch[0] != (shop.BatchPurchaseItemRequest{ItemDefinitionID: "item-001", Quantity: 2}) || stub.synthesize != "ruby" {
		t.Fatalf("inputs: %+v %q", stub.batch, stub.synthesize)
	}
}

// The pre-decode text check and typed decoding must read the same value: an
// exact duplicate is rejected by outer RFC 7493 decoding, and a case-different
// key still has its unsafe text rejected and cannot match a struct field.
func TestShopBatchPurchaseDuplicateKeyCannotBypassTextCheck(t *testing.T) {
	stub := &shopCommandService{}
	_, store, router := shopSceneRouter(t, func(h *Handler) {
		stub.ShopService = h.shops
		h.shops = stub
	})
	store.selection = playercontext.Selection{Destination: "shop_item"}

	// Exact duplicate key inside nested params is rejected at outer decodeJSON (400 transport error).
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"shop_batch_purchase","params":{"shop_type":"item","items":[{"item_definition_id":"item-001\u202e","item_definition_id":null,"quantity":1}]}}`, nil)
	if status != 400 || stub.batch != nil {
		t.Fatalf("exact duplicate: %d %s, executed %+v", status, raw, stub.batch)
	}
	if _, ok := raw["context"]; ok {
		t.Fatal("context exposed on transport rejection")
	}

	// Case-different keys are distinct RFC 7493 members: both unsafe text and unknown-case keys return 400 INVALID_ACTION_PARAMS.
	for _, items := range []string{
		`[{"item_definition_id":"item-001\u202e","ITEM_DEFINITION_ID":null,"quantity":1}]`,
		`[{"item_definition_id":"item-001","ITEM_DEFINITION_ID":null,"quantity":1}]`,
	} {
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"shop_batch_purchase","params":{"shop_type":"item","items":`+items+`}}`, nil)
		if status != 400 || stub.batch != nil {
			t.Fatalf("%s: %d %s, executed %+v", items, status, raw, stub.batch)
		}
		assertGatewayError(t, raw, "INVALID_ACTION_PARAMS")
	}
}

// Missing materials are a logged reply that changes nothing (accessory.cgi:204-206).
func TestShopSynthesisMissingMaterialsIsALoggedReply(t *testing.T) {
	log := &fakePlaceLog{}
	stub := &shopCommandService{err: shop.ErrMaterialsNotFound}
	_, store, router := shopSceneRouter(t, func(h *Handler) {
		stub.ShopService = h.shops
		h.shops = stub
	}, WithPlaceLog(log))
	store.selection = playercontext.Selection{Destination: "shop_accessory"}
	recipe := shop.AllSynthesisRecipes()[0]
	// Any accepted selector logs the legacy target, never the internal ID.
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"shop_synthesize","params":{"recipe_target":"`+recipe.ID+`"}}`, nil)
	want := "預かり所に" + recipe.Material1Name + "と" + recipe.Material2Name + "が揃っていないみたいね。用意してから出直して。"
	if status != 200 || len(log.rows) != 2 || log.rows[0].Text != want || log.rows[1].Text != "＠ごうせい>"+recipe.Target {
		t.Fatalf("%d %s rows %+v", status, raw["error"], log.rows)
	}
}

func TestShopCommandsRejectInvalidInputsWithoutWrites(t *testing.T) {
	f, store, router := shopSceneRouter(t)
	f.char.Money = 1000
	for _, tc := range []struct {
		scene, body string
		status      int
		code        string
	}{
		{"shop_weapon", `{"action":"shop_purchase","params":{"shop_type":"weapon"}}`, 400, ""},
		{"shop_weapon", `{"action":"shop_purchase","params":{"shop_type":"weapon","item_definition_id":"weapon-01","character_id":"other"}}`, 400, ""},
		{"shop_weapon", `{"action":"shop_purchase","params":{"shop_type":"secret","item_definition_id":"weapon-01"}}`, 409, "ACTION_UNAVAILABLE"},
		{"town", `{"action":"shop_purchase","params":{"shop_type":"weapon","item_definition_id":"weapon-01"}}`, 409, "ACTION_UNAVAILABLE"},
		{"shop_weapon", `{"action":"shop_purchase","params":{"shop_type":"weapon","item_definition_id":"weapon-01","quantity":1}}`, 400, ""},
		{"shop_weapon", `{"action":"shop_sell","params":{"shop_type":"weapon","item_instance_id":"missing"}}`, 404, "SHOP_ITEM_NOT_OWNED"},
		{"shop_accessory", `{"action":"shop_batch_purchase","params":{"shop_type":"accessory","items":[{"item_definition_id":"item-143","quantity":1}]}}`, 409, "ACTION_UNAVAILABLE"},
		{"shop_item", `{"action":"shop_batch_purchase","params":{"shop_type":"item","items":[]}}`, 400, "SHOP_EMPTY_PURCHASE_LIST"},
		{"shop_item", `{"action":"shop_batch_purchase","params":{"shop_type":"item","items":[{"item_definition_id":"item-001","quantity":25},{"item_definition_id":"item-001","quantity":25}]}}`, 400, "SHOP_INVALID_QUANTITY"},
	} {
		store.selection = playercontext.Selection{Destination: tc.scene}
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", tc.body, nil)
		var failure struct {
			Error ErrorDetail `json:"error"`
		}
		if err := json.Unmarshal(raw["error"], &failure.Error); err != nil {
			t.Fatal(err)
		}
		if status != tc.status || (tc.code != "" && failure.Error.Code != tc.code) || f.writes != 0 || f.char.Money != 1000 {
			t.Fatalf("%s: %d %s", tc.body, status, raw)
		}
	}
}

func TestShopRejectionKeepsStorageFailuresUnexpected(t *testing.T) {
	if status, _ := shopActionRejection(corecharacter.ErrNotFound); status != 404 {
		t.Fatalf("missing character: %d", status)
	}
	if status, detail := shopActionRejection(shop.ErrAmbiguousToolHand); status != 409 || detail.Code != "SHOP_AMBIGUOUS_TOOL_HAND" {
		t.Fatalf("ambiguous tool hand: %d %+v", status, detail)
	}
	// Unmapped errors take the Gateway's 500 EXECUTION_FAILED path (#2018).
	for _, err := range []error{errors.New("storage down"), context.Canceled} {
		if status, _ := shopActionRejection(err); status != 0 {
			t.Fatalf("%v mapped to known rejection %d", err, status)
		}
	}
}

type shopDepotStub struct {
	dep depot.Depot
}

func (s *shopDepotStub) FindByCharacterID(context.Context, string) (depot.Depot, error) {
	return s.dep, nil
}
func (s *shopDepotStub) FindByCharacterIDForUpdate(context.Context, string) (depot.Depot, error) {
	return s.dep, nil
}
func (s *shopDepotStub) Save(_ context.Context, dep depot.Depot) error {
	s.dep = dep
	return nil
}

func TestShopSynthesizeHTTPUsesCleanRoomNamesOnly(t *testing.T) {
	catalog, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	f := &shopSceneRepository{gatewayFixture: newGatewayFixture(t), catalog: catalog}
	hiyaku, _ := coreitem.NewInstance("item-180", 1)
	f.inv = coreinventory.Inventory{CharacterID: "hero", Items: []coreitem.Instance{hiyaku}}

	dep, err := depot.NewDepotWithCapacity("hero", 50, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mat1, _ := coreitem.NewInstance("item-177", 1)
	mat2, _ := coreitem.NewInstance("item-144", 1)
	_ = dep.AddItem(mat1)
	_ = dep.AddItem(mat2)
	depotStub := &shopDepotStub{dep: dep}

	svc, err := shop.NewService(f, f, shopSceneDefinitions{f}, tradetest.Shop(), shop.WithDepotRepository(depotStub), shop.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	svc.SetHelperProvider(f)
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "shop_accessory"}}
	pc := contexttest.NewService(f.gatewayFixture, f.gatewayFixture, timertest.NewMemoryService(),
		testNavigation(store, playercontext.SceneDefinition{ID: "town", Pageable: true}, playercontext.SceneDefinition{
			ID: "shop_accessory", Parent: "town", SubjectKind: "item", Pageable: true,
			SubjectAvailable: func(context.Context, string, string) (bool, error) { return true, nil },
		}))
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, svc, WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture })
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()

	// Legacy recipe name must be rejected.
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"shop_synthesize","params":{"recipe_target":"ピオリムの書"}}`, nil)
	if status != 404 {
		t.Fatalf("legacy recipe target status = %d, want 404: %s", status, raw)
	}
	assertGatewayError(t, raw, "SHOP_RECIPE_NOT_FOUND")

	// Clean-room target must succeed and omit legacy_name from the JSON payload.
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"shop_synthesize","params":{"recipe_target":"全体敏捷強化の魔導書"}}`, nil)
	if status != 200 {
		t.Fatalf("clean-room recipe target status = %d: %s", status, raw)
	}
	if strings.Contains(string(raw["result"]), `"legacy_name"`) {
		t.Fatalf("synthesis response exposed legacy_name: %s", raw["result"])
	}
	var result shopSynthesizeResponse
	if err := json.Unmarshal(raw["result"], &result); err != nil {
		t.Fatal(err)
	}
	if !result.Success || result.Recipe.ID != "recipe-41" || result.Recipe.Target != "全体敏捷強化の魔導書" ||
		result.Recipe.ProductName != "全体敏捷強化の魔導書" || result.NPCMessage != "合成の秘薬のおかげで、全体敏捷強化の魔導書が仕上がったわ。預かり所に届けてあるから確認してね。" {
		t.Fatalf("unexpected synthesis response: %+v", result)
	}
}

func TestShopKeeperRepliesPreserveDestinationAndVoice(t *testing.T) {
	depotAcc := shopLines[shop.ShopTypeAccessory].depot("命の指輪", "Hero")
	if depotAcc != "命の指輪はHeroの預かり所へ回しておいたわ。あとで預かり所を確認してね。" {
		t.Fatalf("accessory depot reply: %q", depotAcc)
	}
	if strings.Contains(depotAcc, "装備") || strings.Contains(depotAcc, "身につけ") || strings.Contains(depotAcc, "着て") {
		t.Fatalf("accessory depot reply implies equipment: %q", depotAcc)
	}
	weaponHand := shopLines[shop.ShopTypeWeapon].hand("銅の剣", "Hero")
	armorHand := shopLines[shop.ShopTypeArmor].hand("皮の鎧", "Hero")
	if weaponHand == armorHand || !strings.Contains(weaponHand, "だ。") || !strings.Contains(armorHand, "ッス") {
		t.Fatalf("weapon/armor voices not distinct: %q / %q", weaponHand, armorHand)
	}
	weaponSale := shopLines[shop.ShopTypeWeapon].sale("銅の剣", 120)
	armorSale := shopLines[shop.ShopTypeArmor].sale("皮の鎧", 80)
	if !strings.Contains(weaponSale, "銅の剣") || !strings.Contains(weaponSale, "120 G") ||
		!strings.Contains(armorSale, "皮の鎧") || !strings.Contains(armorSale, "80 G") {
		t.Fatalf("sale payout facts missing: %q / %q", weaponSale, armorSale)
	}
	if got := shopInspects[shop.ShopTypeWeapon]; got == shopInspects[shop.ShopTypeArmor] || !strings.Contains(shopInspects[shop.ShopTypeArmor], "ッス") {
		t.Fatalf("inspect voices not distinct: %q / %q", got, shopInspects[shop.ShopTypeArmor])
	}
}

func TestShopPurchaseAtZeroGoldReturnsServiceRejection(t *testing.T) {
	f, store, router := shopSceneRouter(t)
	f.char.Money = 0
	store.selection = playercontext.Selection{Destination: "shop_weapon"}

	status, obs := navigationGET(t, router)
	if status != 200 || !slices.ContainsFunc(obs.AvailableActions, func(a ContextAction) bool { return a.Action == "shop_purchase" }) {
		t.Fatalf("shop_purchase not offered at 0 G: %d %+v", status, obs.AvailableActions)
	}

	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"shop_purchase","params":{"shop_type":"weapon","item_definition_id":"weapon-01"}}`, nil)
	assertGatewayError(t, raw, "SHOP_INSUFFICIENT_FUNDS")
	if status != 400 || f.writes != 0 || len(f.inv.Items) != 0 || f.char.Money != 0 {
		t.Fatalf("expected 400 SHOP_INSUFFICIENT_FUNDS without writes: status=%d writes=%d items=%d money=%d body=%s", status, f.writes, len(f.inv.Items), f.char.Money, raw)
	}
	assertGatewayContext(t, raw)
}

// add_collection's line follows only a purchase that registered something (weapon.cgi:69–73).
func TestShopPurchaseNamesRegisteredItems(t *testing.T) {
	hand := shopLines[shop.ShopTypeWeapon].hand("銅の剣", "Hero")
	for _, tc := range []struct {
		registered []string
		want       string
	}{{[]string{"銅の剣"}, hand + "\nアイテム図鑑に銅の剣が加わりました。"}, {nil, hand}} {
		_, store, router := shopSceneRouter(t, func(h *Handler) {
			h.shops = &shopCommandService{ShopService: h.shops, registered: tc.registered}
		})
		store.selection = playercontext.Selection{Destination: "shop_weapon"}
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"shop_purchase","params":{"shop_type":"weapon","item_definition_id":"weapon-02"}}`, nil)
		if got := tavernResult[shopPurchaseResponse](t, raw); status != 200 || got.NPCMessage != tc.want {
			t.Fatalf("%d %s", status, raw)
		}
	}
	secret := toSecretShopPurchaseResponse(&secretshop.PurchaseResult{Registered: []string{"銅の剣"}})
	wish := altarWishReply(altar.WishResult{DeliveredTo: "inventory", Registered: []string{"銅の剣"}})
	for _, reply := range []string{secret.placeEcho().reply, secret.NPCMessage, wish.placeEcho().reply} {
		if !strings.HasSuffix(reply, "\nアイテム図鑑に銅の剣が加わりました。") {
			t.Errorf("reply %q does not name the registration", reply)
		}
	}
}
