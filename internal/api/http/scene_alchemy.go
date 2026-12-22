package http

import (
	"context"

	"github.com/witchcraze/party2re/internal/alchemy"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// AlchemySceneData replaces the retired status GET; compendium entries are paged.
type AlchemySceneData struct {
	Parent     string             `json:"parent"`
	Status     alchemy.Synthesis  `json:"status"`
	Compendium alchemy.Compendium `json:"compendium"`
	Page       ScenePage          `json:"page"`
}

func (h *Handler) alchemySceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.alchemy == nil {
		return nil, errSceneNotConfigured
	}
	id := r.Snapshot.Character.ID
	status, err := h.alchemy.GetStatus(ctx, id)
	if err != nil {
		return nil, err
	}
	compendium, err := h.alchemy.GetCompendium(ctx, id)
	if err != nil {
		return nil, err
	}
	n := r.Navigation.Selection
	limit := n.Limit
	if limit == 0 {
		limit = 20
	}
	start := min(n.Offset, len(compendium.Entries))
	end := min(start+limit, len(compendium.Entries))
	page := ScenePage{Mode: "offset", Offset: n.Offset, Limit: limit}
	if end < len(compendium.Entries) {
		page.Next = &playercontext.PageParams{Destination: n.Destination, Offset: end, Limit: limit}
	}
	compendium.Entries = append([]alchemy.CompendiumEntry{}, compendium.Entries[start:end]...)
	return AlchemySceneData{Parent: "town", Status: status, Compendium: compendium, Page: page}, nil
}

var alchemyFacility = facility{
	title: "錬金場", commands: []string{"alchemy_synthesize", "alchemy_recipes"}, read: (*Handler).alchemySceneData, placeLog: true,
	present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
		return scenePresentation{next: data.(AlchemySceneData).Page.Next}
	},
	npc: &npcProfile{name: "@トロデ", words: []string{
		"預かり所に材料を二つそろえておくれ。錬金で別の品に変えてやろう。",
		"お主、錬金レシピは読んだかの？　覚えた組み合わせなら、わしが引き受けるぞい。",
		"ここで待っていても仕上がらんぞ。家でひと晩ぐっすり眠っておいで。",
		"武器や防具の中には、錬金のほかに手に入れるすべがない品もあるそうじゃ。",
		"錬金レシピを使ってみなされ。覚えた組み合わせをまた教わる心配はないぞい。",
	}, inspect: "@トロデ「ひゃっ！　調べるのは材料だけにしてくれんかのう。」"},
}
