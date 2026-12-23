package http_test

import (
	"encoding/json"
	"strings"
	"testing"

	gamehttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/testutil/openapitest"
)

var checkOpenAPIPayload = openapitest.CheckPayload

func TestOpenAPIPayloadComposition(t *testing.T) {
	for _, tc := range []struct {
		name, schema, valid, invalid string
	}{
		{"allOf", `{"allOf":[{"type":"integer"},{"minimum":1}]}`, `1`, `0`},
		{"if/then", `{"if":{"properties":{"kind":{"const":"selected"}}},"then":{"required":["id"]}}`, `{"kind":"selected","id":"1"}`, `{"kind":"selected"}`},
		{"not", `{"not":{"required":["subject"]}}`, `{"kind":"town"}`, `{"subject":{}}`},
		{"oneOf no match", `{"oneOf":[{"type":"integer"},{"type":"null"}]}`, `null`, `"1"`},
		{"oneOf multiple matches", `{"oneOf":[{"type":"integer"},{"minimum":1}]}`, `0`, `1`},
		{"oneOf siblings", `{"type":"integer","oneOf":[{"const":1},{"const":"1"}]}`, `1`, `"1"`},
		{"anyOf siblings", `{"type":"integer","anyOf":[{"const":1},{"const":"1"}]}`, `1`, `"1"`},
		{"open by default", `{"type":"object","properties":{"id":{"type":"string"}}}`, `{"id":"1","extra":true}`, `{"id":1,"extra":true}`},
		{"explicitly open", `{"type":"object","properties":{"id":{"type":"string"}},"additionalProperties":true}`, `{"id":"1","extra":true}`, `{"id":1,"extra":true}`},
		{"typed additional properties", `{"type":"object","additionalProperties":{"type":"integer"}}`, `{"extra":1}`, `{"extra":true}`},
		{"conditional siblings", `{"properties":{"kind":{"const":"selected"},"id":{"type":"string"}},"additionalProperties":false,"if":{"properties":{"kind":{"const":"selected"}}},"then":{"required":["id"],"properties":{"id":{"minLength":1}}}}`, `{"kind":"selected","id":"1"}`, `{"kind":"selected","id":""}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := decodeGatewayFixture(t, tc.schema).(map[string]any)
			if err := checkOpenAPIPayload(nil, schema, decodeGatewayFixture(t, tc.valid)); err != nil {
				t.Fatalf("valid payload: %v", err)
			}
			if err := checkOpenAPIPayload(nil, schema, decodeGatewayFixture(t, tc.invalid)); err == nil {
				t.Fatal("accepted invalid payload")
			}
		})
	}
}

func TestOpenAPIGatewayResultConditions(t *testing.T) {
	schemas := gatewayFixtureSchemas(t)
	schema := schemas["CharacterActionSuccess"].(map[string]any)
	// Null context represents a committed action whose refresh failed.
	rescue := decodeGatewayFixture(t, `{"success":true,"action":"rescue_request","result":{"id":"rescue","character_id":"hero","reason":"stuck","penalty_seconds":180,"created_at":"2026-01-01T00:00:00Z"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
	if err := checkOpenAPIPayload(schemas, schema, rescue); err != nil {
		t.Fatalf("valid rescue result: %v", err)
	}
	rescue["action"] = "player_inspect"
	if err := checkOpenAPIPayload(schemas, schema, rescue); err == nil {
		t.Fatal("accepted a rescue result for player_inspect")
	}
	inspectResult, err := json.Marshal(gamehttp.PlayerInspection{Gems: []string{}, GemNames: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	inspect := decodeGatewayFixture(t, string(inspectResult))
	record := rescue["result"]
	rescue["result"] = inspect
	if err := checkOpenAPIPayload(schemas, schema, rescue); err != nil {
		t.Fatalf("valid player inspection: %v", err)
	}
	rescue["action"] = "rescue_request"
	if err := checkOpenAPIPayload(schemas, schema, rescue); err == nil {
		t.Fatal("accepted a player inspection for rescue_request")
	}
	rescue["result"] = record
	delete(record.(map[string]any), "id")
	if err := checkOpenAPIPayload(schemas, schema, rescue); err == nil {
		t.Fatal("accepted a rescue result without its ID")
	}

	t.Run("adventure and runs conditions", func(t *testing.T) {
		recoverPayload := decodeGatewayFixture(t, `{"success":true,"action":"run_recover","result":null,"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, recoverPayload); err != nil {
			t.Fatalf("valid null run_recover result: %v", err)
		}
		recoverPayload["result"] = decodeGatewayFixture(t, `{}`)
		if err := checkOpenAPIPayload(schemas, schema, recoverPayload); err == nil {
			t.Fatal("accepted empty object for run_recover")
		}

		leavePayload := decodeGatewayFixture(t, `{"success":true,"action":"party_leave","result":{"message":"戦闘から離脱しました。"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, leavePayload); err != nil {
			t.Fatalf("valid party_leave result: %v", err)
		}
		leavePayload["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, leavePayload); err == nil {
			t.Fatal("accepted undocumented property on RoomLeaveResult")
		}

		receiptPayload := decodeGatewayFixture(t, `{"success":true,"action":"run_chest","result":{"run_id":"run","command_id":"c1","version":2,"round":1,"disposition":"","box":{"id":"box-1","name":"宝箱","combat":{"hp":1000}},"recipient":{"pending":{"experience":0,"gold":0,"crystals":0},"conditional":{"experience":0,"gold":0,"crystals":0},"applied":{"experience":0,"gold":0,"crystals":0},"inspected":0},"monster_tames":[]},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, receiptPayload); err == nil {
			t.Fatal("accepted internal combat field on RunTreasureBox")
		}
	})

	t.Run("bank, depot, fleamarket and store conditions", func(t *testing.T) {
		withdraw := decodeGatewayFixture(t, `{"success":true,"action":"bank_withdraw","result":{"character_id":"hero","money":999999,"deposit":500,"amount":100,"actual_withdrawn":10,"refunded":90,"message":"100 Gをお渡しいたします。"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, withdraw); err != nil {
			t.Fatalf("valid bank_withdraw result: %v", err)
		}
		delete(withdraw["result"].(map[string]any), "refunded")
		if err := checkOpenAPIPayload(schemas, schema, withdraw); err == nil {
			t.Fatal("accepted bank_withdraw without refunded")
		}

		depotWithdraw := decodeGatewayFixture(t, `{"success":true,"action":"depot_withdraw","result":{"character_id":"hero","capacity":10,"ex_depot":1,"item_count":0,"items":[]},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, depotWithdraw); err != nil {
			t.Fatalf("valid depot_withdraw result without remittances: %v", err)
		}
		depotWithdraw["result"].(map[string]any)["collected_remittances"] = []any{map[string]any{"amount": json.Number("150"), "source": "depot_transfer", "sender_name": "Ann"}}
		if err := checkOpenAPIPayload(schemas, schema, depotWithdraw); err != nil {
			t.Fatalf("valid depot_withdraw result with remittances: %v", err)
		}
		depotWithdraw["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, depotWithdraw); err == nil {
			t.Fatal("accepted undocumented property on DepotWithdrawResult")
		}

		purchase := decodeGatewayFixture(t, `{"success":true,"action":"fleamarket_purchase","result":{"listing":{"id":"l1","number":3,"seller_character_id":"seller","seller_name":"Seller","item_id":"weapon-01","item_name":"はやぶさの剣","item_category":"weapon","enhancement_level":0,"price":300,"status":"sold","created_at":"2026-01-01T00:00:00Z"},"buyer_gold":700,"item_instance":{"ID":"item-1","DefinitionID":"weapon-01","Quantity":1,"EnhancementLevel":0}},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, purchase); err != nil {
			t.Fatalf("valid fleamarket_purchase result: %v", err)
		}
		purchase["result"].(map[string]any)["seller_gold"] = json.Number("999")
		if err := checkOpenAPIPayload(schemas, schema, purchase); err == nil {
			t.Fatal("accepted seller_gold on FleaMarketPurchaseResult")
		}

		clean := decodeGatewayFixture(t, `{"success":true,"action":"store_interior_clean","result":{},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, clean); err != nil {
			t.Fatalf("valid store_interior_clean result: %v", err)
		}
		clean["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, clean); err == nil {
			t.Fatal("accepted non-empty object on StoreInteriorCleanResult")
		}

		house := decodeGatewayFixture(t, `{"success":true,"action":"house_build","result":{"character_id":"hero","owner_name":"Hero","town_id":"town1","house_style":"001","expires_at":"2026-12-31T16:00:00Z"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, house); err != nil {
			t.Fatalf("valid house_build result: %v", err)
		}
		delete(house["result"].(map[string]any), "expires_at")
		if err := checkOpenAPIPayload(schemas, schema, house); err == nil {
			t.Fatal("accepted house_build without expires_at")
		}
	})

	t.Run("shops and crafting conditions", func(t *testing.T) {
		gemSend := decodeGatewayFixture(t, `{"success":true,"action":"gemstore_send","result":{"gem_box":{"character_id":"hero","capacity":5,"items":[]},"gem":{"id":"gem_atk_1","name":"攻撃の天珠Ⅰ","price":300,"slot_cost":1,"mp_cost":2,"description":"desc"},"recipient_character_id":"friend","recipient_character_name":"Friend","message":"送りました"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, gemSend); err != nil {
			t.Fatalf("valid gemstore_send result: %v", err)
		}
		gemSend["result"].(map[string]any)["recipient_gem_box"] = map[string]any{}
		if err := checkOpenAPIPayload(schemas, schema, gemSend); err == nil {
			t.Fatal("accepted recipient_gem_box on GemStoreSendResult")
		}

		gemSynth := decodeGatewayFixture(t, `{"success":true,"action":"gemstore_synthesize","result":{"gem_box":{"character_id":"hero","capacity":5,"items":[]},"created_gem":{"id":"","name":"","price":0,"slot_cost":0,"mp_cost":0,"description":""},"recipe":{"id":"r1","result_name":"res","material_1":"m1","material_2":"m2","result_id":"res_id","material_1_name":"M1","material_2_name":"M2"},"item_instance":{"ID":"","DefinitionID":"","Quantity":0,"EnhancementLevel":0},"message":"お持ちでないようですね"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, gemSynth); err != nil {
			t.Fatalf("valid gemstore_synthesize missing-materials result: %v", err)
		}
		gemSynth["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, gemSynth); err == nil {
			t.Fatal("accepted undocumented property on GemStoreSynthesizeResult")
		}

		shopSynth := decodeGatewayFixture(t, `{"success":true,"action":"shop_synthesize","result":{"recipe":{"id":"recipe-01","target":"t","product_name":"P","product_definition_id":"item-152","material1_name":"M1","material1_definition_id":"item-016","material2_name":"M2","material2_definition_id":"item-064","success_rate":30},"success":false,"used_hiyaku":false,"consumed_materials":null,"depot":{"character_id":"","ex_depot":0,"capacity":0,"items":null},"npc_message":"預かり所に揃っていないみたいね。"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, shopSynth); err != nil {
			t.Fatalf("valid shop_synthesize missing-materials result: %v", err)
		}
		delete(shopSynth["result"].(map[string]any), "npc_message")
		if err := checkOpenAPIPayload(schemas, schema, shopSynth); err == nil {
			t.Fatal("accepted shop_synthesize without npc_message")
		}

		deposit := decodeGatewayFixture(t, `{"success":true,"action":"blacksmith_deposit","result":{"deposit":{"id":"d1","character_id":"hero","slot":1,"item_definition_id":"weapon-01","seal_id":2,"custom_name":"名剣","created_at":"2026-01-01T00:00:00Z"},"message":"確かに預かったぜ。"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, deposit); err != nil {
			t.Fatalf("valid blacksmith_deposit result: %v", err)
		}
		deposit["result"].(map[string]any)["deposit"].(map[string]any)["name"] = "名剣"
		if err := checkOpenAPIPayload(schemas, schema, deposit); err == nil {
			t.Fatal("accepted scene name property on BlacksmithDeposit")
		}

		bmTrade := decodeGatewayFixture(t, `{"success":true,"action":"blackmarket_trade","result":{"character_id":"hero","prize_id":"bm_prize_087","item_definition_id":"item-087","item_name":"時の砂","cost":1,"is_u_rare":false,"remaining_rare":9,"remaining_u_rare":2,"message":"取引は終わった"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, bmTrade); err != nil {
			t.Fatalf("valid blackmarket_trade result without depot_instance_id: %v", err)
		}
		bmTrade["result"].(map[string]any)["depot_instance_id"] = "inst-1"
		if err := checkOpenAPIPayload(schemas, schema, bmTrade); err != nil {
			t.Fatalf("valid blackmarket_trade result with depot_instance_id: %v", err)
		}
		bmTrade["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, bmTrade); err == nil {
			t.Fatal("accepted undocumented property on BlackMarketTradeResult")
		}

		for _, action := range []string{"oracle_blackmarket", "shop_secretshop"} {
			hidden := decodeGatewayFixture(t, `{"success":true,"action":"`+action+`","result":{"selection":{"destination":"blackmarket","subject":{"target_kind":"","target_id":""},"offset":0,"limit":20},"message":"見つけました！"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
			if err := checkOpenAPIPayload(schemas, schema, hidden); err != nil {
				t.Fatalf("valid %s result: %v", action, err)
			}
			delete(hidden["result"].(map[string]any), "selection")
			if err := checkOpenAPIPayload(schemas, schema, hidden); err == nil {
				t.Fatalf("accepted %s without selection", action)
			}
		}

		skill := decodeGatewayFixture(t, `{"success":true,"action":"custom_skill_set","result":{"character_id":"hero","name":"ひっさつ","comment":"くらえ","cmp":5,"gems":["gem-1","",""],"updated_at":"2026-01-01T00:00:00Z"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, skill); err != nil {
			t.Fatalf("valid custom_skill_set result: %v", err)
		}
		skill["result"].(map[string]any)["gems"] = []any{"gem-1"}
		if err := checkOpenAPIPayload(schemas, schema, skill); err == nil {
			t.Fatal("accepted custom_skill_set with wrong gems length")
		}
	})

	t.Run("growth and entertainment conditions", func(t *testing.T) {
		godWish := decodeGatewayFixture(t, `{"success":true,"action":"god_wish","result":{"character":{"id":"hero","player_id":"p1","name":"Hero","job_id":"job-01","gender":"m","level":10,"experience":0,"money":100,"sp":5,"stats":{"max_hp":100,"max_mp":50,"hp":100,"mp":50,"attack":20,"defense":15,"agility":10}},"wish":{"id":"wish_lover","name":"恋人と巡り会いたい","realm":"heaven","description":"desc","available":true},"refused":true,"npc_speech":"人の心は私にも操れぬ。まずは自分から声をかけてみよ。"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, godWish); err != nil {
			t.Fatalf("valid refused god_wish result: %v", err)
		}
		delete(godWish["result"].(map[string]any), "npc_speech")
		if err := checkOpenAPIPayload(schemas, schema, godWish); err == nil {
			t.Fatal("accepted god_wish without npc_speech")
		}

		tavernFull := decodeGatewayFixture(t, `{"success":true,"action":"tavern_order","result":{"full":true,"hp_healed":0,"mp_healed":0,"current_hp":0,"current_mp":0,"remaining_gold":0,"tickets_awarded":0,"total_tickets":0,"message":"もうお腹いっぱいじゃない？"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, tavernFull); err != nil {
			t.Fatalf("valid full tavern_order result: %v", err)
		}
		tavernFull["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, tavernFull); err == nil {
			t.Fatal("accepted undocumented property on TavernOrderResult")
		}

		tavernCancel := decodeGatewayFixture(t, `{"success":true,"action":"tavern_delivery_cancel","result":{"delivery":null,"message":"デリバリーの予約を取り消しておいたわ"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, tavernCancel); err != nil {
			t.Fatalf("valid tavern_delivery_cancel result: %v", err)
		}

		takarakujiRefused := decodeGatewayFixture(t, `{"success":true,"action":"takarakuji_buy","result":{"purchased":false,"ticket":null,"message":"sold out"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, takarakujiRefused); err != nil {
			t.Fatalf("valid refused takarakuji_buy result: %v", err)
		}
		takarakujiBought := decodeGatewayFixture(t, `{"success":true,"action":"takarakuji_buy","result":{"purchased":true,"ticket":{"id":"t1","round_id":1,"character_id":"hero","purchased_at":"2026-01-01T00:00:00Z","won_rank":0},"remaining_gold":0,"message":"bought"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, takarakujiBought); err != nil {
			t.Fatalf("valid purchased takarakuji_buy result: %v", err)
		}
		takarakujiBought["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, takarakujiBought); err == nil {
			t.Fatal("accepted undocumented property on TakarakujiBuyResult")
		}

		slot := decodeGatewayFixture(t, `{"success":true,"action":"casino_slot","result":{"bet_coins":10,"reels":["Cherry","Note","Seven"],"is_win":false,"multiplier":0,"payout_coins":0,"net_coins":-10,"coins":990,"message":"miss"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, slot); err != nil {
			t.Fatalf("valid casino_slot result: %v", err)
		}
		slot["result"].(map[string]any)["reels"] = []any{"Cherry", "Note"}
		if err := checkOpenAPIPayload(schemas, schema, slot); err == nil {
			t.Fatal("accepted casino_slot with wrong reels length")
		}
		slot["result"].(map[string]any)["reels"] = []any{"Cherry", "Note", "Invalid"}
		if err := checkOpenAPIPayload(schemas, schema, slot); err == nil {
			t.Fatal("accepted casino_slot with invalid reel symbol")
		}

		withered := decodeGatewayFixture(t, `{"success":true,"action":"plantation_harvest","result":{"withered":true,"message":"金の種、残念だけど芽を出さずに枯れちゃった。"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, withered); err != nil {
			t.Fatalf("valid withered plantation_harvest result: %v", err)
		}
		yields := decodeGatewayFixture(t, `{"success":true,"action":"plantation_harvest","result":{"yields":[{"item_id":"item-001","item_name":"薬草","quantity":1}],"message":"見て、今日の収穫だよ！"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, yields); err != nil {
			t.Fatalf("valid yield plantation_harvest result: %v", err)
		}
		yields["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, yields); err == nil {
			t.Fatal("accepted undocumented property on PlantationResult")
		}

		contestEnter := decodeGatewayFixture(t, `{"success":true,"action":"contest_enter","result":{"entry":{"id":"e1","round":4,"character_id":"hero","character_name":"Hero","title":"春光","photo_id":"p1","capture":{"title":"広場","members":[],"logs":[]},"votes":0,"ranking":0,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"message":"エントリーしました","warning":"entry saved, but settlement scheduling failed"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, contestEnter); err != nil {
			t.Fatalf("valid contest_enter result: %v", err)
		}
		contestEnter["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, contestEnter); err == nil {
			t.Fatal("accepted undocumented property on ContestResult")
		}

		jobNull := decodeGatewayFixture(t, `{"success":true,"action":"job_change","result":{"character":{"id":"hero","player_id":"p1","name":"Hero","job_id":"job-05","gender":"m","level":1,"experience":0,"money":0,"sp":0,"stats":{"max_hp":100,"max_mp":50,"hp":100,"mp":50,"attack":20,"defense":15,"agility":10}},"job":{"character_id":"hero","current_job_id":"job-05","history":null,"mastered_jobs":null,"mastered_job_sp":null,"all_jobs_mastered":false},"message":"Heroよ、今日からお主は僧侶じゃ。腕を振るってこい！"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, jobNull); err != nil {
			t.Fatalf("valid job_change result with null slices/maps: %v", err)
		}
		jobPopulated := decodeGatewayFixture(t, `{"success":true,"action":"job_change","result":{"character":{"id":"hero","player_id":"p1","name":"Hero","job_id":"job-05","gender":"m","level":1,"experience":0,"money":0,"sp":0,"stats":{"max_hp":100,"max_mp":50,"hp":100,"mp":50,"attack":20,"defense":15,"agility":10}},"job":{"character_id":"hero","current_job_id":"job-05","history":[{"from_job_id":"job-01","to_job_id":"job-05"}],"mastered_jobs":["job-01"],"mastered_job_sp":{"job-01":10},"recorded_job_sp":{"job-01":10},"recorded_job_ids":["job-01"],"all_jobs_mastered":false},"message":"Heroよ、今日からお主は僧侶じゃ。腕を振るってこい！"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, jobPopulated); err != nil {
			t.Fatalf("valid job_change result with populated maps: %v", err)
		}
		jobPopulated["result"].(map[string]any)["job"].(map[string]any)["mastered_job_sp"] = map[string]any{"job-01": "bad"}
		if err := checkOpenAPIPayload(schemas, schema, jobPopulated); err == nil {
			t.Fatal("accepted non-integer value in mastered_job_sp")
		}
	})

	t.Run("home and guild conditions", func(t *testing.T) {
		const charJSON = `{"id":"hero","player_id":"p1","name":"Hero","job_id":"job-01","gender":"m","level":1,"experience":0,"money":0,"sp":0,"stats":{"max_hp":100,"max_mp":50,"hp":100,"mp":50,"attack":20,"defense":15,"agility":10}}`

		chapelPray := decodeGatewayFixture(t, `{"success":true,"action":"chapel_pray","result":{"blessing":{"character_id":"hero","active_blessing":"GOLD","prayed_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"message":"Heroの「お金がほしい」という願い、私も一緒にお祈りしました。"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, chapelPray); err != nil {
			t.Fatalf("valid chapel_pray result: %v", err)
		}
		chapelPray["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, chapelPray); err == nil {
			t.Fatal("accepted undocumented property on ChapelPrayResult")
		}

		homeSleep := decodeGatewayFixture(t, `{"success":true,"action":"home_sleep","result":{"sleeping":true,"duration_seconds":300,"remaining_seconds":300,"home_character_id":"hero","character_name":"Hero","message":"Heroは布団をかぶり、眠りにつきました。"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, homeSleep); err != nil {
			t.Fatalf("valid home_sleep result: %v", err)
		}
		delete(homeSleep["result"].(map[string]any), "message")
		if err := checkOpenAPIPayload(schemas, schema, homeSleep); err == nil {
			t.Fatal("accepted home_sleep without message")
		}

		homeWake := decodeGatewayFixture(t, `{"success":true,"action":"home_wake","result":{"recovered":false,"message":"Heroはすでに目覚めています","character":`+charJSON+`},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, homeWake); err != nil {
			t.Fatalf("valid home_wake result: %v", err)
		}
		homeWake["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, homeWake); err == nil {
			t.Fatal("accepted undocumented property on HomeWakeResult")
		}

		itemInspect := decodeGatewayFixture(t, `{"success":true,"action":"home_item_use","result":{"action":"inspect","item_name":"はやぶさの剣","kind":1,"consumed":false,"deferred":false,"inspection":{"power":10,"weight":3,"price":500},"character":`+charJSON+`,"message":"武器名：はやぶさの剣 / 強さ：10 / 重さ：3 / 価格：500G"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, itemInspect); err != nil {
			t.Fatalf("valid home_item_use inspect result: %v", err)
		}
		itemDeferred := decodeGatewayFixture(t, `{"success":true,"action":"home_item_use","result":{"action":"consumed","item_name":"基本錬金レシピ","kind":3,"consumed":true,"deferred":true,"outcome":{"effect":"recipe_learned","amount":0,"recipe":{"base_name":"薬草","material_name":"水"}},"character":`+charJSON+`,"message":"Heroは新しい錬金の組み合わせを覚えました。【薬草 × 水 ＝ ？？？】"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, itemDeferred); err != nil {
			t.Fatalf("valid home_item_use recipe_learned result: %v", err)
		}
		itemRewards := decodeGatewayFixture(t, `{"success":true,"action":"home_item_use","result":{"action":"consumed","item_name":"太古の財宝","kind":3,"consumed":true,"deferred":true,"outcome":{"effect":"reward_items","amount":0,"items":["薬草"]},"character":`+charJSON+`,"message":"太古の財宝から薬草が出てきました。"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, itemRewards); err != nil {
			t.Fatalf("valid home_item_use reward_items result: %v", err)
		}
		itemVeteranNegative := decodeGatewayFixture(t, `{"success":true,"action":"home_item_use","result":{"action":"no_effect","item_name":"歴戦の褒章","kind":3,"consumed":false,"deferred":false,"outcome":{"effect":"no_effect","amount":-50},"character":`+charJSON+`,"message":"何も起こりませんでした。"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, itemVeteranNegative); err != nil {
			t.Fatalf("valid home_item_use negative amount result: %v", err)
		}
		itemRewards["result"].(map[string]any)["action"] = "invalid"
		if err := checkOpenAPIPayload(schemas, schema, itemRewards); err == nil {
			t.Fatal("accepted invalid action enum on HomeItemUseResult")
		}
		itemDeferred["result"].(map[string]any)["outcome"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, itemDeferred); err == nil {
			t.Fatal("accepted undocumented property on HomeItemOutcome")
		}

		for _, tc := range []struct {
			name, payload, dropField string
		}{
			{"home_color", `{"success":true,"action":"home_color","result":{"color":"#FF3333"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "color"},
			{"home_phrase_forget", `{"success":true,"action":"home_phrase_forget","result":{"phrase_id":"p1"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "phrase_id"},
			{"home_notice_ack", `{"success":true,"action":"home_notice_ack","result":{"notice_ids":["n1"]},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "notice_ids"},
			{"home_token_issue", `{"success":true,"action":"home_token_issue","result":{"secret":"p2_sk_x","created_at":"2026-01-01T00:00:00Z","expires_at":"2026-02-01T00:00:00Z"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "secret"},
			{"home_letter_read", `{"success":true,"action":"home_letter_read","result":{"letter_id":"l1"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "letter_id"},
			{"home_letter_delete", `{"success":true,"action":"home_letter_delete","result":{"letter_id":"l1"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "letter_id"},
			{"home_phrase_teach", `{"success":true,"action":"home_phrase_teach","result":{"id":"p1","character_id":"hero","phrase":"こんにちは","created_at":"2026-01-01T00:00:00Z"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "phrase"},
			{"home_letter_send", `{"success":true,"action":"home_letter_send","result":{"id":"l1","sender_character_id":"hero","sender_name":"Hero","recipient_character_id":"mage","recipient_name":"Mage","content":"やあ","color":"#FFFFFF","is_read":false,"read_at":null,"is_deleted_by_sender":false,"is_deleted_by_recipient":false,"created_at":"2026-01-01T00:00:00Z"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "content"},
			{"home_image_update", `{"success":true,"action":"home_image_update","result":{"character_id":"hero","avatar_url":"","aura_effect":1,"updated_at":"2026-01-01T00:00:00Z"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "aura_effect"},
			{"home_profile_update", `{"success":true,"action":"home_profile_update","result":{"character_id":"hero","avatar_url":"","aura_effect":0,"bio_data":{"hobby":"散歩"},"updated_at":"2026-01-01T00:00:00Z"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "character_id"},
		} {
			valid := decodeGatewayFixture(t, tc.payload).(map[string]any)
			if err := checkOpenAPIPayload(schemas, schema, valid); err != nil {
				t.Fatalf("valid %s result: %v", tc.name, err)
			}
			valid["result"].(map[string]any)["extra"] = true
			if err := checkOpenAPIPayload(schemas, schema, valid); err == nil {
				t.Fatalf("accepted undocumented property on %s", tc.name)
			}
			delete(valid["result"].(map[string]any), "extra")
			delete(valid["result"].(map[string]any), tc.dropField)
			if err := checkOpenAPIPayload(schemas, schema, valid); err == nil {
				t.Fatalf("accepted %s missing %s", tc.name, tc.dropField)
			}
		}

		guildCreate := decodeGatewayFixture(t, `{"success":true,"action":"guild_create","result":{"npc_name":"@支配人","message":"「新月」の設立を承認いたしました。おめでとうございます！","character":`+charJSON+`,"guild":{"id":"g1","name":"新月","leader_character_id":"hero","points":0,"notice":"","color":"#FFFFFF","bgimg":"none.gif","mark":"0","last_active_at":"2026-01-01T00:00:00Z","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"selection":{"destination":"guild","subject":{"target_kind":"","target_id":""},"offset":0,"limit":20}},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, guildCreate); err != nil {
			t.Fatalf("valid guild_create result: %v", err)
		}
		guildCreate["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, guildCreate); err == nil {
			t.Fatal("accepted undocumented property on GuildResult")
		}

		guildAssignStale := decodeGatewayFixture(t, `{"success":true,"action":"guild_assign","result":{"npc_name":"@銀の盾","message":"勇者さんはすでに別のギルドの一員です。申請を一覧から外しました。","outcome":"stale_application_removed"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, guildAssignStale); err != nil {
			t.Fatalf("valid guild_assign stale result: %v", err)
		}
		guildAssignRetitle := decodeGatewayFixture(t, `{"success":true,"action":"guild_assign","result":{"npc_name":"@銀の盾","message":"","outcome":"retitled"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, guildAssignRetitle); err != nil {
			t.Fatalf("valid guild_assign retitled result: %v", err)
		}
		guildAssignRetitle["result"].(map[string]any)["outcome"] = "unknown"
		if err := checkOpenAPIPayload(schemas, schema, guildAssignRetitle); err == nil {
			t.Fatal("accepted unknown outcome enum on GuildResult")
		}
	})

	t.Run("navigation, npc and social conditions", func(t *testing.T) {
		sceneEnterAlchemy := decodeGatewayFixture(t, `{"success":true,"action":"scene_enter","result":{"destination":"alchemy","subject":{"target_kind":"","target_id":""},"offset":0,"limit":20,"alchemy_claim":{"recipe":{"id":"r1","name":"エリクサー","result_item_definition_id":"item-001","result_quantity":1,"ingredients":[{"definition_id":"item-002","quantity":1}]},"created_item":{"ID":"i1","DefinitionID":"item-001","Quantity":1,"EnhancementLevel":0},"total_crafts":1,"message":"完成したぞい！"}},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, sceneEnterAlchemy); err != nil {
			t.Fatalf("valid scene_enter alchemy_claim result: %v", err)
		}
		sceneEnterRecord := decodeGatewayFixture(t, `{"success":true,"action":"scene_enter","result":{"destination":"home_adventure_record","subject":{"target_kind":"","target_id":""},"offset":0,"limit":20,"adventure_record":{"total_clears":100,"unlocks":{"try":true,"calm":false,"hard":false,"image":true,"avatar":false},"newly_unlocked":["try","image"]}},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, sceneEnterRecord); err != nil {
			t.Fatalf("valid scene_enter adventure_record result: %v", err)
		}

		npcInspect := decodeGatewayFixture(t, `{"success":true,"action":"npc_inspect","result":{"npc_name":"@道具屋","dialogue":"奥に秘密の扉があるようだ…","private":true,"offered_action":{"action":"scene_enter","label":"秘密の店","category":"navigation","style":"secondary","required_params":["destination"],"params_schema":{"type":"object","additionalProperties":false,"properties":{"destination":{"const":"secretshop"}},"required":["destination"]},"params_template":{"destination":"secretshop"}}},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, npcInspect); err != nil {
			t.Fatalf("valid npc_inspect result: %v", err)
		}

		casinoInviteWhisper := decodeGatewayFixture(t, `{"success":true,"action":"casino_room_invite","result":{"text":"＠さそう>peer play","private":true},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, casinoInviteWhisper); err != nil {
			t.Fatalf("valid casino_room_invite whisper result: %v", err)
		}
		casinoInviteWhisper["result"].(map[string]any)["private"] = false
		if err := checkOpenAPIPayload(schemas, schema, casinoInviteWhisper); err == nil {
			t.Fatal("accepted private: false on InviteResult")
		}
		casinoInviteCandidates := decodeGatewayFixture(t, `{"success":true,"action":"casino_room_invite","result":{"message":"招待する相手を選んでください。","candidates":[{"kind":"character","name":"peer","color":"#FFFFFF","icon_url":"","aura_effect":0}]},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, casinoInviteCandidates); err != nil {
			t.Fatalf("valid casino_room_invite candidates result: %v", err)
		}

		helperRenewOnly := decodeGatewayFixture(t, `{"success":true,"action":"helper_complete","result":{"completed_quest":null,"renewed":[],"message":""},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, helperRenewOnly); err != nil {
			t.Fatalf("valid helper_complete renew-only result: %v", err)
		}
		helperResolved := decodeGatewayFixture(t, `{"success":true,"action":"helper_complete","result":{"completed_quest":{"id":"q1","title":"依頼1","kind":3,"target_id":"item-001","target_name":"やくそう","required_count":1,"reward_item_id":"item-128","is_rare":false,"is_guild":false,"expires_at":"2026-01-07T00:00:00Z","completed_at":"2026-01-02T00:00:00Z","completed_by":"hero","created_at":"2026-01-01T00:00:00Z","reward_name":"応用錬金レシピ"},"renewed":[{"id":"q2","title":"古い依頼","kind":3,"target_id":"item-002","target_name":"上薬草","required_count":1,"reward_item_id":"item-130","is_rare":false,"is_guild":false,"expires_at":"2026-01-01T00:00:00Z","created_at":"2025-12-26T00:00:00Z"}],"message":"受け取りました"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, helperResolved); err != nil {
			t.Fatalf("valid helper_complete resolved result: %v", err)
		}
		helperResolved["result"].(map[string]any)["renewed"].([]any)[0].(map[string]any)["reward_name"] = "extra"
		if err := checkOpenAPIPayload(schemas, schema, helperResolved); err == nil {
			t.Fatal("accepted reward_name on HelperRenewedQuest")
		}

		for _, tc := range []struct {
			name, payload, dropField string
		}{
			{"scene_enter", `{"success":true,"action":"scene_enter","result":{"destination":"bank","subject":{"target_kind":"","target_id":""},"offset":0,"limit":20},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "destination"},
			{"scene_home", `{"success":true,"action":"scene_home","result":{"destination":"home","subject":{"target_kind":"home","target_id":"other"},"offset":0,"limit":20},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "subject"},
			{"scene_select", `{"success":true,"action":"scene_select","result":{"destination":"shop_weapon","subject":{"target_kind":"item","target_id":"weapon-01"},"offset":0,"limit":20},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "subject"},
			{"scene_page", `{"success":true,"action":"scene_page","result":{"destination":"shop_weapon","subject":{"target_kind":"","target_id":""},"offset":20,"limit":20},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "offset"},
			{"scene_back", `{"success":true,"action":"scene_back","result":{"destination":"town","subject":{"target_kind":"","target_id":""},"offset":0,"limit":20},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "limit"},
			{"npc_talk", `{"success":true,"action":"npc_talk","result":{"npc_name":"@町娘","dialogue":"こんにちは","private":false},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "dialogue"},
			{"park_divinate", `{"success":true,"action":"park_divinate","result":{"npc_name":"@町娘","dialogue":"大吉です","private":false},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "npc_name"},
			{"secretshop_puffpuff", `{"success":true,"action":"secretshop_puffpuff","result":{"npc_name":"@お姉さん","dialogue":"ぱふぱふ","private":false},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "private"},
			{"casino_room_create", `{"success":true,"action":"casino_room_create","result":{"room_id":"r1"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "room_id"},
			{"casino_room_join", `{"success":true,"action":"casino_room_join","result":{"room_id":"r1"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "room_id"},
			{"casino_room_spectate", `{"success":true,"action":"casino_room_spectate","result":{"room_id":"r1"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "room_id"},
			{"casino_room_start", `{"success":true,"action":"casino_room_start","result":{"room_id":"r1"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "room_id"},
			{"casino_room_action", `{"success":true,"action":"casino_room_action","result":{"room_id":"r1"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "room_id"},
			{"casino_room_kick", `{"success":true,"action":"casino_room_kick","result":{"room_id":"r1"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "room_id"},
			{"casino_room_leave", `{"success":true,"action":"casino_room_leave","result":{"room_id":"r1"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "room_id"},
			{"exile_petition", `{"success":true,"action":"exile_petition","result":{"id":"p1","applicant_id":"hero","applicant_name":"Hero","target_id":"bad","target_name":"Bad","reason":"暴言","created_at":"2026-01-01T00:00:00Z","votes":[]},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "reason"},
			{"exile_approve", `{"success":true,"action":"exile_approve","result":{"withdrawn":[],"petition":{"id":"p1","applicant_id":"a1","applicant_name":"Ann","target_id":"bad","target_name":"Bad","reason":"暴言","created_at":"2026-01-01T00:00:00Z","votes":[]},"approvals":2,"oppositions":0},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "withdrawn"},
			{"exile_oppose", `{"success":true,"action":"exile_oppose","result":{"withdrawn":[],"approvals":1,"oppositions":10,"verdict":"acquitted"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "oppositions"},
			{"place_say", `{"success":true,"action":"place_say","result":{"text":"hello","private":false},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "text"},
			{"place_whisper", `{"success":true,"action":"place_whisper","result":{"text":"＠ささやき>Bob hi","private":true},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`, "private"},
		} {
			valid := decodeGatewayFixture(t, tc.payload).(map[string]any)
			if err := checkOpenAPIPayload(schemas, schema, valid); err != nil {
				t.Fatalf("valid %s result: %v", tc.name, err)
			}
			valid["result"].(map[string]any)["extra"] = true
			if err := checkOpenAPIPayload(schemas, schema, valid); err == nil {
				t.Fatalf("accepted undocumented property on %s", tc.name)
			}
			delete(valid["result"].(map[string]any), "extra")
			delete(valid["result"].(map[string]any), tc.dropField)
			if err := checkOpenAPIPayload(schemas, schema, valid); err == nil {
				t.Fatalf("accepted %s missing %s", tc.name, tc.dropField)
			}
		}

		for _, action := range []string{"presence_enter", "presence_refresh"} {
			empty := decodeGatewayFixture(t, `{"success":true,"action":"`+action+`","result":{},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
			if err := checkOpenAPIPayload(schemas, schema, empty); err != nil {
				t.Fatalf("valid %s result: %v", action, err)
			}
			empty["result"].(map[string]any)["extra"] = true
			if err := checkOpenAPIPayload(schemas, schema, empty); err == nil {
				t.Fatalf("accepted undocumented property on the %s result", action)
			}
		}
	})
}

func TestOpenAPIDungeonRunObservation(t *testing.T) {
	schemas := gatewayFixtureSchemas(t)
	schema := schemas["RunSceneData"].(map[string]any)["properties"].(map[string]any)["dungeon"].(map[string]any)
	view := dungeon.RoomObservation{
		DungeonID: "map13", Round: 2, RoundLimit: 100, Floor: 1, FloorName: "Altar",
		Map: &dungeon.MapView{Radius: 1, Tiles: [][]string{{"floor"}}},
	}
	for _, tc := range []struct {
		name    string
		target  *dungeon.ChannelTarget
		withMap bool
	}{
		{"ordinary", nil, true},
		{"disclosed target", &dungeon.ChannelTarget{Channels: []string{"red"}, RerolledSince: true}, true},
		{"unavailable map", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observed := view
			observed.ChannelTarget = tc.target
			if !tc.withMap {
				observed.Map = nil
			}
			body, err := json.Marshal(observed)
			if err != nil {
				t.Fatal(err)
			}
			payload := decodeGatewayFixture(t, string(body)).(map[string]any)
			if err := checkOpenAPIPayload(schemas, schema, payload); err != nil {
				t.Fatal(err)
			}
			delete(payload, "map")
			if err := checkOpenAPIPayload(schemas, schema, payload); err == nil {
				t.Fatal("accepted a Dungeon observation without its map field")
			}
		})
	}
}

func TestOpenAPICasinoRoomObservation(t *testing.T) {
	schemas := gatewayFixtureSchemas(t)
	schema := schemas["CasinoRoomObservation"].(map[string]any)
	base := casino.RoomObservation{
		RoomSummary: casino.RoomSummary{
			ID: "r1", Name: "table", LeaderName: "Hero", MemberNames: []string{"Hero", "Peer"},
			GameType: casino.GameTypeDoppel, Speed: casino.SpeedFast,
			MaxPlayers: 4, Rate: 10, Status: casino.RoomStatusWaiting, ParticipantCount: 2,
		},
		LeaderCharacterID: "hero",
		CurrentBet:        10,
		MaxBet:            10,
	}
	for _, tc := range []struct {
		name  string
		count int
		valid bool
	}{
		{"omitted when zero", 0, true},
		{"in-progress doppel count", 2, true},
		{"below minimum", 1, false},
		{"above maximum", 9, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obs := base
			obs.StartingPlayerCount = tc.count
			if tc.count > 0 {
				obs.Status = casino.RoomStatusInProgress
				obs.Round = 1
			}
			body, err := json.Marshal(obs)
			if err != nil {
				t.Fatal(err)
			}
			payload := decodeGatewayFixture(t, string(body)).(map[string]any)
			if err := checkOpenAPIPayload(schemas, schema, payload); (err == nil) != tc.valid {
				t.Fatalf("count=%d valid=%t: %v", tc.count, tc.valid, err)
			}
		})
	}
}

func gatewayFixtureSchemas(t *testing.T) map[string]any {
	t.Helper()
	root := decodeGatewayFixture(t, string(gamehttp.OpenAPISpec())).(map[string]any)
	return root["components"].(map[string]any)["schemas"].(map[string]any)
}

func decodeGatewayFixture(t *testing.T, raw string) any {
	t.Helper()
	var value any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestOpenAPIRunCommandIDContract(t *testing.T) {
	schemas := gatewayFixtureSchemas(t)
	requestSchema := schemas["CharacterActionRequest"].(map[string]any)
	allOf := requestSchema["allOf"].([]any)

	actions := []string{
		"adventure_start",
		"challenge_start",
		"dungeon_start",
		"sealing_join",
		"run_operation",
		"run_chest",
		"run_exit",
		"run_recover",
	}
	byAction := map[string]map[string]any{}
	for _, entry := range allOf {
		cond := entry.(map[string]any)
		action := cond["if"].(map[string]any)["properties"].(map[string]any)["action"].(map[string]any)["const"].(string)
		byAction[action] = cond["then"].(map[string]any)["properties"].(map[string]any)["params"].(map[string]any)
	}

	valid128Bytes := strings.Repeat("界", 42) + "ab"
	for _, action := range actions {
		t.Run(action, func(t *testing.T) {
			paramsSchema, ok := byAction[action]
			if !ok {
				t.Fatalf("missing action %s in CharacterActionRequest", action)
			}
			prop := paramsSchema["properties"].(map[string]any)["command_id"].(map[string]any)
			if prop["minLength"] != json.Number("1") || prop["maxLength"] != json.Number("128") {
				t.Fatalf("unexpected length bounds: %+v", prop)
			}
			if _, ok := prop["pattern"].(string); !ok {
				t.Fatalf("missing nonblank pattern on %s.command_id: %+v", action, prop)
			}
			desc, _ := prop["description"].(string)
			for _, want := range []string{"non-whitespace", "128 UTF-8 bytes", "multibyte"} {
				if !strings.Contains(desc, want) {
					t.Fatalf("%s.command_id description %q missing %q", action, desc, want)
				}
			}
			for _, invalid := range []string{"", "   ", "\t", "\u3000"} {
				if err := checkOpenAPIPayload(schemas, prop, invalid); err == nil {
					t.Fatalf("schema accepted blank command_id %q", invalid)
				}
			}
			for _, valid := range []string{"k1", " k1 ", valid128Bytes} {
				if err := checkOpenAPIPayload(schemas, prop, valid); err != nil {
					t.Fatalf("schema rejected valid command_id %q: %v", valid, err)
				}
			}
		})
	}
}
