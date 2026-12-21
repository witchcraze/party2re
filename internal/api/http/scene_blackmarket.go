package http

import (
	"context"
	"errors"

	"github.com/witchcraze/party2re/internal/blackmarket"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// BlackMarketSceneData replaces the retired status and points GETs.
type BlackMarketSceneData struct {
	Parent string `json:"parent"`
	blackmarket.Status
	CandidateCount int       `json:"candidate_count"`
	Page           ScenePage `json:"page"`
}

func (h *Handler) blackMarketSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.blackmarket == nil {
		return nil, errSceneNotConfigured
	}
	status, err := h.blackmarket.GetStatus(ctx, r.Snapshot.Character.ID)
	if errors.Is(err, blackmarket.ErrAccessDenied) {
		return nil, playercontext.ErrSelectionNotFound
	}
	if err != nil {
		return nil, err
	}
	n := r.Navigation.Selection
	limit := n.Limit
	if limit == 0 {
		limit = 20
	}
	candidates := status.SacrificeCandidates
	start := min(n.Offset, len(candidates))
	end := min(start+limit, len(candidates))
	page := ScenePage{Mode: "offset", Offset: n.Offset, Limit: limit}
	if end < len(candidates) {
		page.Next = &playercontext.PageParams{Destination: n.Destination, Offset: end, Limit: limit}
	}
	data := BlackMarketSceneData{Parent: "oracle", Status: *status, CandidateCount: len(candidates), Page: page}
	data.SacrificeCandidates = append([]blackmarket.SacrificeCandidate{}, candidates[start:end]...)
	return data, nil
}

var blackMarketFacility = facility{
	title: "闇市場", commands: []string{"blackmarket_sacrifice", "blackmarket_trade"}, read: (*Handler).blackMarketSceneData, placeLog: true,
	present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
		return scenePresentation{next: data.(BlackMarketSceneData).Page.Next}
	},
	npc: &npcProfile{name: "@闇商人", words: []string{
		"よく辿り着いたな……ここが裏の取引所、闇市場だ",
		"日の当たる店先には並ばぬ品ばかりを扱っている……",
		"ここでは金貨など紙くず同然。代価は魂……げほっ……いや、珍しい品物だ",
		"差し出すのは魂ではない……お前が持つレアアイテムをここへ置け",
		"珍しい品を差し出すほど、お前のレアポイントは積み上がっていく……",
		"貯めたレアポイントの量しだいで、交換できる品も変わってくるぞ",
	}, inspect: "……そんなに近づいて、本当に魂でも差し出すつもりか？"},
}
