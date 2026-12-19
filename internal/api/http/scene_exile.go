package http

import (
	"context"

	"github.com/witchcraze/party2re/internal/exile"
	"github.com/witchcraze/party2re/internal/playercontext"
)

type ExileSceneData struct {
	Parent string      `json:"parent"`
	Board  exile.Board `json:"board"`
}

func (h *Handler) exileSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.exile == nil {
		return nil, errSceneNotConfigured
	}
	board, err := h.exile.GetBoard(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	return ExileSceneData{Parent: "town", Board: board}, nil
}

// exile.cgi @words; it has no shiraberu_npc of its own.
var exileFacility = facility{
	title: "荒らし追放騎士団", commands: []string{"exile_petition", "exile_approve", "exile_oppose"}, read: (*Handler).exileSceneData, placeLog: true,
	npc: &npcProfile{name: "@追放騎士", words: []string{
		"ここは荒らし追放騎士団！荒らしや不正プレイヤーを取り締まっている！",
		"荒らしや不正プレイヤーなどを追放して、楽しい環境を作ろう！",
		"荒らしを見かけたらここで追放投票をしてくれ！荒らしのいない楽しい環境はお前達がつくっていくのだ。",
		"荒らしの発言に対して反応してはいけない。相手の反応を楽しむのが荒らしなのだ。無視が一番効果的だ。",
		"荒らしの不快な言葉に不快な言葉で返してしまうのは、荒らしと一緒に荒らしているのと同じことだ。",
		"感情的になっているときは、クールになれ！冷静な時こそ正しい判断をすることができるはずだ。",
		"なんとなくムカつくなどの感情的な判断で誤った追放申請をした場合、申請者が逆に罰を受けることになるぞ。",
		"判決に必要な票数は10票必要だ！",
		"投票できるのは、転職回数が50回以上のプレイヤーのみだ！",
		"申請できるのは、転職回数が50回以上のプレイヤーのみだ！",
	}},
}
