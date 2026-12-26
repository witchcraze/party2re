package http

import (
	"context"
	"fmt"

	"github.com/witchcraze/party2re/internal/secretshop"
)

// SecretShopService defines the secret shop operations behind its scene and purchase command.
type SecretShopService interface {
	GetShopStatus(ctx context.Context, characterID string) (*secretshop.ShopStatus, error)
	PurchaseItem(ctx context.Context, characterID string, itemID string) (*secretshop.PurchaseResult, error)
}

type secretShopPurchaseRequest struct {
	ItemID string `json:"item_id"`
}

type secretShopPurchaseResponse struct {
	*secretshop.PurchaseResult
	NPCMessage string `json:"npc_message"`
	commandEcho
}

func toSecretShopPurchaseResponse(result *secretshop.PurchaseResult) secretShopPurchaseResponse {
	message := fmt.Sprintf("%sだメェ〜。さあ、持っていくメェ〜！", result.Item.Name) + registeredNotice(result.Registered)
	if result.TransferredToDepot {
		message = fmt.Sprintf("%sは%sの預かり所へ届けておいたメェ〜。", result.Item.Name, result.ActorName)
	}
	return secretShopPurchaseResponse{PurchaseResult: result, NPCMessage: message, commandEcho: commandEcho{target: result.Item.Name, reply: message}}
}
