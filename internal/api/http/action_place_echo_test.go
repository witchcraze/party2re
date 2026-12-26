package http

import (
	"encoding/json"
	"testing"

	"github.com/witchcraze/party2re/internal/blacksmith"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// echoCase is one command and the actor and NPC rows legacy logs for it
// (lib/system.cgi:660-676 and each facility's $npc_com).
type echoCase struct{ action, params, actor, reply string }

func assertEcho(t *testing.T, log *fakePlaceLog, status int, raw map[string]json.RawMessage, tc echoCase) {
	t.Helper()
	if status != 200 || len(log.rows) != 2 || log.rows[1].Text != tc.actor || log.rows[0].Text != tc.reply {
		t.Fatalf("%s: %d %s rows %+v", tc.action, status, raw["error"], log.rows)
	}
}

func TestBlackMarketCommandsEcho(t *testing.T) {
	for _, tc := range []echoCase{
		{"blackmarket_sacrifice", `{"item_instance_id":"owned-item"}`, "＠ささげる>はやぶさの剣", "ほう、はやぶさの剣か……確かに珍しい品だ。約束どおり、レアポイントを付けておいた"},
		{"blackmarket_trade", `{"prize_id":"bm_prize_087"}`, "＠とりひき>時の砂", "取引は終わった……時の砂はお前の預かり所へ回しておいた"},
	} {
		log := &fakePlaceLog{}
		f := &blackMarketGatewayFixture{gatewayFixture: newGatewayFixture(t)}
		status, raw := gatewayRequest(t, f.router(t, timertest.NewMemoryService(), WithPlaceLog(log)), "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
		assertEcho(t, log, status, raw, tc)
	}
}

func TestFleaMarketCommandsEcho(t *testing.T) {
	// Go listings have no display number, so purchase and cancel name the item.
	for _, tc := range []echoCase{
		{"fleamarket_list", `{"item_id":"owned-item","price":300}`, "＠しゅっぴん>はやぶさの剣＠ねだん>300", "はやぶさの剣を300 Gで棚に並べておいたぞ。\nアイテム図鑑に旅人の服が加わりました。"},
		{"fleamarket_purchase", `{"listing_id":"listing-1"}`, "＠かう>3", "お買い上げありがとな！"},
		{"fleamarket_cancel", `{"listing_id":"listing-1"}`, "＠もどす>3", "出品を取り下げたぜ。はやぶさの剣は返しておいたぞ。"},
	} {
		log := &fakePlaceLog{}
		f := &fleaMarketGatewayFixture{gatewayFixture: newGatewayFixture(t)}
		status, raw := gatewayRequest(t, f.router(t, timertest.NewMemoryService(), WithPlaceLog(log)), "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
		assertEcho(t, log, status, raw, tc)
	}
}

func TestGemStoreCommandsEcho(t *testing.T) {
	for _, tc := range []echoCase{
		{"gemstore_buy", `{"gem_id":"gem_atk_1"}`, "＠かう>攻撃の天珠Ⅰ", "攻撃の天珠ⅠをHeroさんの宝石箱へ収めておきました。"},
		{"gemstore_sell", `{"item_id":"owned-gem"}`, "＠うる>攻撃の天珠Ⅰ", "攻撃の天珠Ⅰの買取額は250 Gでございます。"},
		{"gemstore_send", `{"recipient_name":"Friend","item_id":"owned-gem"}`, "＠おくる>攻撃の天珠Ⅰ＠あいて>Friend", "Friendさん宛てに攻撃の天珠Ⅰを発送いたしました。"},
		{"gemstore_synthesize", `{"recipe_id":"recipe-1"}`, "＠かこう>攻撃の天珠Ⅰ×天馬のたづな", "攻撃の天珠Ⅱに仕上がりました。宝石箱へ収めておきました。"},
		{"gemstore_appraise", `{"item_id":"orb"}`, "＠かんてい>宝珠", "拝見しました……こちらは攻撃の天珠Ⅰですね。Heroさんの宝石箱へ収めておきました。"},
		{"gemstore_sort", `{}`, "＠せいとん", "宝石箱の中をきれいに並べ替えておきました。"},
	} {
		log := &fakePlaceLog{}
		f := &gemStoreGatewayFixture{gatewayFixture: newGatewayFixture(t)}
		f.char.Name = "Hero"
		status, raw := gatewayRequest(t, f.router(t, timertest.NewMemoryService(), WithPlaceLog(log)), "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
		assertEcho(t, log, status, raw, tc)
	}
}

func TestBlacksmithCommandsEcho(t *testing.T) {
	for _, tc := range []echoCase{
		{"blacksmith_seal", `{"seal_id":2}`, "＠こくいん>" + blacksmith.Seals[1].Name, "よし、仕上がり上々だ！武器に【" + blacksmith.Seals[1].Name + "】の刻印を刻んだぜ！"},
		{"blacksmith_name", `{"target":"weapon","name":"名剣"}`, "＠なづける>武器＠なまえ>名剣", "武器に「名剣」と銘を打ったぜ。大事に使ってやりな！"},
		{"blacksmith_name", `{"target":"armor","name":"名剣"}`, "＠なづける>防具＠なまえ>名剣", "防具に「名剣」と銘を打ったぜ。大事に使ってやりな！"},
		{"blacksmith_deposit", `{}`, "＠あずける>武器", "名剣だな、確かに預かったぜ。大事にしまっておくよ"},
		{"blacksmith_withdraw", `{"slot":3}`, "＠ひきだす>古剣", "待たせたな、預かってた古剣だ。受け取ってくれ！"},
	} {
		log := &fakePlaceLog{}
		f := &blacksmithGatewayFixture{gatewayFixture: newGatewayFixture(t)}
		status, raw := gatewayRequest(t, f.router(t, timertest.NewMemoryService(), WithPlaceLog(log)), "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
		assertEcho(t, log, status, raw, tc)
	}
	// A held weapon is a logged reply that changes nothing (blacksmith.cgi:206-209).
	log := &fakePlaceLog{}
	f := &blacksmithGatewayFixture{gatewayFixture: newGatewayFixture(t)}
	f.executionErr = blacksmith.ErrWeaponSlotOccupied
	status, raw := gatewayRequest(t, f.router(t, timertest.NewMemoryService(), WithPlaceLog(log)), "hero", "session", "application/json", saleGatewayBody("blacksmith_withdraw", `{"slot":3}`), nil)
	assertEcho(t, log, status, raw, echoCase{"blacksmith_withdraw", "", "＠ひきだす>古剣", "手がふさがってるぜ。今の武器を外してから受け取りに来な！"})
}

func TestSecretShopPurchaseEchoes(t *testing.T) {
	log := &fakePlaceLog{}
	f := newSecretShopGatewayFixture(t)
	f.inv.Items = []coreitem.Instance{{ID: "held", DefinitionID: "item-015", Quantity: 1}}
	status, raw := f.request(f.router(timertest.NewMemoryService(), WithPlaceLog(log)), `{"item_id":"secret_item_herbal_root"}`)
	def, err := f.catalog.FindByID("item-010")
	if err != nil {
		t.Fatal(err)
	}
	name := def.Name
	assertEcho(t, log, status, raw, echoCase{"secretshop_purchase", "", "＠かう>" + name, name + "は" + f.char.Name + "の預かり所へ届けておいたメェ〜。"})
}

func TestShopCommandsEcho(t *testing.T) {
	log := &fakePlaceLog{}
	f, store, router := shopSceneRouter(t, WithPlaceLog(log))
	weapon, _ := coreitem.NewInstance("weapon-01", 1)
	f.inv.Items = []coreitem.Instance{weapon}
	store.selection.Destination = "shop_weapon"
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"shop_sell","params":{"shop_type":"weapon","item_instance_id":"`+weapon.ID+`"}}`, nil)
	assertEcho(t, log, status, raw, echoCase{"shop_sell", "", "＠うる>ヒノキの棒", "ヒノキの棒は5 Gで引き取ったぜ。ほら、代金だ！"})
	log.rows, f.char.Money = nil, 1000
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"shop_purchase","params":{"shop_type":"weapon","item_definition_id":"weapon-01"}}`, nil)
	assertEcho(t, log, status, raw, echoCase{"shop_purchase", "", "＠かう>ヒノキの棒", "ありがとうよ！ほら、ヒノキの棒だ。しっかり握っていきな！"})
}
