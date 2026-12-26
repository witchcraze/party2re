package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/shop"
)

// ShopService defines the shop operations exposed over HTTP.
type ShopService interface {
	PurchaseInShop(ctx context.Context, characterID string, shopType shop.ShopType, itemDefinitionID string) (shop.PurchaseResult, error)
	Sell(ctx context.Context, characterID string, shopType shop.ShopType, itemInstanceID string) (shop.SaleResult, error)
	GetCatalog(ctx context.Context, shopType shop.ShopType, characterID string) (shop.ShopCatalog, error)
	BatchPurchase(ctx context.Context, characterID string, shopType shop.ShopType, items []shop.BatchPurchaseItemRequest) (shop.BatchPurchaseResult, error)
	GetSaleOffer(ctx context.Context, shopType shop.ShopType, characterID string) (*shop.SaleOffer, error)
	Synthesize(ctx context.Context, characterID string, recipeTarget string) (shop.SynthesisResult, error)
}

type shopPurchaseRequest struct {
	ShopType         shop.ShopType `json:"shop_type"`
	ItemDefinitionID string        `json:"item_definition_id"`
}

type shopSellRequest struct {
	ShopType       shop.ShopType `json:"shop_type"`
	ItemInstanceID string        `json:"item_instance_id"`
}

type shopBatchPurchaseRequest struct {
	ShopType shop.ShopType                   `json:"shop_type"`
	Items    []shop.BatchPurchaseItemRequest `json:"items"`
}

type shopSynthesizeRequest struct {
	RecipeTarget string `json:"recipe_target"`
}

type shopPurchaseResponse struct {
	ItemDefinitionID   string `json:"item_definition_id"`
	TotalCost          int    `json:"total_cost"`
	TransferredToDepot bool   `json:"transferred_to_depot"`
	NPCMessage         string `json:"npc_message"`
	commandEcho
}

type shopSaleResponse struct {
	ItemInstanceID string `json:"item_instance_id"`
	Quantity       int    `json:"quantity"`
	TotalPayout    int    `json:"total_payout"`
	NPCMessage     string `json:"npc_message"`
	commandEcho
}

type shopBatchPurchaseResponse struct {
	TotalPrice     int    `json:"total_price"`
	PurchasedCount int    `json:"purchased_count"`
	NPCMessage     string `json:"npc_message"`
	commandEcho
}

type shopSynthesizeResponse struct {
	shop.SynthesisResult
	NPCMessage string `json:"npc_message"`
	commandEcho
}

// shopLines are each shop keeper's purchase (hand/depot) and sale lines.
var shopLines = map[shop.ShopType]struct {
	hand, depot func(item, actor string) string
	sale        func(item string, payout int) string
}{
	shop.ShopTypeWeapon: {
		hand: func(i, _ string) string {
			return fmt.Sprintf("ありがとうよ！ほら、%sだ。しっかり握っていきな！", i)
		},
		depot: func(i, a string) string {
			return fmt.Sprintf("ありがとうよ！%sは%sの預かり所へ届けておいたぜ。", i, a)
		},
		sale: func(i string, p int) string {
			return fmt.Sprintf("%sは%d Gで引き取ったぜ。ほら、代金だ！", i, p)
		},
	},
	shop.ShopTypeArmor: {
		hand: func(i, _ string) string {
			return fmt.Sprintf("毎度ありがとうッス！%s、さっそく身につけてみてほしいッス！", i)
		},
		depot: func(i, a string) string {
			return fmt.Sprintf("毎度ありがとうッス！%sは%sさんの預かり所へ届けておいたッス。", i, a)
		},
		sale: func(i string, p int) string {
			return fmt.Sprintf("%sの引き取り代金、%d Gをお渡しするッス！", i, p)
		},
	},
	shop.ShopTypeItem: {
		hand: func(i, _ string) string {
			return fmt.Sprintf("%sをお渡ししますニャ。はい、受け取ってね！", i)
		},
		depot: func(i, a string) string {
			return fmt.Sprintf("%sは%sニャンの預かり所へぽいっと届けておいたニャ！", i, a)
		},
		sale: func(i string, p int) string {
			return fmt.Sprintf("%sを%d Gで引き取ったニャ。また持ってきてね！", i, p)
		},
	},
	shop.ShopTypeAccessory: {
		hand: func(i, _ string) string { return fmt.Sprintf("%sね。ほら、手渡しよ。", i) },
		depot: func(i, a string) string {
			return fmt.Sprintf("%sは%sの預かり所へ回しておいたわ。あとで預かり所を確認してね。", i, a)
		},
		sale: func(i string, p int) string { return fmt.Sprintf("%sね。%d Gで引き取っておくわ。", i, p) },
	},
}

// shopCommands connects the four ordinary shops to the Action Gateway.
func shopCommands() Option {
	return func(h *Handler) {
		withEchoCommand("shop_purchase", func(ctx context.Context, actor string, p shopPurchaseRequest) (shopPurchaseResponse, error) {
			lines, ok := shopLines[p.ShopType]
			if !ok {
				return shopPurchaseResponse{}, shop.ErrInvalidShopType
			}
			res, err := h.shops.PurchaseInShop(ctx, actor, p.ShopType, p.ItemDefinitionID)
			if err != nil {
				return shopPurchaseResponse{}, err
			}
			message := lines.hand(res.ItemName, res.Character.Name) + registeredNotice(res.Registered)
			if res.TransferredToDepot {
				message = lines.depot(res.ItemName, res.Character.Name)
			}
			return shopPurchaseResponse{ItemDefinitionID: res.ItemInstance.DefinitionID,
				TotalCost: res.TotalPrice, TransferredToDepot: res.TransferredToDepot, NPCMessage: message, commandEcho: commandEcho{target: res.ItemName, reply: message}}, nil
		}, shopActionRejection)(h)
		withEchoCommand("shop_sell", func(ctx context.Context, actor string, p shopSellRequest) (shopSaleResponse, error) {
			lines, ok := shopLines[p.ShopType]
			if !ok {
				return shopSaleResponse{}, shop.ErrInvalidShopType
			}
			res, err := h.shops.Sell(ctx, actor, p.ShopType, p.ItemInstanceID)
			if err != nil {
				return shopSaleResponse{}, err
			}
			message := lines.sale(res.ItemName, res.TotalPayout)
			return shopSaleResponse{ItemInstanceID: res.SoldInstance.ID, Quantity: res.SoldInstance.Quantity,
				TotalPayout: res.TotalPayout, NPCMessage: message, commandEcho: commandEcho{target: res.ItemName, reply: message}}, nil
		}, shopActionRejection)(h)
		withEchoCommand("shop_batch_purchase", func(ctx context.Context, actor string, p shopBatchPurchaseRequest) (shopBatchPurchaseResponse, error) {
			res, err := h.shops.BatchPurchase(ctx, actor, p.ShopType, p.Items)
			if err != nil {
				return shopBatchPurchaseResponse{}, err
			}
			purchasedCount := 0
			for _, inst := range res.Purchased {
				purchasedCount += inst.Quantity
			}
			message, echo := batchPurchaseReply(batchPurchaseNPCMessage(p.ShopType, res.Character.Name), p.Items, res.ItemNames, res.TotalPrice)
			return shopBatchPurchaseResponse{TotalPrice: res.TotalPrice, PurchasedCount: purchasedCount, NPCMessage: message, commandEcho: echo}, nil
		}, shopActionRejection)(h)
		withEchoCommand("shop_synthesize", func(ctx context.Context, actor string, p shopSynthesizeRequest) (shopSynthesizeResponse, error) {
			res, err := h.shops.Synthesize(ctx, actor, p.RecipeTarget)
			if errors.Is(err, shop.ErrMaterialsNotFound) {
				// Missing materials are a logged $npc_com that changes nothing (accessory.cgi:204-206).
				if recipe, findErr := shop.FindSynthesisRecipe(p.RecipeTarget); findErr == nil {
					message := fmt.Sprintf("預かり所に%sと%sが揃っていないみたいね。用意してから出直して。", recipe.Material1Name, recipe.Material2Name)
					return shopSynthesizeResponse{SynthesisResult: shop.SynthesisResult{Recipe: recipe}, NPCMessage: message, commandEcho: commandEcho{target: recipe.Target, reply: message}}, nil
				}
			}
			if err != nil {
				return shopSynthesizeResponse{}, err
			}
			message := "あらら、うまくまとまらなかったわ。気を取り直してまた試してね。"
			if res.Success {
				message = fmt.Sprintf("%sが仕上がったわ。預かり所に届けてあるから確認してね。", res.Recipe.ProductName)
				if res.UsedHiyaku {
					message = "合成の秘薬のおかげで、" + message
				}
			}
			return shopSynthesizeResponse{SynthesisResult: res, NPCMessage: message, commandEcho: commandEcho{target: res.Recipe.Target, reply: message}}, nil
		}, shopActionRejection)(h)
	}
}

// batchPurchaseReply appends ＠まとめてかう's purchase list and total
// (weapon.cgi:144-153); <br> becomes a line break and &nbsp; a no-break space.
func batchPurchaseReply(first string, items []shop.BatchPurchaseItemRequest, names map[string]string, total int) (string, commandEcho) {
	indent := strings.Repeat("\u00a0", 12)
	var target, reply strings.Builder
	reply.WriteString(first + "\n-------購入リスト-------\n")
	for _, it := range items {
		target.WriteString(names[it.ItemDefinitionID] + "<>")
		for range it.Quantity { // legacy delivers and lists one item per line
			reply.WriteString(indent + names[it.ItemDefinitionID] + "\n")
		}
	}
	fmt.Fprintf(&reply, "---------------------\n%s計：%d G", indent, total)
	return reply.String(), commandEcho{target: target.String(), reply: reply.String()}
}

func batchPurchaseNPCMessage(shopType shop.ShopType, characterName string) string {
	switch shopType {
	case shop.ShopTypeWeapon:
		return fmt.Sprintf("まとめてありがとうよ！買った品は全部%sの預かり所へ届けておいたぜ。", characterName)
	case shop.ShopTypeArmor:
		return fmt.Sprintf("まとめて毎度ありがとうッス！お品物は全部%sさんの預かり所へ届けておいたッス。", characterName)
	default:
		return fmt.Sprintf("お買い上げありがとうニャ！全部まとめて%sニャンの預かり所へ届けておいたニャ。", characterName)
	}
}

func shopActionRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.Is(err, shop.ErrInvalidShopType):
		return http.StatusBadRequest, ErrorDetail{Code: "SHOP_INVALID_TYPE", Message: "This shop does not offer that operation."}
	case errors.Is(err, shop.ErrItemNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "SHOP_ITEM_NOT_FOUND", Message: "Item is not sold here."}
	case errors.Is(err, shop.ErrUnownedItem):
		return http.StatusNotFound, ErrorDetail{Code: "SHOP_ITEM_NOT_OWNED", Message: "Item is not owned."}
	case errors.Is(err, shop.ErrNotInShopHand):
		return http.StatusConflict, ErrorDetail{Code: "SHOP_ITEM_NOT_IN_HAND", Message: "This shop only buys the item in its hand."}
	case errors.Is(err, shop.ErrAmbiguousToolHand):
		return http.StatusConflict, ErrorDetail{Code: "SHOP_AMBIGUOUS_TOOL_HAND", Message: "Tool hand holds multiple items and cannot be resolved."}
	case errors.Is(err, shop.ErrRecipeNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "SHOP_RECIPE_NOT_FOUND", Message: "Recipe not found."}
	case errors.Is(err, shop.ErrItemUnavailable):
		return http.StatusConflict, ErrorDetail{Code: "SHOP_ITEM_UNAVAILABLE", Message: "Item unavailable during an active helper request."}
	case errors.Is(err, shop.ErrMaterialsNotFound):
		return http.StatusConflict, ErrorDetail{Code: "SHOP_MATERIALS_NOT_FOUND", Message: "Recipe materials are not in the depot."}
	case errors.Is(err, shop.ErrInsufficientFunds):
		return http.StatusBadRequest, ErrorDetail{Code: "SHOP_INSUFFICIENT_FUNDS", Message: "Insufficient wallet funds."}
	case errors.Is(err, shop.ErrInvalidQuantity):
		return http.StatusBadRequest, ErrorDetail{Code: "SHOP_INVALID_QUANTITY", Message: "Quantity is out of range."}
	case errors.Is(err, shop.ErrEmptyPurchaseList):
		return http.StatusBadRequest, ErrorDetail{Code: "SHOP_EMPTY_PURCHASE_LIST", Message: "Batch purchase needs at least one item."}
	case errors.Is(err, shop.ErrPriceOverflow):
		return http.StatusBadRequest, ErrorDetail{Code: "SHOP_PRICE_OVERFLOW", Message: "Total price exceeds the supported range."}
	default:
		return 0, ErrorDetail{}
	}
}
