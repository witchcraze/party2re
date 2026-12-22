package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// LotteryService is the raffle hall and takarakuji shop surface used by their scenes and commands.
type LotteryService interface {
	GetRaffleStatus(ctx context.Context, characterID string) (lottery.RaffleStatus, error)
	PlayRaffle(ctx context.Context, characterID string) (lottery.RaffleResult, int, corecharacter.Character, error)
	GetTakarakujiStatus(ctx context.Context) (lottery.TakarakujiStatus, error)
	BuyTakarakujiTicket(ctx context.Context, characterID string) (lottery.TakarakujiPurchaseResult, error)
	HasPurchasedTakarakuji(ctx context.Context, characterID string) (bool, error)
}

// RafflePrizeRow is one ＠しょうひん row (lot.cgi shouhin).
type RafflePrizeRow struct {
	Rank      string `json:"rank"`
	Color     string `json:"color"`
	ColorName string `json:"color_name"`
	Name      string `json:"name"`
}

// LotterySceneData is the actor's coupons and the prize table of the raffle
// they would play: 300 or more coupons always play the special raffle.
type LotterySceneData struct {
	Parent  string           `json:"parent"`
	Tickets int              `json:"tickets"`
	Special bool             `json:"special"`
	Cost    int              `json:"cost"`
	Prizes  []RafflePrizeRow `json:"prizes"`
}

// TakarakujiSceneData is the current round and whether the actor holds its ticket.
type TakarakujiSceneData struct {
	Parent string `json:"parent"`
	lottery.TakarakujiStatus
	DrawDateLabel string `json:"draw_date_label"`
	Purchased     bool   `json:"purchased"`
}

// LotteryRaffleResult is a ＠ふくびき outcome.
type LotteryRaffleResult struct {
	lottery.RaffleResult
	RemainingTickets int    `json:"remaining_tickets"`
	Message          string `json:"message"`
}

// TakarakujiBuyResult is a ＠かう outcome. purchased is false for the legacy
// sold-out and one-per-person replies, which change nothing.
type TakarakujiBuyResult struct {
	Purchased     bool                      `json:"purchased"`
	Ticket        *lottery.TakarakujiTicket `json:"ticket"`
	RemainingGold *int                      `json:"remaining_gold,omitempty"` // set on purchase, even at 0G
	Message       string                    `json:"message"`
}

func (r LotteryRaffleResult) placeEcho() commandEcho {
	if r.Prize.Tier == lottery.PrizeTierMiss {
		return commandEcho{}
	}
	return commandEcho{reply: r.Message}
}

func (r TakarakujiBuyResult) placeEcho() commandEcho {
	return commandEcho{target: "たからくじ", reply: r.Message}
}

// WithLottery configures the raffle hall and takarakuji shop.
func WithLottery(service LotteryService) Option {
	return func(h *Handler) {
		h.lottery = service
		if service == nil {
			withActionCommand[struct{}]("lottery_raffle", nil, nil)(h)
			withActionCommand[struct{}]("takarakuji_buy", nil, nil)(h)
			return
		}
		withEchoCommand("lottery_raffle", func(ctx context.Context, actor string, _ struct{}) (LotteryRaffleResult, error) {
			res, remaining, char, err := service.PlayRaffle(ctx, actor)
			if err != nil {
				return LotteryRaffleResult{}, err
			}
			return LotteryRaffleResult{RaffleResult: res, RemainingTickets: remaining, Message: raffleMessage(res, remaining, char.Name)}, nil
		}, lotteryRejection)(h)
		withEchoCommand("takarakuji_buy", func(ctx context.Context, actor string, _ struct{}) (TakarakujiBuyResult, error) {
			res, err := service.BuyTakarakujiTicket(ctx, actor)
			switch {
			case errors.Is(err, lottery.ErrSoldOut):
				return TakarakujiBuyResult{Message: "今回の宝くじは完売したよー"}, nil
			case errors.Is(err, lottery.ErrAlreadyPurchased):
				return TakarakujiBuyResult{Message: "おひとりさまおひとつ！"}, nil
			case err != nil:
				return TakarakujiBuyResult{}, err
			}
			return TakarakujiBuyResult{Purchased: true, Ticket: &res.Ticket, RemainingGold: &res.RemainingGold,
				Message: "ありがとー。当たってたら " + drawDateLabel(res.DrawDate) + " に賞品が届くからね"}, nil
		}, lotteryRejection)(h)
	}
}

// drawDateLabel is the legacy unpadded JST year/month/day.
func drawDateLabel(t time.Time) string {
	d := t.In(timer.JST)
	return fmt.Sprintf("%d/%d/%d", d.Year(), int(d.Month()), d.Day())
}

func (h *Handler) lotterySceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.lottery == nil {
		return nil, errSceneNotConfigured
	}
	status, err := h.lottery.GetRaffleStatus(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	return LotterySceneData{
		Parent:  "town",
		Tickets: status.Tickets,
		Special: status.RaffleType == lottery.RaffleSpecial,
		Cost:    status.Cost,
		Prizes:  rafflePrizeRows(status.Prizes),
	}, nil
}

// rafflePrizeRows formats domain prize tiers into ＠しょうひん display rows.
func rafflePrizeRows(tiers []lottery.RafflePrizeTier) []RafflePrizeRow {
	rows := make([]RafflePrizeRow, 0, len(tiers))
	for _, tier := range tiers {
		rows = append(rows, RafflePrizeRow{
			Rank:      raffleRankLabel(tier.Tier),
			Color:     tier.Color,
			ColorName: tier.ColorName,
			Name:      rafflePrizeRowName(tier),
		})
	}
	return rows
}

func raffleRankLabel(tier string) string {
	switch tier {
	case lottery.PrizeTierGrand:
		return "特賞"
	case lottery.PrizeTier1st:
		return "１等"
	case lottery.PrizeTier2nd:
		return "２等"
	case lottery.PrizeTier3rd:
		return "３等"
	case lottery.PrizeTier4th:
		return "４等"
	case lottery.PrizeTier5th:
		return "５等"
	case lottery.PrizeTier6th:
		return "６等"
	default:
		return tier
	}
}

func rafflePrizeRowName(tier lottery.RafflePrizeTier) string {
	switch tier.Group {
	case lottery.RafflePrizeGroupSeeds:
		return "種系"
	case lottery.RafflePrizeGroupOrbs:
		return "オーブ"
	default:
		return tier.Name
	}
}

func (h *Handler) takarakujiSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.lottery == nil {
		return nil, errSceneNotConfigured
	}
	// Reading the current round provisions it when absent (the legacy shop page did too).
	status, err := h.lottery.GetTakarakujiStatus(ctx)
	if err != nil {
		return nil, err
	}
	purchased, err := h.lottery.HasPurchasedTakarakuji(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	return TakarakujiSceneData{Parent: "town", TakarakujiStatus: status, DrawDateLabel: drawDateLabel(status.DrawDate), Purchased: purchased}, nil
}

// raffleMessage follows lot.cgi fukubiki.
func raffleMessage(res lottery.RaffleResult, remaining int, actorName string) string {
	special := res.RaffleType == lottery.RaffleSpecial
	head := "プニョプニョプニョ…コロコロコロ…...,,,● 【" + res.Prize.ColorName + "スライム】"
	if special {
		head = "ガラガラガラ…コロコロコロ…...,,,● 【" + res.Prize.ColorName + "オーブ】"
	}
	comment := raffleComment(special, res.Prize)
	if res.Prize.Tier == lottery.PrizeTierMiss {
		if count := remaining / res.TicketsUsed; count > 0 {
			return fmt.Sprintf("%s %sあと%d回まわせるよ", head, comment, count)
		}
		return head + " " + comment + "また挑戦してね"
	}
	if res.TransferredToDepot {
		return head + comment + res.Prize.Name + "は、" + actorName + "さんの預かり所に送っておきますね"
	}
	return head + comment + "はい。どうぞ！"
}

func raffleComment(special bool, p lottery.RafflePrize) string {
	if special {
		switch p.Tier {
		case lottery.PrizeTierGrand:
			return "！！！えっ！？あれっ！？なんだこれは？！え〜と…ハズレです！………な、なんですか！？…わかりましたよ。他の人には内緒ですよ。"
		case lottery.PrizeTierMiss:
			return "おおっ！ホワイトオーブが出ました〜！って…それはハズレです…"
		default:
			return "おおっ！" + p.Name + "が出ました〜！おめでとうございま〜す！こちらが" + p.Name + "になります！"
		}
	}
	switch p.Tier {
	case lottery.PrizeTierGrand:
		return "！！！えっ！？えっ！？お、大当たり〜！大当たり〜！あれ？出ないはずなのにな…ゴニョゴニョ。お、おめでとうございます！特賞です！特賞が出ました〜！どうぞ！こちらが特賞の" + p.Name + "です！お受け取りください！"
	case lottery.PrizeTier1st:
		return "！！おっ！大当たり〜！大当たり〜！おめでとうございます！１等が出ました〜！こちらが１等の" + p.Name + "です！"
	case lottery.PrizeTier2nd:
		return "！！おっ！大当たり〜！大当たり〜！おめでとうございます！２等が出ました〜！こちらが２等の" + p.Name + "です！"
	case lottery.PrizeTier3rd:
		return "大当たり〜！大当たり〜！おめでとうございます！３等が出ました〜！こちらが３等の" + p.Name + "です！"
	case lottery.PrizeTier4th:
		return "おおっ、当たりで〜す！おめでとうございま〜す！４等が出ました〜！こちらが４等の" + p.Name + "です！"
	case lottery.PrizeTier5th:
		return "当ったり〜！おめでとうございます！５等の" + p.Name + "です！"
	case lottery.PrizeTier6th:
		return "おめでとう。６等の" + p.Name + "で〜す！"
	default:
		return "ハズレです…"
	}
}

func lotteryRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.Is(err, lottery.ErrInsufficientTickets):
		return http.StatusConflict, ErrorDetail{Code: "LOTTERY_INSUFFICIENT_TICKETS", Message: fmt.Sprintf("福引券を %d 枚以上、持っていないようですねぇ…", lottery.StandardRaffleCost)}
	case errors.Is(err, lottery.ErrInsufficientGold):
		return http.StatusConflict, ErrorDetail{Code: "TAKARAKUJI_INSUFFICIENT_GOLD", Message: "宝くじを買うには所持金が足りません。"}
	case errors.Is(err, lottery.ErrAlreadyDrawn):
		return http.StatusConflict, ErrorDetail{Code: "TAKARAKUJI_ROUND_CLOSED", Message: "The round is being drawn."}
	default:
		return 0, ErrorDetail{}
	}
}

// lot.cgi and takarakuzi.cgi @words; the tavern keeps its clean-room name.
var (
	lotteryFacility = facility{title: "福引所", commands: []string{"lottery_raffle"}, read: (*Handler).lotterySceneData, placeLog: true,
		npc: &npcProfile{name: "@フクスケ", wordsOf: lotteryWords, inspect: "なんと、{name}は福引券を見つけた！\n@フクスケ「ダメだよ！あげないよ！」"}}
	takarakujiFacility = facility{title: "宝くじ屋", commands: []string{"takarakuji_buy"}, read: (*Handler).takarakujiSceneData, placeLog: true,
		npc: &npcProfile{name: lottery.TakarakujiNPCName, wordsOf: takarakujiWords}}
)

func lotteryWords(h *Handler, ctx context.Context, char corecharacter.Character) ([]string, error) {
	if h.lottery == nil {
		return nil, nil
	}
	status, err := h.lottery.GetRaffleStatus(ctx, char.ID)
	if err != nil {
		return nil, err
	}
	return []string{
		fmt.Sprintf("福引券%d枚で１回まわすことができるよ", status.Cost),
		"福引の賞品は「＠しょうひん」で確認してね",
		"特賞は曜日によって変わるよ",
		"福引券は冒険者の酒場で食事するともらえるよ",
		fmt.Sprintf("%d枚以上福引券を持っている人は、特別な福引ができるよ", lottery.SpecialRaffleCost),
	}, nil
}

func takarakujiWords(h *Handler, ctx context.Context, _ corecharacter.Character) ([]string, error) {
	if h.lottery == nil {
		return nil, nil
	}
	status, err := h.lottery.GetTakarakujiStatus(ctx)
	if err != nil {
		return nil, err
	}
	return []string{
		"宝くじの三要素！　夢！運！げんじつ！",
		"宝くじを当てたいなら、当たるまで買うといいよ！",
		"スライムは眼中にありません！",
		"大体10日くらいで賞品は変わるよ",
		fmt.Sprintf("あと %d 人分の宝くじがあるよ", status.RemainingTickets),
	}, nil
}
