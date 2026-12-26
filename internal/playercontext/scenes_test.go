package playercontext

import (
	"context"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/runhost"
)

type stubSpectateRooms struct{}

func (stubSpectateRooms) AdmitSpectator(context.Context, string, string) error { return nil }
func (stubSpectateRooms) LeaveRoom(context.Context, string, string, string) (*runhost.DeliveryOutcome, error) {
	return nil, nil
}

func (stubSpectateRooms) SpectateRoom(context.Context, string, string) (*runhost.Spectation, error) {
	return nil, nil
}

func testSceneProviders() SceneProviders {
	allowChar := func(character.Character) bool { return true }
	allowEnter := func(context.Context, character.Character) (bool, error) { return true, nil }
	allowSubj := func(context.Context, string, string) (bool, error) { return true, nil }
	return SceneProviders{
		BlackMarketEligible:   allowChar,
		GodHeavenEligible:     allowChar,
		GodUnderworldEligible: allowChar,
		SecretShopEligible:    allowChar,
		SecretShopAvailable:   allowSubj,
		HomeAvailable:         allowSubj,
		HomeOwned:             allowSubj,
		HomeImageCanEnter:     allowEnter,
		GuildAvailable:        allowSubj,
		GuildCanEnter:         allowEnter,
		PartyAvailable:        allowSubj,
		SpectateRooms:         stubSpectateRooms{},
		CasinoAvailable:       allowSubj,
		TownIDs:               []string{"town1", "town2"},
		StoreAvailable:        allowSubj,
		StoreOwned:            allowSubj,
		ShopTypes:             []string{"weapon", "item"},
		ShopAvailable:         func(context.Context, string, string, string) (bool, error) { return true, nil },
	}
}

func TestDefaultScenesBuildsGraphFromCatalogs(t *testing.T) {
	var storeCalls []string
	var shopCalls []string
	p := testSceneProviders()
	p.StoreAvailable = func(_ context.Context, townID, storeID string) (bool, error) {
		storeCalls = append(storeCalls, townID+":"+storeID)
		return townID == "town2" && storeID == "s2", nil
	}
	p.ShopAvailable = func(_ context.Context, shopType, actorID, itemID string) (bool, error) {
		shopCalls = append(shopCalls, shopType+":"+actorID+":"+itemID)
		return shopType == "item" && itemID == "item-001", nil
	}

	r := &queryReaders{ctx: context.Background()}
	svc := NewService(r, r, r,
		WithNavigation(&navigationStore{}, DefaultScenes(p)...),
		WithGodVisitForfeit(func(context.Context, string) error { return nil }),
		WithEntryEffects(EntryEffects{
			ClaimAlchemy:  func(context.Context, string) (any, error) { return nil, nil },
			OpenOwnRecord: func(context.Context, string, string) (any, error) { return nil, nil },
			Log:           &entryLog{},
		}),
	)
	defs := svc.SceneDefinitions()
	byID := make(map[string]SceneDefinition, len(defs))
	for _, d := range defs {
		byID[d.ID] = d
	}
	for _, id := range []string{"town", "town1", "town2", "shop_weapon", "shop_item", "secretshop", "home", "home_profile", "home_image", "spectate", "god", "u_god"} {
		if _, ok := byID[id]; !ok {
			t.Fatalf("missing scene %s", id)
		}
	}
	if ok, err := byID["town1"].SubjectAvailable(r.ctx, "hero", "s2"); err != nil || ok {
		t.Fatalf("town1 store = %t %v, want false nil", ok, err)
	}
	if ok, err := byID["town2"].SubjectAvailable(r.ctx, "hero", "s2"); err != nil || !ok {
		t.Fatalf("town2 store = %t %v, want true nil", ok, err)
	}
	if !slices.Equal(storeCalls, []string{"town1:s2", "town2:s2"}) {
		t.Fatalf("store calls = %v", storeCalls)
	}
	if ok, err := byID["shop_weapon"].SubjectAvailable(r.ctx, "hero", "item-001"); err != nil || ok {
		t.Fatalf("shop_weapon = %t %v, want false nil", ok, err)
	}
	if ok, err := byID["shop_item"].SubjectAvailable(r.ctx, "hero", "item-001"); err != nil || !ok {
		t.Fatalf("shop_item = %t %v, want true nil", ok, err)
	}
	if !slices.Equal(shopCalls, []string{"weapon:hero:item-001", "item:hero:item-001"}) {
		t.Fatalf("shop calls = %v", shopCalls)
	}
}

func TestDefaultScenesPanicsOnMissingProvider(t *testing.T) {
	cases := map[string]func(*SceneProviders){
		"BlackMarketEligible":   func(p *SceneProviders) { p.BlackMarketEligible = nil },
		"GodHeavenEligible":     func(p *SceneProviders) { p.GodHeavenEligible = nil },
		"GodUnderworldEligible": func(p *SceneProviders) { p.GodUnderworldEligible = nil },
		"SecretShopEligible":    func(p *SceneProviders) { p.SecretShopEligible = nil },
		"SecretShopAvailable":   func(p *SceneProviders) { p.SecretShopAvailable = nil },
		"HomeAvailable":         func(p *SceneProviders) { p.HomeAvailable = nil },
		"HomeOwned":             func(p *SceneProviders) { p.HomeOwned = nil },
		"HomeImageCanEnter":     func(p *SceneProviders) { p.HomeImageCanEnter = nil },
		"GuildAvailable":        func(p *SceneProviders) { p.GuildAvailable = nil },
		"GuildCanEnter":         func(p *SceneProviders) { p.GuildCanEnter = nil },
		"PartyAvailable":        func(p *SceneProviders) { p.PartyAvailable = nil },
		"SpectateRooms":         func(p *SceneProviders) { p.SpectateRooms = nil },
		"CasinoAvailable":       func(p *SceneProviders) { p.CasinoAvailable = nil },
		"StoreAvailable":        func(p *SceneProviders) { p.StoreAvailable = nil },
		"StoreOwned":            func(p *SceneProviders) { p.StoreOwned = nil },
		"ShopAvailable":         func(p *SceneProviders) { p.ShopAvailable = nil },
	}
	for name, omit := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatalf("expected panic when %s is nil", name)
				}
			}()
			p := testSceneProviders()
			omit(&p)
			DefaultScenes(p)
		})
	}
}
