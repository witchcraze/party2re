package http

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type gemStoreSceneService struct {
	GemStoreService
	box          gemstore.GemBox
	boxErr       error
	catalogLevel int
	mutations    int
	recipes      []gemstore.Recipe
}

func (s *gemStoreSceneService) GetGemBox(_ context.Context, actor string) (gemstore.GemBox, error) {
	if actor != "hero" {
		return gemstore.GemBox{}, errors.New("wrong gem-box owner")
	}
	return s.box, s.boxErr
}

func (s *gemStoreSceneService) GetCatalog(jobLevel int) []gemstore.Gem {
	s.catalogLevel = jobLevel
	return []gemstore.Gem{{ID: "gem_atk_1", Name: "攻撃の宝珠Ⅰ", Price: 60}}
}

func (s *gemStoreSceneService) GetRecipes() []gemstore.Recipe {
	return s.recipes
}
func (s *gemStoreSceneService) BuyGem(context.Context, string, string) (gemstore.BuyResult, error) {
	s.mutations++
	return gemstore.BuyResult{}, nil
}

func gemStoreSceneRouter(t *testing.T, service GemStoreService, destination string, stored ...storedDepot) (*gatewayFixture, *gatewayNavigationStore, http.Handler) {
	t.Helper()
	f := newGatewayFixture(t)
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: destination}}
	pc := playercontext.NewService(f, f, timertest.NewMemoryService(), playercontext.WithNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true},
		playercontext.SceneDefinition{ID: "gemstore", Parent: "town"}))
	options := []Option{WithPlayerContext(pc), func(h *Handler) { h.homes = f }}
	if service != nil {
		options = append(options, WithGemStore(service), WithDepot(append(stored, storedDepot{})[0]))
	}
	h, err := NewHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{}, options...)
	if err != nil {
		t.Fatal(err)
	}
	return f, store, h.Router()
}

func TestGemStoreSceneObservesOwnedFactsWithoutWrites(t *testing.T) {
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	service := &gemStoreSceneService{box: gemstore.GemBox{CharacterID: "hero", Capacity: 15, Items: []coreitem.Instance{{ID: "owned-gem", DefinitionID: "gem_atk_1", Quantity: 1}}}}
	service.recipes = catalog.AllRecipes()
	f, store, router := gemStoreSceneRouter(t, service, "gemstore", storedDepot{items: storedRows()})
	f.char.JobLevel = 30
	status, observation := navigationGET(t, router)
	if status != 200 || observation.Scene.Kind != "facility" || observation.Scene.Title != "宝石店" || observation.Scene.Support.Observation != "details" {
		t.Fatalf("projection: %d %+v", status, observation)
	}
	data := decodeSceneData[GemStoreSceneData](t, observation)
	if data.Parent != "town" || data.GemBox.Capacity != 15 || len(data.GemBox.Items) != 1 || data.GemBox.Items[0].ID != "owned-gem" ||
		len(data.Catalog) != 1 || len(data.Recipes) != 56 || service.catalogLevel != 30 {
		t.Fatalf("lost facts: %+v (catalog level %d)", data, service.catalogLevel)
	}
	if len(data.DepotItems) != 25 || data.DepotItems[0].ID != "i0" || data.DepotItems[0].Name != "薬草" {
		t.Fatalf("appraisal choices: %+v", data.DepotItems)
	}
	// The list states what a purchase charges and a sale pays, as the original prints them.
	owned, _ := catalog.FindGemByID("gem_atk_1")
	if data.Catalog[0].Price != 300 || data.GemBox.Items[0].Payout != owned.Price/2 || data.GemBox.Items[0].Name != owned.Name {
		t.Fatalf("gem prices: %+v %+v", data.Catalog, data.GemBox)
	}
	items, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, recipe := range data.Recipes {
		gem, ok := catalog.FindGemByID(recipe.ResultID)
		if !ok || recipe.ResultName != gem.Name {
			t.Fatalf("missing result identity/name: %+v", recipe)
		}
		for _, material := range [][2]string{{recipe.Material1, recipe.Material1Name}, {recipe.Material2, recipe.Material2Name}} {
			if gem, ok := catalog.FindGemByID(material[0]); ok {
				if material[1] != gem.Name {
					t.Fatalf("missing gem name: %+v", recipe)
				}
			} else if item, err := items.FindByID(material[0]); err != nil || material[1] != item.Name {
				t.Fatalf("missing item name: %+v", recipe)
			}
		}
	}
	for _, action := range []string{"gemstore_buy", "gemstore_sell", "gemstore_send", "gemstore_synthesize", "gemstore_appraise", "gemstore_sort", "scene_back"} {
		if !slices.ContainsFunc(observation.AvailableActions, func(a ContextAction) bool { return a.Action == action }) {
			t.Fatalf("missing connected choice %s: %+v", action, observation.AvailableActions)
		}
	}
	if store.writes != 0 || service.mutations != 0 || f.executions != 0 {
		t.Fatalf("GET wrote: %d %d %d", store.writes, service.mutations, f.executions)
	}
	store.selection.Destination = "town"
	if status, town := navigationGET(t, router); status != 200 || !slices.ContainsFunc(decodeSceneData[TownSceneData](t, town).Destinations, func(d SceneDestination) bool {
		return d.ID == "gemstore" && d.Supported && d.EnterParams.Destination == "gemstore"
	}) {
		t.Fatalf("missing town entry: %d %+v", status, town)
	}
}

func TestGemStoreSceneRequiredReadFailure(t *testing.T) {
	for _, tc := range []struct {
		service *gemStoreSceneService
		stored  storedDepot
	}{
		{&gemStoreSceneService{boxErr: errors.New("private gem-box failure")}, storedDepot{}},
		{&gemStoreSceneService{}, storedDepot{err: errors.New("private Depot failure")}},
	} {
		_, store, router := gemStoreSceneRouter(t, tc.service, "gemstore", tc.stored)
		if status, observation := navigationGET(t, router); status != 500 || observation.Scene.Data != nil || store.writes != 0 {
			t.Fatalf("partial observation: %d %+v", status, observation)
		}
	}
}

func TestGemStoreSceneUnconfigured(t *testing.T) {
	_, store, router := gemStoreSceneRouter(t, nil, "gemstore")
	if status, _ := navigationGET(t, router); status != http.StatusNotImplemented || store.writes != 0 {
		t.Fatalf("missing service: %d", status)
	}
}

func TestGemStoreWordsRecommendAGemOnSaleAtTheActorsTier(t *testing.T) {
	service := &gemStoreSceneService{}
	words, err := gemStoreWords(&Handler{gemstore: service}, context.Background(), corecharacter.Character{JobLevel: 30})
	if err != nil || len(words) != 5 || words[4] != "{name}さんには攻撃の宝珠Ⅰがよくお似合いになりそうですね" || service.catalogLevel != 30 {
		t.Fatalf("words %q (catalog level %d): %v", words, service.catalogLevel, err)
	}
}
