package http

import (
	"context"

	"github.com/witchcraze/party2re/internal/chapel"
	"github.com/witchcraze/party2re/internal/playercontext"
)

type ChapelSceneData struct {
	Parent             string                   `json:"parent"`
	Blessing           chapel.CharacterBlessing `json:"blessing"`
	AvailableBlessings []chapel.BlessingInfo    `json:"available_blessings"`
}

func (h *Handler) chapelSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.chapel == nil {
		return nil, errSceneNotConfigured
	}
	blessing, err := h.chapel.GetBlessing(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	return ChapelSceneData{Parent: "town", Blessing: blessing, AvailableBlessings: chapel.AvailableBlessings}, nil
}

var chapelFacility = facility{
	title: "礼拝堂", commands: []string{"chapel_pray"}, read: (*Handler).chapelSceneData, placeLog: true,
	npc: &npcProfile{name: "@シスター", words: []string{
		"{name}の行く先を、神様が照らしてくださいますように。",
		"お祈りのあとに、ひとつだけ。今日できることを探してみませんか。",
		"{name}が踏み出す一歩に、祈りがそっと力を添えてくれますよ。",
	}},
}
