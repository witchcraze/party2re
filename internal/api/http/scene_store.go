package http

import (
	"context"
	"errors"
	"maps"
	"slices"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/town"
)

// TownDistrictSceneData is one legacy town (town1..town4): its active houses
// and stores, with the ＠たてる (Town) and ＠みせ construction terms. Selecting a
// store observes StoreSceneData; a house names its owner's Home subject.
type TownDistrictSceneData struct {
	Parent     string           `json:"parent"`
	Town       town.Town        `json:"town"`
	Houses     []home.TownHouse `json:"houses"`
	Stores     []TownStore      `json:"stores"`
	StoreTerms StoreBuildTerms  `json:"store_terms"`
}

// TownStore names the owner, whom a renamed store's signboard no longer gives.
type TownStore struct {
	store.Store
	OwnerName string `json:"owner_name"`
}

type StoreBuildTerms struct {
	Price       int      `json:"price"`
	CycleDays   int      `json:"cycle_days"`
	MaxStores   int      `json:"max_stores"`
	HouseStyles []string `json:"house_styles"`
}

// StoreSceneData is a selected store. The scene registry admits the owner or
// the visitor command set, as legacy store.cgi does.
type StoreSceneData struct {
	Parent  string             `json:"parent"`
	Details store.StoreDetails `json:"details"`
	IsOwner bool               `json:"is_owner"`
	// The owner's choices, empty for a visitor. DepotItems is also empty at the
	// listing limit, when legacy only says so (store.cgi:91–93,206–207).
	DepotItems []DepotSceneItem  `json:"depot_items"`
	Wallpapers []WallpaperChoice `json:"wallpapers"`
	Furniture  []StoreFurniture  `json:"furniture"`
}

// StoreFurniture is one ＠いんてりあ choice with the balance it requires.
type StoreFurniture struct {
	FurnitureID string `json:"furniture_id"`
	Price       int    `json:"price"`
}

var (
	storeFurniture = func() []StoreFurniture {
		out := make([]StoreFurniture, 0, len(store.ValidFurnitures))
		for _, id := range slices.Sorted(maps.Keys(store.ValidFurnitures)) {
			out = append(out, StoreFurniture{FurnitureID: id, Price: store.InteriorPrice})
		}
		return out
	}()
)

var (
	storeOwnerCommands   = []string{"store_list_gold", "store_list_barter", "store_withdraw", "store_rename", "store_wallpaper", "store_interior_add", "store_interior_rename", "store_interior_clean"}
	storeVisitorCommands = []string{"store_buy", "store_trade"}
)

func (h *Handler) townDistrictSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.stores == nil || h.homes == nil {
		return nil, errSceneNotConfigured
	}
	n := r.Navigation.Selection
	if n.Subject != (playercontext.Subject{}) {
		details, err := h.stores.GetStore(ctx, n.Subject.ID)
		if errors.Is(err, store.ErrStoreNotFound) || errors.Is(err, store.ErrStoreExpired) || (err == nil && details.Store.TownID != n.Destination) {
			return nil, playercontext.ErrSelectionNotFound
		}
		if err != nil {
			return nil, err
		}
		data := StoreSceneData{Parent: n.Destination, Details: *details, IsOwner: details.Store.CharacterID == r.Snapshot.Character.ID,
			DepotItems: []DepotSceneItem{}, Wallpapers: []WallpaperChoice{}, Furniture: []StoreFurniture{}}
		if !data.IsOwner {
			return data, nil
		}
		data.Wallpapers, data.Furniture = wallpaperChoices, storeFurniture
		if len(details.GoldSales)+len(details.BarterSales) < details.MaxSales {
			data.DepotItems, err = h.storedItems(ctx, r.Snapshot.Character.ID)
		}
		return data, err
	}
	t, ok := town.GetTown(n.Destination)
	if !ok {
		return nil, errSceneNotConfigured
	}
	houses, err := h.homes.ListTownHouses(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	stores, err := h.stores.GetTownStores(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	owned := make([]TownStore, 0, len(stores))
	for _, st := range stores {
		owner, err := h.characters.Get(ctx, st.CharacterID)
		if errors.Is(err, corecharacter.ErrNotFound) {
			continue // deleted since the list was read, and the store with them
		}
		if err != nil {
			return nil, err
		}
		owned = append(owned, TownStore{st, owner.Name})
	}
	return TownDistrictSceneData{Parent: "town", Town: t, Houses: append([]home.TownHouse{}, houses...), Stores: owned,
		StoreTerms: StoreBuildTerms{Price: store.StorePrice, CycleDays: store.StoreCycleDays, MaxStores: store.MaxTownStores, HouseStyles: t.HouseStyles}}, nil
}

func townDistrictFacility(name string) facility {
	return facility{title: name, commands: []string{"house_build", "store_build"}, subjectCommands: storeVisitorCommands, ownedSubjectCommands: storeOwnerCommands,
		bind: func(n playercontext.Selection, _ string) map[string]map[string]any {
			return map[string]map[string]any{"house_build": {"town_id": n.Destination}, "store_build": {"town_id": n.Destination},
				"store_buy": {"store_id": n.Subject.ID}, "store_trade": {"store_id": n.Subject.ID}}
		},
		// A store keeps its own log and members, keyed by its owner's lasting
		// store (store.cgi:1,18,26); the district keeps the town's (town1.cgi:11).
		place: func(_ *Handler, _ context.Context, r playercontext.Result) (placelog.Place, error) {
			if n := r.Navigation; n != nil && n.Selection.Subject != (playercontext.Subject{}) {
				return placelog.Place{Kind: "store", ID: n.Selection.Subject.ID}, nil
			}
			return placelog.Place{Kind: placelog.KindFacility, ID: r.Snapshot.LocationID}, nil
		},
		present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
			d, ok := data.(StoreSceneData)
			if !ok {
				return scenePresentation{}
			}
			// Placed interiors are the store's NPC members (store.cgi:649-653).
			p := scenePresentation{title: &d.Details.Store.StoreName}
			for _, in := range d.Details.Interiors {
				p.members = append(p.members, PlaceMember{Kind: "npc", Name: in.Name, Color: npcColor})
			}
			return p
		},
		read: (*Handler).townDistrictSceneData, placeLog: true}
}
