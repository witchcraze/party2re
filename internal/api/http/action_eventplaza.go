package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/eventplaza"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// EventPlazaService is the plaza's crowd and its traveling merchant (event.cgi).
type EventPlazaService interface {
	Visit(ctx context.Context) (visitCtx context.Context, present bool, err error)
	Observe(ctx context.Context) (eventplaza.Plaza, error)
	PurchaseBazaarItem(ctx context.Context, characterID, itemID string) (eventplaza.BazaarPurchaseResult, error)
}

type eventPlazaBuyRequest struct {
	ItemID string `json:"item_id"`
}

// EventPlazaGood is one item the traveling merchant sells.
type EventPlazaGood struct {
	ItemID string `json:"item_id"`
	Name   string `json:"name"`
	Price  int    `json:"price"`
}

// EventPlazaSceneData is the merchant the next command meets; tier 0 has none.
type EventPlazaSceneData struct {
	Parent       string           `json:"parent"`
	MerchantTier int              `json:"merchant_tier"`
	Goods        []EventPlazaGood `json:"goods"`

	crowd []string
}

// EventPlazaBuyResult is the purchase and the merchant's reply.
type EventPlazaBuyResult struct {
	ItemID             string `json:"item_id"`
	Price              int    `json:"price"`
	RemainingGold      int    `json:"remaining_gold"`
	TransferredToDepot bool   `json:"transferred_to_depot"`
	Message            string `json:"message"`
	commandEcho
}

type plazaMerchantPresentKey struct{}

// plazaMerchantPresent reports whether the merchant appeared for NPC talk/inspect on this request.
func plazaMerchantPresent(ctx context.Context) bool {
	present, _ := ctx.Value(plazaMerchantPresentKey{}).(bool)
	return present
}

// WithEventPlaza configures the plaza scene and ＠かう.
func WithEventPlaza(service EventPlazaService) Option {
	return func(h *Handler) {
		h.eventplaza = service
		if service == nil {
			withEchoCommand[eventPlazaBuyRequest, EventPlazaBuyResult]("eventplaza_buy", nil, nil)(h)
			return
		}
		withEchoCommand("eventplaza_buy", func(ctx context.Context, actor string, p eventPlazaBuyRequest) (EventPlazaBuyResult, error) {
			char, err := h.characters.Get(ctx, actor)
			if err != nil {
				return EventPlazaBuyResult{}, err
			}
			bought, err := service.PurchaseBazaarItem(ctx, actor, p.ItemID)
			if err != nil {
				return EventPlazaBuyResult{}, err
			}
			message := fmt.Sprintf("%s、お受け取りください。毎度どうも！", bought.Item.Name)
			if bought.TransferredToDepot {
				message = fmt.Sprintf("%sなら預かり所に届けました。%sさん、そちらでお受け取りくださいね。", bought.Item.Name, char.Name)
			}
			return EventPlazaBuyResult{
				ItemID: bought.Item.ItemID, Price: bought.Item.Price, RemainingGold: bought.RemainingGold,
				TransferredToDepot: bought.TransferredToDepot, Message: message,
				commandEcho: commandEcho{target: bought.Item.Name, reply: message},
			}, nil
		}, eventPlazaRejection)(h)
	}
}

func eventPlazaRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, eventplaza.ErrMerchantNotPresent):
		return http.StatusConflict, ErrorDetail{Code: "EVENTPLAZA_MERCHANT_ABSENT", Message: "The traveling merchant is not here."}
	case errors.Is(err, eventplaza.ErrItemUnavailable):
		return http.StatusConflict, ErrorDetail{Code: "EVENTPLAZA_ITEM_UNAVAILABLE", Message: "The traveling merchant does not sell this item now."}
	case errors.Is(err, eventplaza.ErrInsufficientGold):
		return http.StatusConflict, ErrorDetail{Code: "EVENTPLAZA_INSUFFICIENT_GOLD", Message: "あいにく、お手持ちの金額ではお売りできませんねえ。"}
	case errors.Is(err, eventplaza.ErrCharacterNotFound), errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	default:
		return 0, ErrorDetail{}
	}
}

// eventPlazaFacility is イベント広場. The merchant comes only while enough
// visitors are counted, so every command selects it before its own refresh.
var eventPlazaFacility = facility{
	title: "イベント広場", commands: []string{"eventplaza_buy"}, placeLog: true,
	read: func(h *Handler, ctx context.Context, _ playercontext.Result) (any, error) {
		if h.eventplaza == nil {
			return nil, errSceneNotConfigured
		}
		plaza, err := h.eventplaza.Observe(ctx)
		if err != nil {
			return nil, err
		}
		data := EventPlazaSceneData{Parent: "town", MerchantTier: plaza.Tier, Goods: []EventPlazaGood{}, crowd: plaza.Crowd}
		for _, item := range plaza.Goods {
			data.Goods = append(data.Goods, EventPlazaGood{ItemID: item.ItemID, Name: item.Name, Price: item.Price})
		}
		return data, nil
	},
	present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
		d := data.(EventPlazaSceneData)
		p := scenePresentation{npcAbsent: d.MerchantTier == 0}
		if p.npcAbsent {
			p.hide = []string{"eventplaza_buy"}
		}
		for _, name := range d.crowd {
			p.members = append(p.members, PlaceMember{Kind: "npc", Name: name, Color: npcColor})
		}
		return p
	},
	visiting: func(h *Handler, ctx context.Context) (context.Context, error) {
		if h.eventplaza == nil {
			return ctx, errSceneNotConfigured
		}
		visitCtx, present, err := h.eventplaza.Visit(ctx)
		if err != nil {
			return ctx, err
		}
		return context.WithValue(visitCtx, plazaMerchantPresentKey{}, present), nil
	},
	npc: &npcProfile{name: "@旅の商人",
		absent: func(ctx context.Context) bool { return !plazaMerchantPresent(ctx) },
		words: []string{
			"いやはや、この人だかり。何が始まるんでしょうねえ？",
			"市が立つんでしたら、私も一角を借りたいですねえ。",
			"いやあ、これだけの人出じゃ、呼び込みにも声を張らなきゃ。",
			"さて、私もここらで荷をほどきましょう。ひとつ見ていきませんか？",
		},
		inspect: "荷物の隙間から薬草がのぞいている。商人のものだ。そっとしておこう。",
	},
}
