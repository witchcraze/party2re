package http

import (
	"context"
	"fmt"
	"slices"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/shop"
)

type ShopQuantityBounds struct {
	Minimum int `json:"minimum"`
	Maximum int `json:"maximum"`
}

type ShopPurchaseParams struct {
	ItemDefinitionID string `json:"item_definition_id"`
}

type ShopProduct struct {
	shop.CatalogItem
	SelectParams   playercontext.Subject `json:"select_params"`
	PurchaseParams ShopPurchaseParams    `json:"purchase_params"`
}

// ShopNPCObservation keeps NPC facts; dialogue comes from npc_talk/npc_inspect.
type ShopNPCObservation struct {
	shop.NPCInspectResult
}

type ShopSceneInfo struct {
	Parent   string             `json:"parent"`
	Title    string             `json:"title"`
	ShopType shop.ShopType      `json:"shop_type"`
	NPC      ShopNPCObservation `json:"npc"`
	// Quantity bounds one shop_batch_purchase line.
	Quantity ShopQuantityBounds `json:"quantity"`
	// SaleOffer is the item in this shop's hand; null when that hand is empty.
	SaleOffer *shop.SaleOffer `json:"sale_offer"`
	// Recipes are the accessory shop's synthesis recipes.
	Recipes []shop.SynthesisRecipe `json:"recipes,omitempty"`
}

// ShopCatalogSceneData pages the shop's products: Items are those on sale one by
// one and BatchItems those on sale together; helper requests withhold different ones.
type ShopCatalogSceneData struct {
	ShopSceneInfo
	Items      []ShopProduct `json:"items"`
	BatchItems []ShopProduct `json:"batch_items"`
	Page       ScenePage     `json:"page"`
}

type ShopProductSceneData struct {
	ShopSceneInfo
	Product ShopProduct `json:"product"`
}

func (h *Handler) shopSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.shops == nil {
		return nil, errSceneNotConfigured
	}
	n := r.Navigation.Selection
	kind := shop.ShopType(strings.TrimPrefix(n.Destination, "shop_"))
	catalog, err := h.shops.GetCatalog(ctx, kind, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	inspect, err := h.shops.InspectNPC(ctx, kind, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	offer, err := h.shops.GetSaleOffer(ctx, kind, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	info := ShopSceneInfo{Parent: "town", Title: catalog.Title, ShopType: catalog.ShopType,
		NPC:      ShopNPCObservation{NPCInspectResult: inspect},
		Quantity: ShopQuantityBounds{Minimum: 1, Maximum: shop.MaxTransactionQuantity}, SaleOffer: offer}
	if kind == shop.ShopTypeAccessory {
		info.Recipes = shop.AllSynthesisRecipes()
	}
	products := make([]ShopProduct, 0, len(catalog.Items))
	for _, p := range catalog.Items {
		product := ShopProduct{CatalogItem: p, SelectParams: playercontext.Subject{Kind: "item", ID: p.ID}, PurchaseParams: ShopPurchaseParams{ItemDefinitionID: p.ID}}
		if n.Subject != (playercontext.Subject{}) && p.ID == n.Subject.ID {
			return ShopProductSceneData{ShopSceneInfo: info, Product: product}, nil
		}
		products = append(products, product)
	}
	if n.Subject != (playercontext.Subject{}) {
		// A catalog may change between the selector read and this projection.
		return nil, playercontext.ErrSelectionNotFound
	}
	slices.SortFunc(products, func(a, b ShopProduct) int { return strings.Compare(a.ID, b.ID) })
	limit := n.Limit
	if limit == 0 {
		limit = 20
	}
	start := min(n.Offset, len(products))
	end := min(start+limit, len(products))
	page := ScenePage{Mode: "offset", Offset: n.Offset, Limit: limit}
	if end < len(products) {
		page.Next = &playercontext.PageParams{Destination: n.Destination, Offset: end, Limit: limit}
	}
	single, batch := []ShopProduct{}, []ShopProduct{}
	for _, p := range products[start:end] {
		if p.Purchasable {
			single = append(single, p)
		}
		if p.BatchPurchasable {
			batch = append(batch, p)
		}
	}
	return ShopCatalogSceneData{ShopSceneInfo: info, Items: single, BatchItems: batch, Page: page}, nil
}

// shopSaleOffer offers ＠うる only for the observed sale candidate.
func shopSaleOffer(info ShopSceneInfo) scenePresentation {
	presentation := scenePresentation{title: &info.Title}
	if info.SaleOffer == nil {
		presentation.hide = []string{"shop_sell"}
	} else {
		presentation.templates = map[string]map[string]any{"shop_sell": {"item_instance_id": info.SaleOffer.ItemInstanceID}}
	}
	return presentation
}

// shopInspects are the shop.cgi files' shiraberu_npc; an empty one uses the default.
var shopInspects = map[shop.ShopType]string{
	shop.ShopTypeWeapon: "よせよ、俺を品定めしてどうするんだ",
	shop.ShopTypeArmor:  "うわっ、そんなにじろじろ見られると照れるッスよ！",
	shop.ShopTypeItem:   "ふにゃ？あたしに何かご用ですかぁ？",
}

// shopWords builds a shop's legacy @words. Lines naming a random product pick
// from the actor's whole sales tier, as legacy $sales[int(rand(@sales))] does.
func shopWords(kind shop.ShopType) func(*Handler, context.Context, corecharacter.Character) ([]string, error) {
	return func(_ *Handler, _ context.Context, c corecharacter.Character) ([]string, error) {
		ids, err := shop.GetSalesItemIDs(kind, c.JobLevel)
		if err != nil {
			return nil, err
		}
		catalog, err := coreitem.DefaultCatalog()
		if err != nil {
			return nil, err
		}
		def, err := catalog.FindByID(ids[random.Intn(len(ids))])
		if err != nil {
			return nil, err
		}
		title, _ := shop.GetShopMeta(kind)
		n, pick := c.Name, def.Name
		switch kind {
		case shop.ShopTypeWeapon:
			return []string{
				"武器屋へようこそ！手ぶらじゃ魔物と渡り合えないぜ",
				n + "の手には" + pick + "あたりがしっくりきそうだぜ",
				"今の" + n + "に推すなら" + pick + "だな！",
				"銅の剣をどれにしようか迷う……って、つまんねえか",
				"よう、いらっしゃい！目当ての業物は決まってるか？",
				"身のこなしが速いと、急所を突きやすくなるし敵の一撃もかわせるぜ",
				"威力の高い武器ほど重くて動きが鈍る。自分の腕前に合う一本を選びな",
				"使い手の実力しだいで切れ味が化ける不思議な武器が、どこかに眠ってるらしいぜ",
				"魔物にやられても財布の中身が減る心配はない。気負わず挑んでこい",
				fmt.Sprintf("%s、攻撃力%dか。Lv.%dの腕前としては大したもんだぜ！", n, c.Stats.Attack, c.Level),
				fmt.Sprintf("%sはもう%d回も転職してるんだな。場数を踏んだ相手には、とっておきの品も出してやるぜ！", n, c.JobLevel),
			}, nil
		case shop.ShopTypeArmor:
			return []string{
				"防具屋へようこそッス！ちゃんと身につけておけば痛手をぐっと減らせるッスよ",
				"敵の攻撃を避けたいなら、素早さも大事ッスよ！",
				"動きの軽さを補いたいなら、ステテコパンツがイチ押しッス！",
				"装備の効き目や重さの感じ方は、戦いのたびに変わるッスよ",
				n + "さんには" + pick + "がよく映えそうッスね！",
				"頑丈な鎧で受け止めるか、軽い服でひらりとかわすか、どっちの流儀ッスか？",
				"あっしもいつかは危ない水着を着こなしてみたいッス……！",
				fmt.Sprintf("%sさんの転職回数は%d回ッスね。経験を積んだお客さんには、もっと上の防具も並べられるッス！", n, c.JobLevel),
				fmt.Sprintf("%sさんの守備力は%dッスか！頼もしい守りッスね！", n, c.Stats.Defense),
			}, nil
		case shop.ShopTypeItem:
			return []string{
				"ようこそぉ、" + title + "へいらっしゃいニャ！",
				"旅立つ前に持ち物を整えておくと安心ニャよ",
				"かけだしの冒険者たんには、まず薬草をおすすめしてますぅ",
				"守りの石を持っておくと、敵からの痛みを和らげてくれるらしいニャ",
				n + "たん、ちょっと元気がないみたい？毒消し草でもかじっていくニャ",
				"もぐもぐ……この薬草、ほんのり甘いニャ。あわわっ、売り物をつまみ食いしちゃったニャ……",
				"天使の鈴はぼんやりしがちな人向けなんだって。べ、別にあたしのことじゃないニャ！",
				n + "たん、今晩のおかずに薬草たっぷりメニューはどうニャ？",
				n + "たんはお野菜ばっかり食べる派ですかぁ？",
				"魔法をよく使う人なら、魔法の聖水を忍ばせておくと頼もしいですよぉ",
				"噂なんだけど、どこかに「秘密の店」っていう不思議なお店があるらしいですよぉ",
				"本日イチオシの品はこれニャ！じゃーん、" + pick + "ニャ！",
			}, nil
		default:
			return []string{
				title + "へようこそ。よそじゃお目にかかれない品ばかり揃えてあるわ",
				n + "なら" + pick + "を選んでおけば間違いないわよ",
				"値が張るですって？うちだけの品なんだから文句はなしよ",
			}, nil
		}
	}
}

func shopFacility(kind shop.ShopType) facility {
	commands := []string{"shop_purchase", "shop_batch_purchase", "shop_sell"}
	if kind == shop.ShopTypeItem {
		commands = append(commands, "shop_secretshop")
	}
	if kind == shop.ShopTypeAccessory {
		commands = []string{"shop_purchase", "shop_sell", "shop_synthesize"}
	}
	title, name := shop.GetShopMeta(kind)
	npc := &npcProfile{name: name, wordsOf: shopWords(kind)}
	if inspect := shopInspects[kind]; inspect != "" {
		npc.inspect = name + "「" + inspect + "」"
	}
	if kind == shop.ShopTypeItem {
		npc.offer = &npcOffer{action: "shop_secretshop"}
	}
	bind := func(n playercontext.Selection, _ string) map[string]map[string]any {
		bound := make(map[string]map[string]any)
		for _, id := range []string{"shop_purchase", "shop_batch_purchase", "shop_sell"} {
			bound[id] = map[string]any{"shop_type": string(kind)}
		}
		if n.Subject != (playercontext.Subject{}) {
			bound["shop_purchase"]["item_definition_id"] = n.Subject.ID
		}
		return bound
	}
	// A batch is chosen from the list, which a selected product replaces.
	selected := slices.DeleteFunc(slices.Clone(commands), func(id string) bool { return id == "shop_batch_purchase" })
	return facility{title: title, commands: commands, subjectCommands: selected, bind: bind, read: (*Handler).shopSceneData, placeLog: true, npc: npc,
		present: func(h *Handler, ctx context.Context, result playercontext.Result, data any) scenePresentation {
			var presentation scenePresentation
			switch data := data.(type) {
			case ShopCatalogSceneData:
				presentation = shopSaleOffer(data.ShopSceneInfo)
				presentation.next = data.Page.Next
			case ShopProductSceneData:
				presentation = shopSaleOffer(data.ShopSceneInfo)
			}
			// ＠ひみつのみせ is offered only by the keeper's inspection (item.cgi shiraberu_npc).
			if kind == shop.ShopTypeItem {
				presentation.hide = append(presentation.hide, "shop_secretshop")
			}
			return presentation
		}}
}
