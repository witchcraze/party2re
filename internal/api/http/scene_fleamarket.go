package http

import (
	"context"

	"github.com/witchcraze/party2re/internal/fleamarket"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// FleaMarketSceneData replaces the retired listing GETs. DepotItems is empty
// while no further listing is accepted, when legacy only says so (free.cgi:66–74).
type FleaMarketSceneData struct {
	Parent        string               `json:"parent"`
	Listings      []fleamarket.Listing `json:"listings"`
	ListingCount  int                  `json:"listing_count"`
	OwnedListings []fleamarket.Listing `json:"owned_listings"`
	DepotItems    []DepotSceneItem     `json:"depot_items"`
	Page          ScenePage            `json:"page"`
}

func (h *Handler) fleaMarketSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.fleamarket == nil {
		return nil, errSceneNotConfigured
	}
	n := r.Navigation.Selection
	limit := n.Limit
	if limit == 0 {
		limit = 20
	}
	listings, total, err := h.fleamarket.ListActiveListings(ctx, limit, n.Offset)
	if err != nil {
		return nil, err
	}
	owned, err := h.fleamarket.GetActiveCharacterListings(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	items := []DepotSceneItem{}
	if total < fleamarket.ServerMaxListings && len(owned) < fleamarket.MaxListings(r.Snapshot.Character.OverFlea) {
		if items, err = h.storedItems(ctx, r.Snapshot.Character.ID); err != nil {
			return nil, err
		}
	}
	page := ScenePage{Mode: "offset", Offset: n.Offset, Limit: limit}
	if end := n.Offset + len(listings); end < total {
		page.Next = &playercontext.PageParams{Destination: n.Destination, Offset: end, Limit: limit}
	}
	return FleaMarketSceneData{Parent: "town", Listings: append([]fleamarket.Listing{}, listings...), ListingCount: total,
		OwnedListings: append([]fleamarket.Listing{}, owned...), DepotItems: items, Page: page}, nil
}

var fleaMarketFacility = facility{
	title: "フリーマーケット", commands: []string{"fleamarket_list", "fleamarket_purchase", "fleamarket_cancel"}, read: (*Handler).fleaMarketSceneData, placeLog: true,
	present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
		return scenePresentation{next: data.(FleaMarketSceneData).Page.Next}
	},
	npc: &npcProfile{name: "@FMGKDP", words: []string{
		"ここがフリーマーケットだ。冒険者どうしで品物を売り買いできるぜ", "掘り出し物かどうかは目利きしだいだ。思わぬお宝が紛れてるかもな",
		"一人あたりに出せる数には上限があるから、よく選んで出しな", "俺の名前、読めるか？　首をかしげてるうちは、まだ新米だな",
	}},
}
