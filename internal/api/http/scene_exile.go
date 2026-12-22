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
		"我ら追放騎士団は、荒らしや不正を見張っている。",
		"皆が気持ちよく遊べるよう、悪質な者には追放で対処するぞ。",
		"荒らしを見た者は投票に加われ。ここを守るのはお前たちだ！",
		"挑発に乗るな。返事をすれば相手の思うつぼだ。",
		"悪口を言い返せば、周りには荒らしが二人に見えるぞ。",
		"頭に血が上ったら、まず一息つけ。判断はそれからだ。",
		"気に食わんというだけで申請するな。誤りなら罰を受けるのはお前だぞ。",
		"賛成か反対、どちらかが10票に達したら判決を下す！",
		"一票を投じるには、転職を50回以上経験しておけ。",
		"追放の申請を受け付けるのは、転職を50回以上した者からだ。",
	}},
}
