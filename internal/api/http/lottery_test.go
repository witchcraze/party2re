package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/lotterytest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type lotteryFixture struct {
	*gatewayFixture
	raffleStatus lottery.RaffleStatus
	ticketErr    error
	status       lottery.TakarakujiStatus
	statusErr    error
	purchased    bool
	boughtErr    error
	goldLeft     int
	raffle       lottery.RaffleResult
	remaining    int
}

func (f *lotteryFixture) GetRaffleStatus(context.Context, string) (lottery.RaffleStatus, error) {
	return f.raffleStatus, f.ticketErr
}

func (f *lotteryFixture) PlayRaffle(ctx context.Context, actor string) (lottery.RaffleResult, int, corecharacter.Character, error) {
	_, err := f.execute(ctx, actor, 0)
	return f.raffle, f.remaining, f.char, err
}

func (f *lotteryFixture) GetTakarakujiStatus(context.Context) (lottery.TakarakujiStatus, error) {
	return f.status, f.statusErr
}

func (f *lotteryFixture) BuyTakarakujiTicket(ctx context.Context, actor string) (lottery.TakarakujiPurchaseResult, error) {
	_, err := f.execute(ctx, actor, 0)
	// 2026-11-20T15:00Z is 2026/11/21 00:00 JST.
	return lottery.TakarakujiPurchaseResult{Ticket: lottery.TakarakujiTicket{ID: "t1", CharacterID: actor}, RemainingGold: f.goldLeft,
		DrawDate: time.Date(2026, 11, 20, 15, 0, 0, 0, time.UTC)}, err
}

func (f *lotteryFixture) HasPurchasedTakarakuji(context.Context, string) (bool, error) {
	return f.purchased, f.boughtErr
}

func (f *lotteryFixture) router(t *testing.T, destination string, options ...Option) (*gatewayNavigationStore, http.Handler) {
	return f.routerWithLottery(t, destination, f, options...)
}

func (f *lotteryFixture) routerWithLottery(t *testing.T, destination string, service LotteryService, options ...Option) (*gatewayNavigationStore, http.Handler) {
	t.Helper()
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: destination}}
	timers := timertest.NewMemoryService()
	pc := contexttest.NewService(f.gatewayFixture, f.gatewayFixture, timers, testNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true}, playercontext.SceneDefinition{ID: "bank", Parent: "town"},
		playercontext.SceneDefinition{ID: "lottery", Parent: "town"}, playercontext.SceneDefinition{ID: "takarakuji", Parent: "town"}), playercontext.WithActionWait(timers, time.Minute))
	opts := append([]Option{WithLottery(service), WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture }}, options...)
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return store, h.Router()
}

func newLotteryFixture(t *testing.T) *lotteryFixture {
	f := &lotteryFixture{
		gatewayFixture: newGatewayFixture(t),
		raffleStatus: lottery.RaffleStatus{
			Tickets:    7,
			RaffleType: lottery.RaffleStandard,
			Cost:       3,
			Prizes: []lottery.RafflePrizeTier{
				{Tier: lottery.PrizeTierGrand, Color: "#FFCC33", ColorName: "金", ItemDefinitionID: "item-027", Name: "賢者の悟り"},
				{Tier: lottery.PrizeTier1st, Color: "#FF3333", ColorName: "赤", ItemDefinitionID: "item-030", Name: "精霊の守り"},
				{Tier: lottery.PrizeTier2nd, Color: "#CC66FF", ColorName: "紫", ItemDefinitionID: "item-033", Name: "粘体の心"},
				{Tier: lottery.PrizeTier3rd, Color: "#FFFF00", ColorName: "黄", ItemDefinitionID: "item-023", Name: "小さなメダル"},
				{Tier: lottery.PrizeTier4th, Color: "#FF33FF", ColorName: "桃", Group: lottery.RafflePrizeGroupSeeds},
				{Tier: lottery.PrizeTier5th, Color: "#6666FF", ColorName: "青", ItemDefinitionID: "item-012", Name: "祈りの指輪"},
				{Tier: lottery.PrizeTier6th, Color: "#33FF33", ColorName: "緑", ItemDefinitionID: "item-125", Name: "福袋"},
			},
		},
		status: lottery.TakarakujiStatus{RoundID: 3, TicketPrice: 30000, MaxTickets: 20, SoldCount: 8, RemainingTickets: 12,
			DrawDate: time.Date(2026, 11, 20, 15, 0, 0, 0, time.UTC), Prizes: []lottery.TakarakujiPrizeItem{}},
	}
	f.char.Name = "勇者"
	return f
}

type raffleTicketStubRepo struct {
	lottery.Repository
	tickets int
}

func (r *raffleTicketStubRepo) GetRaffleTickets(context.Context, string) (int, error) {
	return r.tickets, nil
}

func TestRaffleHallObservesCouponsAndPrizeTable(t *testing.T) {
	f := newLotteryFixture(t)
	store, router := f.router(t, "lottery", WithPlaceLog(&fakePlaceLog{}))
	status, observation := navigationGET(t, router)
	data := decodeSceneData[LotterySceneData](t, observation)
	if status != 200 || observation.Scene.Title != "福引所" || observation.Scene.Support.Observation != "details" ||
		data.Tickets != 7 || data.Special || data.Cost != 3 || len(data.Prizes) != 7 ||
		data.Prizes[2].Name != "粘体の心" || data.Prizes[4].Name != "種系" || data.Prizes[6].Name != "福袋" {
		t.Fatalf("raffle hall: %d %+v", status, data)
	}
	for _, action := range []string{"lottery_raffle", "npc_talk", "npc_inspect", "place_say", "scene_back"} {
		if !offered(observation, action) {
			t.Fatalf("missing choice %s", action)
		}
	}
	f.raffleStatus = lottery.RaffleStatus{
		Tickets:    300,
		RaffleType: lottery.RaffleSpecial,
		Cost:       300,
		Prizes:     []lottery.RafflePrizeTier{{Tier: lottery.PrizeTier1st, Color: "gold", Group: lottery.RafflePrizeGroupOrbs}},
	}
	_, observation = navigationGET(t, router)
	if data := decodeSceneData[LotterySceneData](t, observation); !data.Special || data.Cost != 300 || len(data.Prizes) != 1 ||
		data.Prizes[0].Rank != "１等" || data.Prizes[0].Name != "オーブ" {
		t.Fatalf("special raffle: %+v", data)
	}
	f.ticketErr = errors.New("private coupon read")
	if status, observation := navigationGET(t, router); status != 500 || observation.Scene.Data != nil {
		t.Fatalf("partial observation: %d", status)
	}
	if store.writes != 0 || f.executions != 0 {
		t.Fatalf("GET wrote: %d %d", store.writes, f.executions)
	}
}

func TestRaffleHallScreenUsesServiceForBothModes(t *testing.T) {
	catalog, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	repo := &raffleTicketStubRepo{tickets: 299}
	svc, err := lottery.NewService(repo, lotterytest.WithStubs(), lottery.WithItemDefinitionProvider(catalog), lottery.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	f := newLotteryFixture(t)
	_, router := f.routerWithLottery(t, "lottery", svc, WithPlaceLog(&fakePlaceLog{}))

	status, observation := navigationGET(t, router)
	data := decodeSceneData[LotterySceneData](t, observation)
	if status != 200 || data.Tickets != 299 || data.Special || data.Cost != lottery.StandardRaffleCost || len(data.Prizes) != 7 {
		t.Fatalf("standard mode screen: %d %+v", status, data)
	}
	if data.Prizes[2].Rank != "２等" || data.Prizes[2].Name != "粘体の心" || data.Prizes[4].Name != "種系" || data.Prizes[6].Name != "福袋" {
		t.Fatalf("standard mode prizes: %+v", data.Prizes)
	}

	repo.tickets = 300
	status, observation = navigationGET(t, router)
	data = decodeSceneData[LotterySceneData](t, observation)
	if status != 200 || data.Tickets != 300 || !data.Special || data.Cost != lottery.SpecialRaffleCost || len(data.Prizes) != 1 {
		t.Fatalf("special mode screen: %d %+v", status, data)
	}
	if data.Prizes[0].Rank != "１等" || data.Prizes[0].Color != "gold" || data.Prizes[0].Name != "オーブ" {
		t.Fatalf("special mode prizes: %+v", data.Prizes)
	}
}

func TestTakarakujiShopObservesTheRound(t *testing.T) {
	f := newLotteryFixture(t)
	f.purchased = true
	_, router := f.router(t, "takarakuji")
	status, observation := navigationGET(t, router)
	data := decodeSceneData[TakarakujiSceneData](t, observation)
	if status != 200 || observation.Scene.Title != "宝くじ屋" || data.RoundID != 3 || data.RemainingTickets != 12 ||
		data.DrawDateLabel != "2026/11/21" || !data.Purchased || !offered(observation, "takarakuji_buy") {
		t.Fatalf("takarakuji shop: %d %+v", status, data)
	}
	f.boughtErr = errors.New("private ticket read")
	if status, observation := navigationGET(t, router); status != 500 || observation.Scene.Data != nil {
		t.Fatalf("purchase read failure became a partial observation: %d", status)
	}
	f.boughtErr, f.statusErr = nil, errors.New("private round read")
	if status, observation := navigationGET(t, router); status != 500 || observation.Scene.Data != nil {
		t.Fatalf("partial observation: %d", status)
	}
}

func TestRaffleMessages(t *testing.T) {
	seed := lottery.RafflePrize{Tier: lottery.PrizeTier4th, Name: "不思議な木の実", Color: "#FF33FF", ColorName: "桃", ItemDefinitionID: "item-017"}
	miss := lottery.RafflePrize{Tier: lottery.PrizeTierMiss, Name: "なし", Color: "#FFFFFF", ColorName: "白"}
	grand := lottery.RafflePrize{Tier: lottery.PrizeTierGrand, Name: "賢者の悟り", ColorName: "金", ItemDefinitionID: "item-027"}
	first := lottery.RafflePrize{Tier: lottery.PrizeTier1st, Name: "精霊の守り", ColorName: "赤", ItemDefinitionID: "item-030"}
	sixth := lottery.RafflePrize{Tier: lottery.PrizeTier6th, Name: "福袋", ColorName: "緑", ItemDefinitionID: "item-125"}
	gold := lottery.RafflePrize{Tier: lottery.PrizeTierGrand, Name: "妖精の粉", ColorName: "ゴールド", ItemDefinitionID: "item-090"}
	blank := lottery.RafflePrize{Tier: lottery.PrizeTierMiss, Name: "なし", ColorName: "ホワイト"}
	orb := lottery.RafflePrize{Tier: lottery.PrizeTier2nd, Name: "レッドオーブ", Color: "red", ColorName: "レッド", ItemDefinitionID: "item-061"}
	for _, tc := range []struct {
		name      string
		res       lottery.RaffleResult
		remaining int
		want      string
	}{
		{"hand", lottery.RaffleResult{RaffleType: lottery.RaffleStandard, TicketsUsed: 3, Prize: seed}, 4,
			"さあ、何が出るかな……【桃スライム】！ やりましたね。４等の不思議な木の実です。どうぞ、このままお持ちください。"},
		{"depot", lottery.RaffleResult{RaffleType: lottery.RaffleSpecial, TicketsUsed: 300, Prize: orb, TransferredToDepot: true}, 0,
			"さあ、何が出るかな……【レッドオーブ】！ 見事な輝きですねえ。当たりはレッドオーブです！ 勇者さんの預かり所へ届けておきますね。"},
		{"grand", lottery.RaffleResult{RaffleType: lottery.RaffleStandard, TicketsUsed: 3, Prize: grand}, 0,
			"さあ、何が出るかな……【金スライム】！ き、金！？ 本当に入ってたんだ……。失礼しました、特賞の賢者の悟りです！ どうぞ、このままお持ちください。"},
		{"first", lottery.RaffleResult{RaffleType: lottery.RaffleStandard, TicketsUsed: 3, Prize: first}, 0,
			"さあ、何が出るかな……【赤スライム】！ これはお見事！ １等の精霊の守りですよ！ どうぞ、このままお持ちください。"},
		{"sixth", lottery.RaffleResult{RaffleType: lottery.RaffleStandard, TicketsUsed: 3, Prize: sixth}, 0,
			"さあ、何が出るかな……【緑スライム】！ 小さくても当たりは当たり。６等の福袋です。どうぞ、このままお持ちください。"},
		{"special grand", lottery.RaffleResult{RaffleType: lottery.RaffleSpecial, TicketsUsed: 300, Prize: gold}, 0,
			"さあ、何が出るかな……【ゴールドオーブ】！ こ、これはゴールド！？ 入れた覚えは……いえ、何でもありません。当たりの妖精の粉を差し上げます！ どうぞ、このままお持ちください。"},
		{"miss special", lottery.RaffleResult{RaffleType: lottery.RaffleSpecial, TicketsUsed: 300, Prize: blank}, 250,
			"さあ、何が出るかな……【ホワイトオーブ】！ 残念、この色に賞品はないんです。またのお越しをお待ちしています。"},
		{"miss again", lottery.RaffleResult{RaffleType: lottery.RaffleStandard, TicketsUsed: 3, Prize: miss}, 7,
			"さあ、何が出るかな……【白スライム】！ 残念、この色に賞品はないんです。同じ福引なら、あと2回引けますよ。"},
		{"miss last", lottery.RaffleResult{RaffleType: lottery.RaffleStandard, TicketsUsed: 3, Prize: miss}, 2,
			"さあ、何が出るかな……【白スライム】！ 残念、この色に賞品はないんです。またのお越しをお待ちしています。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLotteryFixture(t)
			f.raffle, f.remaining = tc.res, tc.remaining
			log := &fakePlaceLog{}
			_, router := f.router(t, "lottery", WithPlaceLog(log))
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("lottery_raffle", `{}`), nil)
			if strings.HasPrefix(tc.name, "miss") {
				if log.writes != 0 || waitMS(t, raw) != 0 {
					t.Fatalf("private miss: %+v wait %d", log.rows, waitMS(t, raw))
				}
			} else {
				assertEcho(t, log, status, raw, echoCase{action: "lottery_raffle", actor: "＠ふくびき", reply: tc.want})
				if waitMS(t, raw) == 0 {
					t.Fatal("win released wait")
				}
			}
			if got := tavernResult[LotteryRaffleResult](t, raw); status != 200 || got.Message != tc.want || got.RemainingTickets != tc.remaining {
				t.Fatalf("raffle: %d %q", status, got.Message)
			}
		})
	}
}

func TestTakarakujiPurchaseReplies(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		purchased bool
		want      string
	}{
		{"bought", nil, true, "まいどー！ 抽選は2026/11/21。当たった人の預かり所に賞品を届けるよー。"},
		{"sold out", lottery.ErrSoldOut, false, "ごめんねー、今回の券はもう残ってないんだ。"},
		{"one each", lottery.ErrAlreadyPurchased, false, "今回の券はもう持ってるよね。一人一枚までだよー。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLotteryFixture(t)
			f.char.Money = 0 // sold-out and one-per-person come before funds
			f.executionErr = tc.err
			log := &fakePlaceLog{}
			_, router := f.router(t, "takarakuji", WithPlaceLog(log))
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("takarakuji_buy", `{}`), nil)
			assertEcho(t, log, status, raw, echoCase{action: "takarakuji_buy", actor: "＠かう>たからくじ", reply: tc.want})
			got := tavernResult[TakarakujiBuyResult](t, raw)
			if status != 200 || f.executions != 1 || got.Purchased != tc.purchased || got.Message != tc.want || (got.Ticket != nil) != tc.purchased {
				t.Fatalf("buy: %d %+v", status, got)
			}
			// A purchase reports the remaining gold even when it is 0G; refusals omit it.
			var rawResult map[string]json.RawMessage
			if err := json.Unmarshal(raw["result"], &rawResult); err != nil {
				t.Fatal(err)
			}
			if gold, ok := rawResult["remaining_gold"]; ok != tc.purchased || (ok && string(gold) != "0") {
				t.Fatalf("remaining_gold %s present=%v", gold, ok)
			}
		})
	}
}

func TestLotteryCommandErrors(t *testing.T) {
	for _, tc := range []struct {
		scene, action string
		err           error
		code, text    string
		status        int
	}{
		{"lottery", "lottery_raffle", lottery.ErrInsufficientTickets, "LOTTERY_INSUFFICIENT_TICKETS", "Not enough raffle tickets (3 required).", 409},
		{"takarakuji", "takarakuji_buy", lottery.ErrInsufficientGold, "TAKARAKUJI_INSUFFICIENT_GOLD", "Insufficient gold.", 409},
		{"lottery", "lottery_raffle", errors.New("private storage failure"), "EXECUTION_FAILED", "", 500},
	} {
		t.Run(tc.code, func(t *testing.T) {
			f := newLotteryFixture(t)
			f.executionErr = fmt.Errorf("private wrapped: %w", tc.err)
			log := &fakePlaceLog{}
			_, router := f.router(t, tc.scene, WithPlaceLog(log))
			status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(tc.action, `{}`), nil)
			assertGatewayError(t, got, tc.code)
			if log.writes != 0 || status != tc.status || strings.Contains(fmt.Sprint(got), "private") || !strings.Contains(string(got["error"]), tc.text) {
				t.Fatalf("error mapping: %d %s", status, got)
			}
		})
	}
}

func TestLotteryCommandsStayInTheirPlace(t *testing.T) {
	for _, tc := range []struct{ scene, action string }{{"takarakuji", "lottery_raffle"}, {"lottery", "takarakuji_buy"}, {"bank", "lottery_raffle"}} {
		f := newLotteryFixture(t)
		_, router := f.router(t, tc.scene)
		if status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(tc.action, `{}`), nil); status != 409 || f.executions != 0 {
			t.Fatalf("%s in %s: %d %s", tc.action, tc.scene, status, got)
		}
	}
}

func TestLotteryNPCWordsUseLiveFacts(t *testing.T) {
	f := newLotteryFixture(t)
	f.raffleStatus = lottery.RaffleStatus{Tickets: 300, RaffleType: lottery.RaffleSpecial, Cost: 300}
	_, router := f.router(t, "lottery")
	h := &Handler{lottery: f}
	words, err := lotteryWords(h, context.Background(), corecharacter.Character{ID: "hero"})
	if err != nil || words[0] != "一回分の券は300枚。手元の福引券、数えてみた？" {
		t.Fatalf("raffle words: %v %v", words, err)
	}
	words, err = takarakujiWords(h, context.Background(), corecharacter.Character{})
	if err != nil || words[4] != "今回の券は残り12枚だよー。" {
		t.Fatalf("takarakuji words: %v %v", words, err)
	}
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("npc_inspect", `{}`), nil)
	if r := npcResult(t, raw); status != 200 || !r.Private || r.Dialogue != "勇者は福引券の束に目を留めた。\n@フクスケ「あっ、それは数えてる途中！ 触らないでね」" {
		t.Fatalf("inspect: %d %+v", status, r)
	}
}
