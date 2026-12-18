package http

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/wallpaper"
)

type storeSceneService struct {
	StoreService
	stores                     map[string]store.TownStore
	houses                     []home.TownHouse
	interiors                  []store.Interior
	sales                      []store.Sale
	townErr, getErr, housesErr error
	reads, mutations           int
	chars                      *gatewayFixture
}

// districtHomes adds the town house surface to the gateway fixture's Home service.
type districtHomes struct {
	HomeService
	s *storeSceneService
}

func (d districtHomes) ListTownHouses(_ context.Context, townID string) ([]home.TownHouse, error) {
	d.s.reads++
	var rows []home.TownHouse
	for _, h := range d.s.houses {
		if h.TownID == townID {
			rows = append(rows, h)
		}
	}
	return rows, d.s.housesErr
}

func (d districtHomes) BuildHouse(_ context.Context, actor, townID, style string) (*home.TownHouse, error) {
	d.s.mutations++
	return &home.TownHouse{CharacterID: actor, OwnerName: "Hero", TownID: townID, HouseStyle: style, ExpiresAt: time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC)}, nil
}

func (s *storeSceneService) GetTownStores(_ context.Context, townID string) ([]store.TownStore, error) {
	s.reads++
	var rows []store.TownStore
	for _, st := range s.stores {
		if st.TownID == townID {
			rows = append(rows, st)
		}
	}
	return rows, s.townErr
}

func (s *storeSceneService) GetStore(_ context.Context, id string) (*store.StoreDetails, error) {
	s.reads++
	if s.getErr != nil {
		return nil, s.getErr
	}
	st, ok := s.stores[id]
	if !ok {
		return nil, store.ErrStoreNotFound
	}
	return &store.StoreDetails{Store: st.Store, OwnerName: "Owner", GoldSales: append([]store.Sale{}, s.sales...), BarterSales: []store.Sale{}, Interiors: append([]store.Interior{}, s.interiors...), MaxSales: store.BaseMaxListings}, nil
}

func (s *storeSceneService) BuyItem(context.Context, string, string, string) (*store.Sale, error) {
	s.mutations++
	return &store.Sale{}, nil
}

func storeSceneRouter(t *testing.T, service *storeSceneService, selection playercontext.Selection, options ...Option) (*gatewayNavigationStore, http.Handler) {
	t.Helper()
	f := newGatewayFixture(t)
	service.chars = f
	nav := &gatewayNavigationStore{selection: selection}
	scenes := []playercontext.SceneDefinition{{ID: "town", Pageable: true}}
	for _, id := range []string{"town1", "town2", "town3", "town4"} {
		scenes = append(scenes, playercontext.SceneDefinition{ID: id, Parent: "town", SubjectKind: "store",
			SubjectAvailable: func(context.Context, string, string) (bool, error) { return true, nil },
			SubjectOwned: func(_ context.Context, actor, target string) (bool, error) {
				return service.stores[target].CharacterID == actor, nil
			}})
	}
	pc := playercontext.NewService(f, f, timertest.NewMemoryService(), playercontext.WithNavigation(nav, scenes...))
	h, err := NewHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{}, append([]Option{WithPlayerContext(pc), WithStore(service), WithDepot(storedDepot{items: storedRows()}), WithHome(districtHomes{f, service})}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	return nav, h.Router()
}

func actionNames(actions []ContextAction) []string {
	names := make([]string, len(actions))
	for i, a := range actions {
		names[i] = a.Action
	}
	return names
}

func newStoreSceneService() *storeSceneService {
	exp := time.Now().Add(time.Hour)
	return &storeSceneService{stores: map[string]store.TownStore{
		"mine":  {Store: store.Store{ID: "mine", CharacterID: "hero", TownID: "town1", StoreName: "@Heroの店@", ExpiresAt: exp}, OwnerName: "Hero"},
		"peer":  {Store: store.Store{ID: "peer", CharacterID: "peer", TownID: "town1", StoreName: "@Peerの店@", ExpiresAt: exp}, OwnerName: "Peer"},
		"other": {Store: store.Store{ID: "other", CharacterID: "peer2", TownID: "town2", StoreName: "@Peer2の店@", ExpiresAt: exp}, OwnerName: "Peer2"},
	}, houses: []home.TownHouse{
		{CharacterID: "peer", OwnerName: "Peer", TownID: "town1", HouseStyle: "002", ExpiresAt: exp},
		{CharacterID: "peer2", OwnerName: "Peer2", TownID: "town2", HouseStyle: "005", ExpiresAt: exp},
	}}
}

func TestTownHubListsLegacyTowns(t *testing.T) {
	_, router := storeSceneRouter(t, newStoreSceneService(), playercontext.Selection{Destination: "town"})
	status, observation := navigationGET(t, router)
	data := decodeSceneData[TownSceneData](t, observation)
	var titles []string
	for _, d := range data.Destinations {
		titles = append(titles, d.Title)
	}
	if status != 200 || !slices.Equal(titles, []string{"メケメケ村", "キノコ町", "スライム町", "ガイア国"}) {
		t.Fatalf("towns: %d %v", status, titles)
	}
}

func TestTownDistrictObservesHousesStoresAndBuildTerms(t *testing.T) {
	service := newStoreSceneService()
	peer := service.stores["peer"]
	peer.CharacterID = "other"
	peer.OwnerName = "Other"
	service.stores["peer"] = peer
	nav, router := storeSceneRouter(t, service, playercontext.Selection{Destination: "town1"})
	status, observation := navigationGET(t, router)
	data := decodeSceneData[TownDistrictSceneData](t, observation)
	if status != 200 || observation.Scene.Title != "メケメケ村" || observation.Scene.Support.Observation != "details" ||
		len(data.Stores) != 2 || len(data.Houses) != 1 || data.Houses[0].CharacterID != "peer" || data.Houses[0].OwnerName != "Peer" || data.Town.ID != "town1" || data.StoreTerms.Price != store.StorePrice || len(data.StoreTerms.HouseStyles) != 4 {
		t.Fatalf("district: %d %+v %+v", status, observation.Scene, data)
	}
	if !slices.ContainsFunc(data.Stores, func(st store.TownStore) bool { return st.ID == "peer" && st.OwnerName == "Other" }) {
		t.Fatalf("store owners: %+v", data.Stores)
	}
	if service.chars.characterCalls != 1 { // authorizeCharacter only; no per-store Get
		t.Fatalf("town district made %d character Gets, want 1 (auth only)", service.chars.characterCalls)
	}
	names := actionNames(observation.AvailableActions)
	for _, want := range []string{"house_build", "store_build", "scene_select", "scene_back"} {
		if !slices.Contains(names, want) {
			t.Fatalf("missing %s: %v", want, names)
		}
	}
	for _, a := range observation.AvailableActions {
		if (a.Action == "store_build" || a.Action == "house_build") && a.ParamsTemplate["town_id"] != "town1" {
			t.Fatalf("build template: %+v", a)
		}
		if a.Action == "scene_select" && a.ParamsTemplate["target_kind"] != "store" {
			t.Fatalf("select template: %+v", a)
		}
	}
	if slices.Contains(names, "store_buy") || service.mutations != 0 || nav.writes != 0 {
		t.Fatalf("district exposed store controls or wrote: %v %d %d", names, service.mutations, nav.writes)
	}
}

func TestStoreSceneOwnerAndVisitorCommands(t *testing.T) {
	for _, tc := range []struct {
		store string
		want  []string
		deny  []string
	}{
		{"mine", storeOwnerCommands, storeVisitorCommands},
		{"peer", storeVisitorCommands, storeOwnerCommands},
	} {
		t.Run(tc.store, func(t *testing.T) {
			service := newStoreSceneService()
			_, router := storeSceneRouter(t, service, playercontext.Selection{Destination: "town1", Subject: playercontext.Subject{Kind: "store", ID: tc.store}})
			status, observation := navigationGET(t, router)
			data := decodeSceneData[StoreSceneData](t, observation)
			if status != 200 || observation.Scene.Kind != "subject" || observation.Scene.Title != service.stores[tc.store].StoreName ||
				data.Parent != "town1" || data.IsOwner != (tc.store == "mine") || data.Details.GoldSales == nil || data.Details.BarterSales == nil {
				t.Fatalf("store: %d %+v %+v", status, observation.Scene, data)
			}
			names := actionNames(observation.AvailableActions)
			for _, want := range append(slices.Clone(tc.want), "scene_back") {
				if !slices.Contains(names, want) {
					t.Fatalf("missing %s: %v", want, names)
				}
			}
			for _, deny := range append(slices.Clone(tc.deny), "house_build", "store_build", "scene_select") {
				if slices.Contains(names, deny) {
					t.Fatalf("unexpected %s: %v", deny, names)
				}
			}
			if service.mutations != 0 {
				t.Fatal("GET mutated")
			}
		})
	}
}

// The owner chooses from the Depot, the wallpapers and the furniture; legacy
// lists the Depot only below the listing limit (store.cgi:91-93).
func TestStoreSceneOwnerChoices(t *testing.T) {
	for name, tc := range map[string]struct {
		store                        string
		sales                        int
		items, wallpapers, furniture int
	}{
		"owner":   {"mine", store.BaseMaxListings - 1, 25, len(wallpaper.Prices), len(store.ValidFurnitures)},
		"limit":   {"mine", store.BaseMaxListings, 0, len(wallpaper.Prices), len(store.ValidFurnitures)},
		"visitor": {"peer", 0, 0, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			service := newStoreSceneService()
			service.sales = make([]store.Sale, tc.sales)
			_, router := storeSceneRouter(t, service, playercontext.Selection{Destination: "town1", Subject: playercontext.Subject{Kind: "store", ID: tc.store}})
			status, observation := navigationGET(t, router)
			data := decodeSceneData[StoreSceneData](t, observation)
			if status != 200 || data.DepotItems == nil || len(data.DepotItems) != tc.items || len(data.Wallpapers) != tc.wallpapers || len(data.Furniture) != tc.furniture {
				t.Fatalf("%d items=%d wallpapers=%d furniture=%d", status, len(data.DepotItems), len(data.Wallpapers), len(data.Furniture))
			}
			if name == "owner" && (data.Wallpapers[0] != WallpaperChoice{"none", 0} || data.Furniture[0] != StoreFurniture{"001", store.InteriorPrice}) {
				t.Fatalf("first choices: %+v %+v", data.Wallpapers[0], data.Furniture[0])
			}
		})
	}
}

// Owner commands act on the actor's own store whatever store is selected, so
// they are admitted only while the actor's own store is the selected one.
func TestStoreCommandsFollowTheSelectedStoreOwnership(t *testing.T) {
	for _, tc := range []struct {
		store, body string
		status      int
	}{
		{"peer", `{"action":"store_rename","params":{"store_name":"x"}}`, 409},
		{"peer", `{"action":"store_buy","params":{"store_id":"peer","sale_id":"s"}}`, 200},
		{"mine", `{"action":"store_buy","params":{"store_id":"mine","sale_id":"s"}}`, 409},
		// Visitors act on the selected store's listings only (store.cgi:25,454,527).
		{"peer", `{"action":"store_buy","params":{"store_id":"mine","sale_id":"s"}}`, 409},
	} {
		service := newStoreSceneService()
		_, router := storeSceneRouter(t, service, playercontext.Selection{Destination: "town1", Subject: playercontext.Subject{Kind: "store", ID: tc.store}})
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", tc.body, nil)
		if status != tc.status || (service.mutations != 0) != (tc.status == 200) {
			t.Fatalf("%s %s: %d %s (mutations %d)", tc.store, tc.body, status, raw, service.mutations)
		}
		if tc.status == 409 {
			assertGatewayError(t, raw, "ACTION_UNAVAILABLE")
		}
	}
}

// ＠たてる builds in the observed town only, as legacy builds in the current town.
func TestHouseBuildIsBoundToTheObservedTown(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"action":"house_build","params":{"town_id":"town1","house_style":"001"}}`, true},
		{`{"action":"house_build","params":{"town_id":"town2","house_style":"005"}}`, false},
	} {
		service := newStoreSceneService()
		log := &fakePlaceLog{}
		_, router := storeSceneRouter(t, service, playercontext.Selection{Destination: "town1"}, WithPlaceLog(log))
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", tc.body, nil)
		if (status == 200) != tc.ok || (service.mutations == 1) != tc.ok {
			t.Fatalf("%s: %d %s (mutations %d)", tc.body, status, raw, service.mutations)
		}
		if !tc.ok {
			continue
		}
		assertEcho(t, log, status, raw, echoCase{action: "house_build", actor: "＠たてる>001", reply: "Hero の家を建てました！家の所有期間は 1月1日1時 までです"})
		// A town has no facility NPC, so legacy's default name speaks.
		if log.rows[0].Name != "＠" || log.places[0].ID != "town1" {
			t.Fatalf("speaker %q at %+v", log.rows[0].Name, log.places[0])
		}
	}
}

func TestStoreSceneUnavailableAndRequiredReads(t *testing.T) {
	for name, tc := range map[string]struct {
		selection playercontext.Selection
		mutate    func(*storeSceneService)
		status    int
		kind      string
	}{
		"other town":   {playercontext.Selection{Destination: "town1", Subject: playercontext.Subject{Kind: "store", ID: "other"}}, nil, 200, "selection_unavailable"},
		"missing":      {playercontext.Selection{Destination: "town1", Subject: playercontext.Subject{Kind: "store", ID: "gone"}}, nil, 200, "selection_unavailable"},
		"expired":      {playercontext.Selection{Destination: "town1", Subject: playercontext.Subject{Kind: "store", ID: "mine"}}, func(s *storeSceneService) { s.getErr = store.ErrStoreExpired }, 200, "selection_unavailable"},
		"store read":   {playercontext.Selection{Destination: "town1", Subject: playercontext.Subject{Kind: "store", ID: "mine"}}, func(s *storeSceneService) { s.getErr = errors.New("private read") }, 500, ""},
		"stores read":  {playercontext.Selection{Destination: "town1"}, func(s *storeSceneService) { s.townErr = errors.New("private read") }, 500, ""},
		"houses read":  {playercontext.Selection{Destination: "town1"}, func(s *storeSceneService) { s.housesErr = errors.New("private read") }, 500, ""},
		"unconfigured": {playercontext.Selection{Destination: "town1"}, nil, 501, ""},
	} {
		t.Run(name, func(t *testing.T) {
			service := newStoreSceneService()
			if tc.mutate != nil {
				tc.mutate(service)
			}
			var router http.Handler
			if name == "unconfigured" {
				f := newGatewayFixture(t)
				pc := playercontext.NewService(f, f, timertest.NewMemoryService(), playercontext.WithNavigation(&gatewayNavigationStore{selection: tc.selection},
					playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "town1", Parent: "town"}))
				h, err := NewHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithPlayerContext(pc), func(h *Handler) { h.homes = f })
				if err != nil {
					t.Fatal(err)
				}
				router = h.Router()
			} else {
				_, router = storeSceneRouter(t, service, tc.selection)
			}
			status, observation := navigationGET(t, router)
			if status != tc.status || (tc.kind != "" && observation.Scene.Kind != tc.kind) {
				t.Fatalf("%d %+v", status, observation.Scene)
			}
		})
	}
}

// Each store is its own place (store.cgi:18,26), apart from its town district
// (town1.cgi:11); its placed interiors are NPC members (store.cgi:649-653).
func TestSelectedStoreIsItsOwnPlace(t *testing.T) {
	service := newStoreSceneService()
	service.interiors = []store.Interior{{ID: "i1", Name: "001"}, {ID: "i2", Name: "机"}}
	log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
	placeMembers := &fakePlaceMembers{byPlace: map[placelog.Place][]placelog.Member{}}
	_, router := storeSceneRouter(t, service, playercontext.Selection{Destination: "town1", Subject: playercontext.Subject{Kind: "store", ID: "peer"}}, WithPlaceLog(log), WithPlaceMembers(placeMembers))
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"store_buy","params":{"store_id":"peer","sale_id":"s"}}`, nil)
	storePlace := placelog.Place{Kind: "store", ID: "peer"}
	rows := log.byPlace[storePlace]
	if status != 200 || len(log.byPlace) != 1 || len(rows) != 2 || rows[0].Name != "＠" || rows[1].Text != "＠かう>0" {
		t.Fatalf("store echo: %d %s %+v", status, raw, log.byPlace)
	}
	status, observation := navigationGET(t, router)
	members := observation.Scene.Members
	// The command refreshed the visitor into the store, listed after its interiors.
	if status != 200 || len(observation.Scene.PlaceLog) != 2 || len(members) != 3 ||
		members[0] != (PlaceMember{Kind: "npc", Name: "001", Color: npcColor}) || members[1] != (PlaceMember{Kind: "npc", Name: "机", Color: npcColor}) || members[2].Kind == "npc" {
		t.Fatalf("store observation: %d %+v", status, observation.Scene)
	}

	_, router = storeSceneRouter(t, service, playercontext.Selection{Destination: "town1"}, WithPlaceLog(log), WithPlaceMembers(placeMembers))
	if status, observation := navigationGET(t, router); status != 200 || len(observation.Scene.PlaceLog) != 0 || len(observation.Scene.Members) != 0 ||
		log.places[len(log.places)-1] != (placelog.Place{Kind: placelog.KindFacility, ID: "town1"}) {
		t.Fatalf("district shares the store log: %d %+v", status, observation.Scene)
	}
}
