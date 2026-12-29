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
	svc := newTestService(r, r, r,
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

func TestDefaultScenesAdmitCommandsViaQueryAndAdmitCommandWithoutHTTP(t *testing.T) {
	ctx := context.Background()
	p := testSceneProviders()
	p.ShopTypes = []string{"weapon", "item", "accessory"}
	p.HomeOwned = func(_ context.Context, actorID, ownerID string) (bool, error) {
		return actorID == ownerID, nil
	}
	p.StoreOwned = func(_ context.Context, actorID, storeID string) (bool, error) {
		return storeID == "mine", nil
	}

	r := &queryReaders{
		character: character.Character{ID: "hero", PlayerID: "owner", Money: 1000, Stats: character.Stats{HP: 10}},
		ctx:       ctx,
	}
	store := &navigationStore{}
	svc := newTestService(r, r, r,
		WithNavigation(store, DefaultScenes(p)...),
		WithGodVisitForfeit(func(context.Context, string) error { return nil }),
		WithEntryEffects(EntryEffects{
			ClaimAlchemy:  func(context.Context, string) (any, error) { return nil, nil },
			OpenOwnRecord: func(context.Context, string, string) (any, error) { return nil, nil },
			Log:           &entryLog{},
		}),
	)

	cases := []struct {
		name      string
		selection Selection
		admit     []string
		reject    []string
	}{
		{
			name:      "bank facility with place log and npc",
			selection: Selection{Destination: "bank"},
			admit:     []string{"bank_deposit", "bank_withdraw", "place_say", "npc_talk"},
			reject:    []string{"alchemy_synthesize", "home_color"},
		},
		{
			name:      "home visitor subject",
			selection: Selection{Destination: "home", Subject: Subject{Kind: "home", ID: "other"}},
			admit:     []string{"home_sleep", "place_say", "npc_talk"},
			reject:    []string{"home_color", "home_letter_send"},
		},
		{
			name:      "home owner subject",
			selection: Selection{Destination: "home", Subject: Subject{Kind: "home", ID: "hero"}},
			admit:     []string{"home_sleep", "home_color", "place_say", "npc_talk"},
			reject:    []string{"bank_deposit"},
		},
		{
			name:      "home_profile visitor does not fall back to owner actions",
			selection: Selection{Destination: "home_profile", Subject: Subject{Kind: "home", ID: "other"}},
			reject:    []string{"home_profile_update", "place_say"},
		},
		{
			name:      "home_profile owner",
			selection: Selection{Destination: "home_profile", Subject: Subject{Kind: "home", ID: "hero"}},
			admit:     []string{"home_profile_update"},
			reject:    []string{"place_say"},
		},
		{
			name:      "town district without npc",
			selection: Selection{Destination: "town1"},
			admit:     []string{"house_build", "store_build", "place_say"},
			reject:    []string{"npc_talk", "store_buy", "store_rename"},
		},
		{
			name:      "store visitor subject",
			selection: Selection{Destination: "town1", Subject: Subject{Kind: "store", ID: "peer"}},
			admit:     []string{"store_buy", "store_trade", "place_say"},
			reject:    []string{"store_rename", "house_build", "npc_talk"},
		},
		{
			name:      "store owner subject",
			selection: Selection{Destination: "town1", Subject: Subject{Kind: "store", ID: "mine"}},
			admit:     []string{"store_rename", "store_list_gold", "place_say"},
			reject:    []string{"store_buy", "house_build", "npc_talk"},
		},
		{
			name:      "item shop facility vs selected subject",
			selection: Selection{Destination: "shop_item", Subject: Subject{Kind: "item", ID: "item-001"}},
			admit:     []string{"shop_purchase", "shop_secretshop", "npc_talk"},
			reject:    []string{"shop_batch_purchase", "shop_synthesize"},
		},
		{
			name:      "accessory shop",
			selection: Selection{Destination: "shop_accessory"},
			admit:     []string{"shop_purchase", "shop_sell", "shop_synthesize", "npc_talk"},
			reject:    []string{"shop_batch_purchase", "shop_secretshop"},
		},
		{
			name:      "quest without npc",
			selection: Selection{Destination: "quest"},
			admit:     []string{"adventure_start", "place_say"},
			reject:    []string{"npc_talk", "party_join"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store.selection = tc.selection
			got, err := svc.Query(ctx, "hero", "owner")
			if err != nil {
				t.Fatalf("Query: %v", err)
			}
			for _, id := range tc.admit {
				if !slices.Contains(got.AvailableActions, id) {
					t.Errorf("Query missing %s in %v", id, got.AvailableActions)
				}
				if _, err := svc.AdmitCommand(ctx, CommandAdmissionRequest{Action: id, Current: got}); err != nil {
					t.Errorf("AdmitCommand(%s) rejected: %v", id, err)
				}
			}
			for _, id := range tc.reject {
				if slices.Contains(got.AvailableActions, id) {
					t.Errorf("Query unexpectedly admitted %s", id)
				}
				if _, err := svc.AdmitCommand(ctx, CommandAdmissionRequest{Action: id, Current: got}); err == nil {
					t.Errorf("AdmitCommand(%s) unexpectedly succeeded", id)
				}
			}
		})
	}
}

func TestDefaultScenesCoversAllLocationBoundGatewayCommands(t *testing.T) {
	p := testSceneProviders()
	p.ShopTypes = []string{"weapon", "armor", "accessory", "item"}
	admitted := []string{}
	for _, d := range DefaultScenes(p) {
		admitted = append(admitted, d.Actions...)
		admitted = append(admitted, d.SubjectActions...)
		admitted = append(admitted, d.OwnedSubjectActions...)
	}
	for _, def := range DefaultCatalog {
		if def.OperationID != "executeCharacterAction" || !def.RequiredGates.Has(GateLocationCheck) || def.ActivityKind != "" || def.Category == "navigation" || def.ID == "home_wake" {
			continue
		}
		if !slices.Contains(admitted, def.ID) {
			t.Errorf("%s is admitted by no DefaultScenes entry", def.ID)
		}
	}
}

func TestWithNavigationPanicsOnInvalidSceneAction(t *testing.T) {
	cases := map[string]SceneDefinition{
		"unknown":     {ID: LocationTown, Actions: []string{"no_such_action"}},
		"non-gated":   {ID: LocationTown, Actions: []string{"rescue_request"}},
		"activity":    {ID: LocationTown, Actions: []string{"party_leave"}},
		"navigation":  {ID: LocationTown, Actions: []string{"scene_enter"}},
		"bad subject": {ID: LocationTown, SubjectActions: []string{"scene_enter"}},
		"bad owned":   {ID: LocationTown, OwnedSubjectActions: []string{"no_such_action"}},
	}
	for name, def := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatalf("expected panic for %s", name)
				}
			}()
			newTestService(nil, nil, nil, WithNavigation(&navigationStore{}, def))
		})
	}
}
