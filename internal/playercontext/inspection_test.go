package playercontext

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/core/character"
)

func TestInspectLocation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		selection Selection
		activity  PublicActivityKind
		godVisit  string
		want      PublicLocation
	}{
		{"absent selection", Selection{}, PublicActivityNone, "", PublicLocation{Kind: "scene", SceneID: "town"}},
		{"facility", Selection{Destination: "bank"}, PublicActivityNone, "", PublicLocation{Kind: "scene", SceneID: "bank"}},
		{"casino lounge", Selection{Destination: "casino"}, PublicActivityNone, "", PublicLocation{Kind: "scene", SceneID: "casino"}},
		{"casino game room hides whereabouts", Selection{Destination: "casino"}, PublicActivityHidden, "", PublicLocation{}},
		{"product is private", Selection{Destination: "shop", Subject: Subject{Kind: "item", ID: "secret-item"}}, PublicActivityNone, "", PublicLocation{Kind: "scene", SceneID: "shop"}},
		{"quest before facility", Selection{Destination: "bank"}, PublicActivityQuest, "", PublicLocation{Kind: "quest"}},
		{"spectate reports quest", Selection{Destination: "spectate", Subject: Subject{Kind: "room", ID: "r1"}}, PublicActivityNone, "", PublicLocation{Kind: "quest"}},
		{"hidden scene omits whereabouts", Selection{Destination: "secretshop"}, PublicActivityNone, "", PublicLocation{}},
		{"own home", Selection{Destination: "home"}, PublicActivityNone, "", PublicLocation{Kind: "home", HomeOwnerCharacterID: "peer", HomeOwnerName: "相手"}},
		{"own home during god visit omits whereabouts", Selection{Destination: "home"}, PublicActivityNone, character.GodVisitHeaven, PublicLocation{}},
		{"visited home", Selection{Destination: "home", Subject: Subject{Kind: "home", ID: "host"}}, PublicActivityNone, "", PublicLocation{Kind: "home", HomeOwnerCharacterID: "host", HomeOwnerName: "家主"}},
		{"inbox", Selection{Destination: "home_inbox"}, PublicActivityNone, "", PublicLocation{Kind: "home", HomeOwnerCharacterID: "peer", HomeOwnerName: "相手"}},
		{"outbox", Selection{Destination: "home_outbox"}, PublicActivityNone, "", PublicLocation{Kind: "home", HomeOwnerCharacterID: "peer", HomeOwnerName: "相手"}},
		{"replay window", Selection{Destination: "replay"}, PublicActivityNone, "", PublicLocation{Kind: "scene", SceneID: "bank"}},
		{"visited home record", Selection{Destination: "home_collection", Subject: Subject{Kind: "home", ID: "host"}}, PublicActivityNone, "", PublicLocation{Kind: "home", HomeOwnerCharacterID: "host", HomeOwnerName: "家主"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			owner := character.Character{ID: "peer", PlayerID: "another-owner", Name: "相手", GodVisit: tc.godVisit}
			if tc.selection.Subject.Kind == "home" {
				owner.ID, owner.Name, owner.GodVisit = "host", "家主", ""
			}
			chars := &queryReaders{character: owner, ctx: ctx}
			nav := &navigationStore{selection: tc.selection}
			s := NewService(chars, nil, nil, WithNavigation(nav,
				SceneDefinition{ID: "town"},
				SceneDefinition{ID: "bank", Parent: "town"},
				SceneDefinition{ID: "casino", Parent: "town"},
				SceneDefinition{ID: "spectate", Parent: "town", SubjectKind: "room", Confined: true,
					AdmitSubject: func(context.Context, string, string) error {
						t.Fatal("public inspection admitted spectated room")
						return nil
					},
					SubjectAvailable: func(context.Context, string, string) (bool, error) {
						t.Fatal("public inspection validated spectated room")
						return false, nil
					}},
				SceneDefinition{ID: "secretshop", Parent: "town", HideLocation: true},
				SceneDefinition{ID: "replay", Parent: "bank", Pageable: true},
				SceneDefinition{ID: "home", Parent: "town", SubjectKind: "home", SubjectAvailable: func(context.Context, string, string) (bool, error) {
					t.Fatal("public inspection validated home admission")
					return false, nil
				}}, SceneDefinition{ID: "home_inbox", Parent: "home"}, SceneDefinition{ID: "home_outbox", Parent: "home"},
				SceneDefinition{ID: "home_collection", Parent: "home", InheritsSubject: true},
				SceneDefinition{ID: "shop", Parent: "town", SubjectKind: "item", SubjectAvailable: func(context.Context, string, string) (bool, error) {
					t.Fatal("public inspection read selected product")
					return false, nil
				}}), WithPublicActivities(func(_ context.Context, id string) (PublicActivityKind, error) {
				if id != "peer" {
					t.Fatal("wrong activity target")
				}
				return tc.activity, nil
			}))
			got, err := s.InspectLocation(ctx, "peer")
			if err != nil || got != tc.want || nav.writes != 0 || nav.selection != tc.selection {
				t.Fatalf("got=%+v err=%v writes=%d", got, err, nav.writes)
			}
			if tc.activity != PublicActivityNone && nav.reads != 0 {
				t.Fatal("activity consulted selection")
			}
			if tc.want.Kind != "home" && tc.godVisit == "" && len(chars.calls) != 0 {
				t.Fatal("public inspection queried owned character context")
			}
		})
	}
}

func TestInspectLocationDeletedVisitedHomeOwner(t *testing.T) {
	ctx := context.Background()
	for _, dest := range []string{"home", "home_collection"} {
		t.Run(dest, func(t *testing.T) {
			chars := &queryReaders{character: character.Character{ID: "deleted-host"}, ctx: ctx, errAt: "character", err: character.ErrNotFound}
			nav := &navigationStore{selection: Selection{Destination: dest, Subject: Subject{Kind: "home", ID: "deleted-host"}}}
			s := NewService(chars, nil, nil, WithNavigation(nav,
				SceneDefinition{ID: "town"},
				SceneDefinition{ID: "home", Parent: "town", SubjectKind: "home", SubjectAvailable: func(context.Context, string, string) (bool, error) {
					t.Fatal("public inspection validated home admission")
					return false, nil
				}},
				SceneDefinition{ID: "home_collection", Parent: "home", InheritsSubject: true},
			), WithPublicActivities(func(context.Context, string) (PublicActivityKind, error) {
				return PublicActivityNone, nil
			}))
			got, err := s.InspectLocation(ctx, "peer")
			if err != nil || got != (PublicLocation{}) || nav.writes != 0 {
				t.Fatalf("got=%+v err=%v writes=%d", got, err, nav.writes)
			}
		})
	}
}

func TestInspectLocationDefaultScenesVisibility(t *testing.T) {
	noopBool := func(context.Context, string, string) (bool, error) { return false, nil }
	noopChar := func(character.Character) bool { return false }
	noopCharErr := func(context.Context, character.Character) (bool, error) { return false, nil }
	scenes := DefaultScenes(SceneProviders{
		BlackMarketEligible:   noopChar,
		GodHeavenEligible:     noopChar,
		GodUnderworldEligible: noopChar,
		SecretShopEligible:    noopChar,
		SecretShopAvailable:   noopBool,
		HomeAvailable:         noopBool,
		HomeOwned:             noopBool,
		HomeImageCanEnter:     noopCharErr,
		GuildAvailable:        noopBool,
		GuildCanEnter:         noopCharErr,
		PartyAvailable:        noopBool,
		SpectateRooms:         stubSpectateRooms{},
		CasinoAvailable:       noopBool,
		TownIDs:               []string{"town1", "town2", "town3", "town4"},
		StoreAvailable:        noopBool,
		StoreOwned:            noopBool,
		ShopTypes:             []string{"weapon", "armor", "item", "accessory"},
		ShopAvailable:         func(context.Context, string, string, string) (bool, error) { return false, nil },
	})
	hidden := map[string]bool{
		"secretshop": true, "blackmarket": true, "god": true, "u_god": true, "guild": true,
		"town1": true, "town2": true, "town3": true, "town4": true,
	}
	for _, scene := range scenes {
		if want := hidden[scene.ID]; scene.HideLocation != want {
			t.Errorf("scene %q: HideLocation=%v, want %v", scene.ID, scene.HideLocation, want)
		}
	}
}

func TestInspectLocationRequiresPublicActivities(t *testing.T) {
	s, _, chars, _ := navigationFixture(t)
	got, err := s.InspectLocation(chars.ctx, "hero")
	if err == nil || got != (PublicLocation{}) {
		t.Fatalf("expected error without WithPublicActivities, got=%+v err=%v", got, err)
	}
}

func TestInspectLocationFailsRequiredReads(t *testing.T) {
	want := errors.New("source unavailable")
	for _, stage := range []string{"activity", "navigation", "owner", "own home missing", "unknown scene", "invalid subject"} {
		t.Run(stage, func(t *testing.T) {
			s, nav, chars, _ := navigationFixture(t)
			s.publicActivities = func(context.Context, string) (PublicActivityKind, error) {
				if stage == "activity" {
					return PublicActivityNone, want
				}
				return PublicActivityNone, nil
			}
			s.scenes["home"] = SceneDefinition{ID: "home", Parent: "town"}
			switch stage {
			case "navigation":
				nav.loadErr = want
			case "owner":
				nav.selection = Selection{Destination: "home"}
				chars.errAt, chars.err = "character", want
			case "own home missing":
				nav.selection = Selection{Destination: "home"}
				chars.errAt, chars.err = "character", character.ErrNotFound
			case "unknown scene":
				nav.selection = Selection{Destination: "removed"}
			case "invalid subject":
				nav.selection = Selection{Destination: "home", Subject: Subject{Kind: "item", ID: "private"}}
			}
			got, err := s.InspectLocation(chars.ctx, "hero")
			wantErr := want
			switch stage {
			case "own home missing":
				wantErr = character.ErrNotFound
			case "unknown scene", "invalid subject":
				wantErr = ErrInvalidSelection
			}
			if !errors.Is(err, wantErr) || !reflect.DeepEqual(got, PublicLocation{}) || nav.writes != 0 {
				t.Fatalf("got=%+v err=%v", got, err)
			}
		})
	}
}
