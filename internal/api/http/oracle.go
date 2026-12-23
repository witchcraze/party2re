package http

import (
	"context"
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/store"
)

// OracleShopService is the Oracle shop surface used by its scene and commands.
type OracleShopService interface {
	GetOracleStatus(ctx context.Context, characterID string) (*store.OracleStatus, error)
	BuyCostumeItem(ctx context.Context, characterID string, itemNo int) (*store.CostumeBuyResult, error)
	BuyHomeWallpaper(ctx context.Context, characterID string, wallpaper string) (*store.HomeWallpaperResult, error)
}

type oracleBuyRequest struct {
	ItemNo int `json:"item_no"`
}

type oracleWallpaperRequest struct {
	Wallpaper string `json:"wallpaper"`
}

// OracleSceneData is the actor's costume catalog, the wallpapers and the worn costume.
type OracleSceneData struct {
	Parent string `json:"parent"`
	store.OracleStatus
}

// OracleBuyResult is a ＠かう outcome.
type OracleBuyResult struct {
	store.CostumeBuyResult
	commandEcho
	Message string `json:"message"`
}

// OracleWallpaperResult is a ＠かべがみ outcome.
type OracleWallpaperResult struct {
	Wallpaper string `json:"wallpaper"`
	Message   string `json:"message"`
	commandEcho
}

// HiddenEntryResult is the move into a place reached only through a hidden
// facility action (＠やみいちば, ＠ひみつのみせ).
type HiddenEntryResult struct {
	Selection playercontext.Selection `json:"selection"`
	Message   string                  `json:"message"`
}

// oracleGoldShort carries the actor's name for the keeper's insufficient-gold reply.
type oracleGoldShort struct{ name string }

func (e oracleGoldShort) Error() string { return store.ErrInsufficientFunds.Error() }
func (e oracleGoldShort) Unwrap() error { return store.ErrInsufficientFunds }

// WithOracleShop configures the Oracle shop scene observation and its commands.
func WithOracleShop(service OracleShopService) Option {
	return func(h *Handler) {
		h.oracle = service
		if service == nil {
			withEchoCommand[oracleBuyRequest, OracleBuyResult]("oracle_buy", nil, nil)(h)
			withEchoCommand[oracleWallpaperRequest, OracleWallpaperResult]("oracle_wallpaper", nil, nil)(h)
			return
		}
		withEchoCommand("oracle_buy", func(ctx context.Context, actor string, p oracleBuyRequest) (OracleBuyResult, error) {
			name, err := h.actorName(ctx, actor)
			if err != nil {
				return OracleBuyResult{}, err
			}
			res, err := service.BuyCostumeItem(ctx, actor, p.ItemNo)
			if errors.Is(err, store.ErrInsufficientFunds) {
				return OracleBuyResult{}, oracleGoldShort{name}
			}
			if err != nil {
				return OracleBuyResult{}, err
			}
			msg := res.ItemName + "は" + name + "の預かり所へ届けておいたよん"
			if res.DeliveredTo == string(depot.DeliveredToInventory) {
				msg = res.ItemName + "だね。さあ、受け取りな"
			}
			return OracleBuyResult{*res, commandEcho{target: res.ItemName, reply: msg}, msg}, nil
		}, oracleRejection)(h)
		withEchoCommand("oracle_wallpaper", func(ctx context.Context, actor string, p oracleWallpaperRequest) (OracleWallpaperResult, error) {
			name, err := h.actorName(ctx, actor)
			if err != nil {
				return OracleWallpaperResult{}, err
			}
			res, err := service.BuyHomeWallpaper(ctx, actor, p.Wallpaper)
			if errors.Is(err, store.ErrInsufficientFunds) {
				return OracleWallpaperResult{}, oracleGoldShort{name}
			}
			if err != nil {
				return OracleWallpaperResult{}, err
			}
			msg := name + "の自宅の壁紙を「" + p.Wallpaper + "」に仕上げておいたよん"
			return OracleWallpaperResult{res.Wallpaper, msg, commandEcho{target: p.Wallpaper, reply: msg}}, nil
		}, oracleRejection)(h)
	}
}

// actorName is read before a purchase so a failure rejects before it commits.
func (h *Handler) actorName(ctx context.Context, actor string) (string, error) {
	char, err := h.characters.Get(ctx, actor)
	if err != nil {
		return "", err
	}
	return char.Name, nil
}

// hiddenEntries are the actions legacy registers in %actions but not @actions,
// each moving a qualified character into a place reached only from that
// facility. Only the facility NPC's inspection offers them, so scene_enter
// never lists their destinations.
type hiddenEntry struct{ action, destination, message string }

var hiddenEntries = []hiddenEntry{
	{"oracle_blackmarket", "blackmarket", "闇市場への入り口を見つけました。"}, // goods.cgi yamiichiba
	{"shop_secretshop", "secretshop", "秘密の店への入り口を見つけました。"},    // item.cgi himitsunomise
}

func (h *Handler) registerHiddenEntries(service *playercontext.Service) {
	if service == nil || !service.NavigationConfigured() {
		return
	}
	for _, e := range hiddenEntries {
		navigationCommand(h, e.action, func(ctx context.Context, owner, actor string, _ struct{}, _ playercontext.Result) (HiddenEntryResult, error) {
			selection, err := service.Enter(ctx, owner, actor, e.destination)
			if err != nil {
				return HiddenEntryResult{}, err
			}
			h.leavePlace(ctx, actor)
			return HiddenEntryResult{Selection: selection, Message: e.message}, nil
		})
	}
}

func (h *Handler) oracleSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.oracle == nil {
		return nil, errSceneNotConfigured
	}
	status, err := h.oracle.GetOracleStatus(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	return OracleSceneData{Parent: "town", OracleStatus: *status}, nil
}

func oracleRejection(err error) (int, ErrorDetail) {
	var short oracleGoldShort
	switch {
	case errors.As(err, &short):
		return http.StatusConflict, ErrorDetail{Code: "ORACLE_INSUFFICIENT_GOLD", Message: short.name + "よ、手持ちのゴールドが足りないようじゃな"}
	case errors.Is(err, store.ErrCostumeNotAvailable), errors.Is(err, store.ErrItemUnavailableInHelperQuest):
		return http.StatusBadRequest, ErrorDetail{Code: "ORACLE_COSTUME_UNAVAILABLE", Message: "Choose one of the observed costumes."}
	case errors.Is(err, store.ErrInvalidWallpaper):
		return http.StatusBadRequest, ErrorDetail{Code: "ORACLE_INVALID_WALLPAPER", Message: "Choose one of the observed wallpapers."}
	default:
		return 0, ErrorDetail{}
	}
}

// goods.cgi @words and shiraberu_npc.
var oracleFacility = facility{
	title: "オラクル屋", commands: []string{"oracle_buy", "oracle_wallpaper", "oracle_blackmarket"},
	read: (*Handler).oracleSceneData, placeLog: true,
	// ＠やみいちば is offered only by the inspection (goods.cgi shiraberu_npc).
	present: func(*Handler, context.Context, playercontext.Result, any) scenePresentation {
		return scenePresentation{hide: []string{"oracle_blackmarket"}}
	},
	npc: &npcProfile{name: "@ラクル", words: []string{
		"おお、珍しくお客が来たな！ようこそオラクル屋へ、ゆっくりしていきなよ",
		"＠かべがみを使えば、そなたの自宅の雰囲気をがらりと変えられるよん",
		"壁紙の貼り替えには少し時間をもらうよん。仕上がりが待ちきれないなら、自宅で画面を更新してみておくれ",
		"衣装は貸し物だから、着ていられるのはその日のうちだけ。日付が変わったら引き取るよん",
		"衣装を着たまま転職したときも、その場で返してもらう決まりだよ",
	}, inspect: "@ラクル「ほほう、何か探し物かの？わしは裏の噂など知らんよ」", offer: &npcOffer{action: "oracle_blackmarket"}},
}
