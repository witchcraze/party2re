package http

import (
	"cmp"
	"context"
	"sync"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// GemStoreSceneData replaces the retired gem-box, catalog, recipe and dialogue
// GETs. Every list is a fixed catalog or capacity-bounded, so it is not paged.
type GemStoreSceneData struct {
	Parent  string            `json:"parent"`
	GemBox  OwnedGemBox       `json:"gem_box"`
	Catalog []gemstore.Gem    `json:"catalog"`
	Recipes []gemstore.Recipe `json:"recipes"`
	// DepotItems are what ＠かんてい takes: any stored item (gem_store.cgi:337–400).
	DepotItems []DepotSceneItem `json:"depot_items"`
}

// OwnedGemBox is the actor's gem box with each gem's display name and sale price.
type OwnedGemBox struct {
	Capacity int        `json:"capacity"`
	Items    []OwnedGem `json:"items"`
}

type OwnedGem struct {
	ID           string `json:"id"`
	DefinitionID string `json:"definition_id"`
	Name         string `json:"name"`
	Payout       int    `json:"payout"`
}

var gemCatalog = sync.OnceValues(gemstore.DefaultCatalog)

// gemName is a gem's display name, or its ID when the catalog lacks it.
func gemName(id string) string {
	if catalog, err := gemCatalog(); err == nil {
		if gem, ok := catalog.FindGemByID(id); ok {
			return gem.Name
		}
	}
	return id
}

func ownedGemBox(box gemstore.GemBox) (OwnedGemBox, error) {
	catalog, err := gemCatalog()
	if err != nil {
		return OwnedGemBox{}, err
	}
	gems := make([]OwnedGem, 0, len(box.Items))
	for _, inst := range box.Items {
		gem, _ := catalog.FindGemByID(inst.DefinitionID)
		gems = append(gems, OwnedGem{ID: inst.ID, DefinitionID: inst.DefinitionID, Name: cmp.Or(gem.Name, inst.DefinitionID), Payout: gem.SalePrice()})
	}
	return OwnedGemBox{Capacity: box.Capacity, Items: gems}, nil
}

func (h *Handler) gemStoreSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.gemstore == nil {
		return nil, errSceneNotConfigured
	}
	char := r.Snapshot.Character
	box, err := h.gemstore.GetGemBox(ctx, char.ID)
	if err != nil {
		return nil, err
	}
	owned, err := ownedGemBox(box)
	if err != nil {
		return nil, err
	}
	items, err := h.storedItems(ctx, char.ID)
	if err != nil {
		return nil, err
	}
	onSale := append([]gemstore.Gem{}, h.gemstore.GetCatalog(char.JobLevel)...)
	for i, gem := range onSale {
		onSale[i].Price = gem.ShopPrice()
	}
	return GemStoreSceneData{Parent: "town", GemBox: owned,
		Catalog: onSale,
		Recipes: append([]gemstore.Recipe{}, h.gemstore.GetRecipes()...), DepotItems: items}, nil
}

var gemStoreFacility = facility{
	title: "宝石店", commands: []string{"gemstore_buy", "gemstore_sell", "gemstore_send", "gemstore_synthesize", "gemstore_appraise", "gemstore_sort"},
	read: (*Handler).gemStoreSceneData, placeLog: true,
	npc: &npcProfile{name: "@ジェマ", wordsOf: gemStoreWords},
}

// gemStoreWords recommends a random gem on sale at the speaker's tier (gem_store.cgi @words).
func gemStoreWords(h *Handler, _ context.Context, char corecharacter.Character) ([]string, error) {
	words := []string{
		"宝石店へようこそ。色とりどりの宝石を取り揃えております", "お探しの色や、お気に入りの石はございますか？",
		"お持ちの宝石や道具を組み合わせて、新しい宝石へ仕上げることもできますよ", "それぞれの宝石には、独自の不思議な力が宿っているんです",
	}
	if h.gemstore == nil {
		return words, nil
	}
	if sales := h.gemstore.GetCatalog(char.JobLevel); len(sales) > 0 {
		words = append(words, "{name}さんには"+sales[random.Intn(len(sales))].Name+"がよくお似合いになりそうですね")
	}
	return words, nil
}
