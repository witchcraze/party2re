package http

import (
	"context"
	"fmt"

	"github.com/witchcraze/party2re/internal/bank"
	"github.com/witchcraze/party2re/internal/playercontext"
)

type BankSceneData struct {
	Parent string `json:"parent"`
	bank.State
}

func (h *Handler) bankSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.bank == nil {
		return nil, errSceneNotConfigured
	}
	state, err := h.bank.GetState(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	return BankSceneData{Parent: "town", State: state}, nil
}

var bankFacility = facility{
	title: "銀行", commands: []string{"bank_deposit", "bank_withdraw"}, read: (*Handler).bankSceneData, placeLog: true,
	npc: &npcProfile{name: bank.NPCName, words: []string{
		"大切なゴールドを安全にお預かりしております。",
		"手数料は無料です。いつでも気兼ねなくご利用ください。",
		fmt.Sprintf("%d Gを上限にお預けいただけます。", bank.MaxDeposit),
	}},
}
