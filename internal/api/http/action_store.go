package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/store"
)

// StoreService is the Player Store surface used by the town scenes and commands.
type StoreService interface {
	BuildStore(ctx context.Context, characterID, townID, houseStyle string) (*store.StoreCheckResult, error)
	GetStore(ctx context.Context, storeID string) (*store.StoreDetails, error)
	GetTownStores(ctx context.Context, townID string) ([]store.Store, error)
	ListGoldItem(ctx context.Context, characterID, depotItemInstanceID string, price int) (*store.Sale, error)
	ListBarterItem(ctx context.Context, characterID, depotItemInstanceID, wishItemName string) (*store.Sale, error)
	WithdrawListing(ctx context.Context, characterID, saleID string) (*store.Sale, error)
	BuyItem(ctx context.Context, buyerCharacterID, storeID, saleID string) (*store.Sale, error)
	TradeItem(ctx context.Context, buyerCharacterID, storeID, saleID, customerDepotItemInstanceID string) (*store.Sale, error)
	ChangeStoreName(ctx context.Context, characterID, newName string) error
	ChangeWallpaper(ctx context.Context, characterID, wallpaper string) error
	AddInterior(ctx context.Context, characterID, furnitureID string) (*store.Interior, error)
	RenameInterior(ctx context.Context, characterID, interiorID, newName string) (string, error)
	CleanInteriors(ctx context.Context, characterID string) error
}

type storeBuildRequest struct {
	TownID     string `json:"town_id"`
	HouseStyle string `json:"house_style"`
}

type storeBuildResult struct {
	store.StoreCheckResult
	commandEcho
	Message string `json:"message"`
}

type storeListGoldRequest struct {
	ItemID string `json:"item_id"`
	Price  int    `json:"price"`
}

type storeListBarterRequest struct {
	ItemID       string `json:"item_id"`
	WishItemName string `json:"wish_item_name"`
}

type storeSaleRequest struct {
	SaleID string `json:"sale_id"`
}

// storeBuyRequest names a listing of the selected store, which the scene binds.
type storeBuyRequest struct {
	StoreID string `json:"store_id"`
	SaleID  string `json:"sale_id"`
}

type storeTradeRequest struct {
	StoreID string `json:"store_id"`
	SaleID  string `json:"sale_id"`
	ItemID  string `json:"item_id"`
}

type storeRenameRequest struct {
	StoreName string `json:"store_name"`
}

type storeWallpaperRequest struct {
	Wallpaper string `json:"wallpaper"`
}

type storeInteriorAddRequest struct {
	FurnitureID string `json:"furniture_id"`
}

type storeInteriorRenameRequest struct {
	InteriorID string `json:"interior_id"`
	Name       string `json:"name"`
}

// Store results carry the legacy place echo of store.cgi's $npc_com; the
// actor row shows the displayed sale number as legacy commands typed it.
type storeSaleResult struct {
	SaleID string `json:"sale_id"`
	commandEcho
}

type storeListingResult struct {
	*store.Sale
	commandEcho
}

type storeInteriorResult struct {
	*store.Interior
	commandEcho
}

type storeRenameResult struct {
	storeRenameRequest
	commandEcho
}

type storeWallpaperResult struct {
	storeWallpaperRequest
	commandEcho
}

type storeInteriorRenameResult struct {
	storeInteriorRenameRequest
	commandEcho
}

type storeCleanResult struct{ commandEcho }

func storeSaleEcho(sale *store.Sale, reply string) storeSaleResult {
	return storeSaleResult{sale.ID, commandEcho{target: strconv.Itoa(sale.SlotNumber), reply: reply}}
}

// WithStore configures the town store observations and the eleven store commands.
func WithStore(service StoreService) Option {
	return func(h *Handler) {
		h.stores = service
		if service == nil {
			withEchoCommand[storeBuildRequest, storeBuildResult]("store_build", nil, nil)(h)
			withEchoCommand[storeListGoldRequest, storeListingResult]("store_list_gold", nil, nil)(h)
			withEchoCommand[storeListBarterRequest, storeListingResult]("store_list_barter", nil, nil)(h)
			withEchoCommand[storeSaleRequest, storeSaleResult]("store_withdraw", nil, nil)(h)
			withEchoCommand[storeBuyRequest, storeSaleResult]("store_buy", nil, nil)(h)
			withEchoCommand[storeTradeRequest, storeSaleResult]("store_trade", nil, nil)(h)
			withEchoCommand[storeRenameRequest, storeRenameResult]("store_rename", nil, nil)(h)
			withEchoCommand[storeWallpaperRequest, storeWallpaperResult]("store_wallpaper", nil, nil)(h)
			withEchoCommand[storeInteriorAddRequest, storeInteriorResult]("store_interior_add", nil, nil)(h)
			withEchoCommand[storeInteriorRenameRequest, storeInteriorRenameResult]("store_interior_rename", nil, nil)(h)
			withEchoCommand[struct{}, storeCleanResult]("store_interior_clean", nil, nil)(h)
			return
		}
		withEchoCommand("store_build", func(ctx context.Context, actor string, p storeBuildRequest) (storeBuildResult, error) {
			result, err := service.BuildStore(ctx, actor, p.TownID, p.HouseStyle)
			if err != nil {
				return storeBuildResult{}, err
			}
			message := result.OwnerName + " の店を建てました！店の所有期間は " + leaseEnd(result.ExpiresAt) + " までです"
			return storeBuildResult{*result, commandEcho{target: p.HouseStyle, reply: message}, message}, nil
		}, storeActionRejection)(h)
		withEchoCommand("store_list_gold", func(ctx context.Context, actor string, p storeListGoldRequest) (storeListingResult, error) {
			sale, err := service.ListGoldItem(ctx, actor, p.ItemID, p.Price)
			if err != nil {
				return storeListingResult{}, err
			}
			return storeListingResult{sale, commandEcho{target: fmt.Sprintf("%s＠ねだん>%d", sale.ItemName, sale.Price),
				reply: fmt.Sprintf("%sを%d Gで出品します", sale.ItemName, sale.Price)}}, nil
		}, storeActionRejection)(h)
		withEchoCommand("store_list_barter", func(ctx context.Context, actor string, p storeListBarterRequest) (storeListingResult, error) {
			sale, err := service.ListBarterItem(ctx, actor, p.ItemID, p.WishItemName)
			if err != nil {
				return storeListingResult{}, err
			}
			target := sale.ItemName
			if sale.WishItemName != "" {
				target += "＠きぼう>" + sale.WishItemName
			}
			return storeListingResult{sale, commandEcho{target: target, reply: fmt.Sprintf("%sを%sと交換で出品します", sale.ItemName, sale.WishItemName)}}, nil
		}, storeActionRejection)(h)
		withEchoCommand("store_withdraw", func(ctx context.Context, actor string, p storeSaleRequest) (storeSaleResult, error) {
			sale, err := service.WithdrawListing(ctx, actor, p.SaleID)
			if err != nil {
				return storeSaleResult{}, err
			}
			return storeSaleEcho(sale, sale.ItemName+"を預り所に戻しました"), nil
		}, storeActionRejection)(h)
		withEchoCommand("store_buy", func(ctx context.Context, actor string, p storeBuyRequest) (storeSaleResult, error) {
			sale, err := service.BuyItem(ctx, actor, p.StoreID, p.SaleID)
			if err != nil {
				return storeSaleResult{}, err
			}
			return storeSaleEcho(sale, sale.ItemName+"を買いました"), nil
		}, storeActionRejection)(h)
		withEchoCommand("store_trade", func(ctx context.Context, actor string, p storeTradeRequest) (storeSaleResult, error) {
			sale, err := service.TradeItem(ctx, actor, p.StoreID, p.SaleID, p.ItemID)
			if err != nil {
				return storeSaleResult{}, err
			}
			return storeSaleEcho(sale, fmt.Sprintf("%s と %sを交換しました", sale.ItemName, sale.WishItemName)), nil
		}, storeActionRejection)(h)
		withEchoCommand("store_rename", func(ctx context.Context, actor string, p storeRenameRequest) (storeRenameResult, error) {
			return storeRenameResult{p, commandEcho{target: p.StoreName, reply: fmt.Sprintf("店名を %s に変更しました", p.StoreName)}},
				service.ChangeStoreName(ctx, actor, p.StoreName)
		}, storeActionRejection)(h)
		withEchoCommand("store_wallpaper", func(ctx context.Context, actor string, p storeWallpaperRequest) (storeWallpaperResult, error) {
			return storeWallpaperResult{p, commandEcho{target: p.Wallpaper, reply: fmt.Sprintf("の店の壁紙を %s に、張り替えました", p.Wallpaper), actorFirst: true}},
				service.ChangeWallpaper(ctx, actor, p.Wallpaper)
		}, storeActionRejection)(h)
		withEchoCommand("store_interior_add", func(ctx context.Context, actor string, p storeInteriorAddRequest) (storeInteriorResult, error) {
			interior, err := service.AddInterior(ctx, actor, p.FurnitureID)
			if err != nil {
				return storeInteriorResult{}, err
			}
			return storeInteriorResult{interior, commandEcho{target: interior.FurnitureID, reply: fmt.Sprintf("インテリア %s を置きました", interior.FurnitureID)}}, nil
		}, storeActionRejection)(h)
		withEchoCommand("store_interior_rename", func(ctx context.Context, actor string, p storeInteriorRenameRequest) (storeInteriorRenameResult, error) {
			old, err := service.RenameInterior(ctx, actor, p.InteriorID, p.Name)
			if err != nil {
				return storeInteriorRenameResult{}, err
			}
			return storeInteriorRenameResult{p, commandEcho{target: old + "＠なまえ>" + p.Name, reply: fmt.Sprintf("%sを%sと名づけました", old, p.Name)}}, nil
		}, storeActionRejection)(h)
		withEchoCommand("store_interior_clean", func(ctx context.Context, actor string, _ struct{}) (storeCleanResult, error) {
			return storeCleanResult{commandEcho{reply: "インテリアを片付けました"}}, service.CleanInteriors(ctx, actor)
		}, storeActionRejection)(h)
	}
}

// leaseEnd is the legacy "%d月%d日%d時" of a house or store lease (lib/_town.cgi:72–73,120–121).
func leaseEnd(at time.Time) string {
	at = at.In(timer.JST)
	return fmt.Sprintf("%d月%d日%d時", at.Month(), at.Day(), at.Hour())
}

func storeActionRejection(err error) (int, ErrorDetail) {
	for _, r := range storeRejections {
		if errors.Is(err, r.err) {
			return r.status, ErrorDetail{Code: r.code, Message: r.message}
		}
	}
	if errors.Is(err, corecharacter.ErrNotFound) {
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	}
	return 0, ErrorDetail{}
}

var storeRejections = []struct {
	err           error
	status        int
	code, message string
}{
	{store.ErrCharacterNotFound, http.StatusNotFound, "CHARACTER_NOT_FOUND", "Character not found."},
	{store.ErrStoreNotFound, http.StatusNotFound, "STORE_NOT_FOUND", "You do not own a store."},
	{store.ErrStoreExpired, http.StatusConflict, "STORE_EXPIRED", "The store's ownership period has ended."},
	{store.ErrListingNotFound, http.StatusNotFound, "STORE_LISTING_NOT_FOUND", "Listing not found."},
	{store.ErrInteriorNotFound, http.StatusNotFound, "STORE_INTERIOR_NOT_FOUND", "Interior not found."},
	{store.ErrItemNotFound, http.StatusBadRequest, "STORE_ITEM_NOT_FOUND", "Item not found in your depot."},
	{store.ErrTradeItemMissing, http.StatusBadRequest, "STORE_TRADE_ITEM_MISSING", "You do not have the item to exchange."},
	{store.ErrInvalidTownID, http.StatusBadRequest, "STORE_INVALID_TOWN", "Invalid town."},
	{store.ErrInvalidHouseStyle, http.StatusBadRequest, "STORE_INVALID_HOUSE_STYLE", "This house style cannot be built in this town."},
	{store.ErrInvalidPrice, http.StatusBadRequest, "STORE_INVALID_PRICE", "Price must be between 1 and 999999 gold."},
	{store.ErrInvalidStoreName, http.StatusBadRequest, "STORE_INVALID_NAME", "Invalid store name."},
	{store.ErrInvalidInteriorName, http.StatusBadRequest, "STORE_INVALID_INTERIOR_NAME", "Invalid interior name."},
	{store.ErrInvalidWallpaper, http.StatusBadRequest, "STORE_INVALID_WALLPAPER", "Invalid wallpaper."},
	{store.ErrInvalidInterior, http.StatusBadRequest, "STORE_INVALID_INTERIOR", "Invalid interior."},
	{store.ErrInsufficientFunds, http.StatusBadRequest, "STORE_INSUFFICIENT_GOLD", "Insufficient gold."},
	{store.ErrCannotBuyOwnItem, http.StatusBadRequest, "STORE_OWN_LISTING", "You cannot buy from your own store."},
	{store.ErrCannotTradeOwnItem, http.StatusBadRequest, "STORE_OWN_LISTING", "You cannot exchange with your own store."},
	{store.ErrAlreadyOwnsStore, http.StatusConflict, "STORE_ALREADY_OWNED", "You already own a store."},
	{store.ErrTownMaxStoresReached, http.StatusConflict, "STORE_TOWN_FULL", "This town has reached its store limit."},
	{store.ErrStoreNameTaken, http.StatusConflict, "STORE_NAME_TAKEN", "A store with that name already exists."},
	{store.ErrMaxListingsReached, http.StatusConflict, "STORE_MAX_LISTINGS", "Your listing limit has been reached."},
	{store.ErrMaxInteriorsReached, http.StatusConflict, "STORE_MAX_INTERIORS", "Your interior limit has been reached."},
}
