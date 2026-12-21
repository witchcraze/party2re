package http

import (
	"context"
	"errors"
	"fmt"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/playercontext"
)

type DepotSceneItem struct {
	ID               string `json:"id"`
	DefinitionID     string `json:"definition_id"`
	Name             string `json:"name"`
	Quantity         int    `json:"quantity"`
	EnhancementLevel int    `json:"enhancement_level"`
	// Payout is what depot_sell pays for the row; null when the row cannot be valued.
	Payout *int `json:"payout"`
}

type DepotSceneData struct {
	Parent            string           `json:"parent"`
	CharacterID       string           `json:"character_id"`
	Capacity          int              `json:"capacity"`
	ExDepot           int              `json:"ex_depot"`
	NextExpansionCost *int             `json:"next_expansion_cost"`
	ItemCount         int              `json:"item_count"`
	Items             []DepotSceneItem `json:"items"`
	Page              ScenePage        `json:"page"`
	// PendingRemittances is held gold that depot_withdraw collects before items.
	PendingRemittances []remittanceResponse `json:"pending_remittances"`
}

func (h *Handler) depotSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.depot == nil {
		return nil, errSceneNotConfigured
	}
	dep, err := h.depot.GetDepot(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	pending, err := h.depot.PendingRemittances(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	var nextCost *int
	if cost, err := depot.ExpansionCost(dep.ExDepot); err == nil {
		nextCost = &cost
	} else if !errors.Is(err, depot.ErrDepotMaxExpanded) {
		return nil, err
	}
	n := r.Navigation.Selection
	limit := n.Limit
	if limit == 0 {
		limit = 20
	}
	start := min(n.Offset, len(dep.Items))
	end := min(start+limit, len(dep.Items))
	items, err := depotSceneItems(dep.Items[start:end])
	if err != nil {
		return nil, err
	}
	page := ScenePage{Mode: "offset", Offset: n.Offset, Limit: limit}
	if end < len(dep.Items) {
		page.Next = &playercontext.PageParams{Destination: n.Destination, Offset: end, Limit: limit}
	}
	return DepotSceneData{Parent: "town", CharacterID: dep.CharacterID, Capacity: dep.Capacity, ExDepot: dep.ExDepot,
		NextExpansionCost: nextCost, ItemCount: len(dep.Items), Items: items, Page: page, PendingRemittances: toRemittanceResponses(pending)}, nil
}

func depotSceneItems(stored []coreitem.Instance) ([]DepotSceneItem, error) {
	catalog, err := coreitem.DefaultCatalog()
	if err != nil {
		return nil, err
	}
	items := make([]DepotSceneItem, 0, len(stored))
	for _, it := range stored {
		row := DepotSceneItem{ID: it.ID, DefinitionID: it.DefinitionID, Name: it.DefinitionID, Quantity: it.Quantity, EnhancementLevel: it.EnhancementLevel}
		if def, err := catalog.FindByID(it.DefinitionID); err == nil { // else named by ID, as the carried hands name an unknown definition
			row.Name = def.Name
			if payout, err := depot.SalePayout(def, it.Quantity); err == nil {
				row.Payout = &payout
			}
		}
		items = append(items, row)
	}
	return items, nil
}

// storedItems lists the whole Depot for a command that picks from it; its
// capacity bounds the list, so it is not paged.
func (h *Handler) storedItems(ctx context.Context, characterID string) ([]DepotSceneItem, error) {
	if h.depot == nil {
		return nil, errSceneNotConfigured
	}
	dep, err := h.depot.GetDepot(ctx, characterID)
	if err != nil {
		return nil, err
	}
	return depotSceneItems(dep.Items)
}

var depotFacility = facility{
	title: "預かり所", commands: []string{"depot_deposit", "depot_send_item", "depot_send_money", "depot_withdraw", "depot_expand", "depot_sell", "depot_sell_batch", "depot_sort"},
	read: (*Handler).depotSceneData, placeLog: true,
	present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
		return scenePresentation{next: data.(DepotSceneData).Page.Next}
	},
	npc: &npcProfile{name: "@ニキータ", wordsOf: depotWords},
}

// depotWords names the speaker's current capacity (depot.cgi @words).
func depotWords(h *Handler, ctx context.Context, char corecharacter.Character) ([]string, error) {
	if h.depot == nil {
		return nil, nil
	}
	dep, err := h.depot.GetDepot(ctx, char.ID)
	if err != nil {
		return nil, err
	}
	return []string{
		"預かり所へようこそ。今日は何を置いてくんだい？", fmt.Sprintf("{name}の棚に入るのは%d個までだ。うまく使いなよ。", dep.Capacity),
		"転職したらまた寄りなよ。そのたびに棚を広げてやるぜ。",
		"届け物かい？　＠おくるで品物と宛名を頼むよ。", "探しにくけりゃ＠せいとんだ。先頭から武器、次に防具、最後に道具が並ぶよ。",
		"誰かに品物を送ってもらうなら、先に棚を空けときな。満杯じゃ受け取れないからね。", "クエストの前に空きを確かめたかい？　せっかくの宝を置いてくる羽目になるぜ。",
		"売りに行く手間は省きなよ。専門店と同じ値で買い取るぜ。",
	}, nil
}
