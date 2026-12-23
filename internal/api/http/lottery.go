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
				return TakarakujiBuyResult{Message: "ごめんねー、今回の券はもう残ってないんだ。"}, nil
			case errors.Is(err, lottery.ErrAlreadyPurchased):
				return TakarakujiBuyResult{Message: "今回の券はもう持ってるよね。一人一枚までだよー。"}, nil
			case err != nil:
				return TakarakujiBuyResult{}, err
			}
			return TakarakujiBuyResult{Purchased: true, Ticket: &res.Ticket, RemainingGold: &res.RemainingGold,
				Message: "まいどー！ 抽選は" + drawDateLabel(res.DrawDate) + "。当たった人の預かり所に賞品を届けるよー。"}, nil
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

func raffleMessage(res lottery.RaffleResult, remaining int, actorName string) string {
	special := res.RaffleType == lottery.RaffleSpecial
	ball := "スライム"
	if special {
		ball = "オーブ"
	}
	head := "さあ、何が出るかな……【" + res.Prize.ColorName + ball + "】！ "
	if res.Prize.Tier == lottery.PrizeTierMiss {
		head += "残念、この色に賞品はないんです。"
		if count := remaining / res.TicketsUsed; count > 0 {
			return head + fmt.Sprintf("同じ福引なら、あと%d回引けますよ。", count)
		}
		return head + "またのお越しをお待ちしています。"
	}
	head += raffleComment(special, res.Prize)
	if res.TransferredToDepot {
		return head + actorName + "さんの預かり所へ届けておきますね。"
	}
	return head + "どうぞ、このままお持ちください。"
}

func raffleComment(special bool, p lottery.RafflePrize) string {
	if special {
		if p.Tier == lottery.PrizeTierGrand {
			return "こ、これはゴールド！？ 入れた覚えは……いえ、何でもありません。当たりの" + p.Name + "を差し上げます！ "
		}
		return "見事な輝きですねえ。当たりは" + p.Name + "です！ "
	}
	prize := raffleRankLabel(p.Tier) + "の" + p.Name
	switch p.Tier {
	case lottery.PrizeTierGrand:
		return "き、金！？ 本当に入ってたんだ……。失礼しました、" + prize + "です！ "
	case lottery.PrizeTier1st, lottery.PrizeTier2nd:
		return "これはお見事！ " + prize + "ですよ！ "
	case lottery.PrizeTier3rd, lottery.PrizeTier4th:
		return "やりましたね。" + prize + "です。"
	default:
		return "小さくても当たりは当たり。" + prize + "です。"
	}
}

func lotteryRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.Is(err, lottery.ErrInsufficientTickets):
		return http.StatusConflict, ErrorDetail{Code: "LOTTERY_INSUFFICIENT_TICKETS", Message: fmt.Sprintf("福引には券が%d枚必要です。手持ちの枚数を確かめてくださいね。", lottery.StandardRaffleCost)}
	case errors.Is(err, lottery.ErrInsufficientGold):
		return http.StatusConflict, ErrorDetail{Code: "TAKARAKUJI_INSUFFICIENT_GOLD", Message: "宝くじを買うには所持金が足りません。"}
	case errors.Is(err, lottery.ErrAlreadyDrawn):
		return http.StatusConflict, ErrorDetail{Code: "TAKARAKUJI_ROUND_CLOSED", Message: "The round is being drawn."}
	default:
		return 0, ErrorDetail{}
	}
}

var (
	lotteryFacility = facility{title: "福引所", commands: []string{"lottery_raffle"}, read: (*Handler).lotterySceneData, placeLog: true,
		npc: &npcProfile{name: "@フクスケ", wordsOf: lotteryWords, inspect: "{name}は福引券の束に目を留めた。\n@フクスケ「あっ、それは数えてる途中！ 触らないでね」"}}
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
		fmt.Sprintf("一回分の券は%d枚。手元の福引券、数えてみた？", status.Cost),
		"並んでる賞品は一覧に書いてあるよ。お目当ては見つかった？",
		"今日の特賞と明日の特賞は別の品なんだ。狙うなら曜日を覚えておいてね。",
		"券が足りない？ 冒険者の酒場で何か食べておいでよ。おまけに付いてくるから。",
		fmt.Sprintf("券を%d枚ためた人には、もう一つの福引を用意してあるんだ。", lottery.SpecialRaffleCost),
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
		fmt.Sprintf("夢を見るだけならタダだよー。券は%dGだけどね！", status.TicketPrice),
		"一人一枚きりの勝負だよー。買い足しはできないからね。",
		"福引所のスライム？ あんなのと比べてもらっちゃ困るね！",
		"抽選は1日と11日と21日。そのたびに賞品も選び直すよー。",
		fmt.Sprintf("今回の券は残り%d枚だよー。", status.RemainingTickets),
	}, nil
}
