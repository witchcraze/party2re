package main

import (
	"context"
	"errors"
	"slices"

	"github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/blackmarket"
	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/secretshop"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/town"
)

func newPlayerContext(core *coreServices, soc *socServices, econ *econServices, cmbt *cmbtServices, misc *miscServices, options ...func(*playercontext.Service)) *playercontext.Service {
	scenes := []playercontext.SceneDefinition{
		{ID: "town", Pageable: true}, {ID: "alchemy", Parent: "town", Pageable: true},
		{ID: "altar", Parent: "town"}, {ID: "auction", Parent: "town"}, {ID: "bank", Parent: "town"},
		// Reached only through the Oracle shop's ＠やみいちば (goods.cgi).
		{ID: "blackmarket", Parent: "oracle", ParentOnly: true, Pageable: true, CanEnter: playercontext.ByCharacter(blackmarket.CheckEligibility)},
		{ID: "blacksmith", Parent: "town"},
		{ID: "chapel", Parent: "town"},
		{ID: "depot", Parent: "town", Pageable: true},
		{ID: "exile", Parent: "town"},
		{ID: "fleamarket", Parent: "town", Pageable: true},
		{ID: "gemstore", Parent: "town"}, {ID: "wishingwell", Parent: "town"}, {ID: "tavern", Parent: "town"}, {ID: "lottery", Parent: "town"}, {ID: "takarakuji", Parent: "town"}, {ID: "plantation", Parent: "town"}, {ID: "farm", Parent: "town"}, {ID: "oracle", Parent: "town"}, {ID: "contest", Parent: "town"}, {ID: "medal", Parent: "town"}, {ID: "helper", Parent: "town"}, {ID: "job", Parent: "town"}, {ID: "naming_hall", Parent: "town"}, {ID: "eventplaza", Parent: "town"},
		// Reached only by Home reins; the recorded visit, not navigation, admits.
		{ID: "god", Parent: "town", CanEnter: playercontext.ByCharacter(func(c character.Character) bool { return c.GodVisit == character.GodVisitHeaven })},
		{ID: "u_god", Parent: "town", CanEnter: playercontext.ByCharacter(func(c character.Character) bool { return c.GodVisit == character.GodVisitUnderworld })},
		// Reached only through the item shop's ＠ひみつのみせ (item.cgi).
		{ID: "secretshop", Parent: "shop_item", ParentOnly: true, SubjectKind: "item", Pageable: true, CanEnter: playercontext.ByCharacter(secretshop.CheckEligibility),
			SubjectAvailable: func(ctx context.Context, actorID, targetID string) (bool, error) {
				status, err := misc.secretshop.GetShopStatus(ctx, actorID)
				if errors.Is(err, secretshop.ErrAccessDenied) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				return slices.ContainsFunc(status.Items, func(p secretshop.Item) bool { return p.ID == targetID }), nil
			}},
		// Every character has a Home (defaults without a row), so the owner alone decides availability.
		{ID: "home", Parent: "town", SubjectKind: "home", SubjectAvailable: func(ctx context.Context, _, target string) (bool, error) {
			_, err := core.charRepo.FindByID(ctx, target)
			if errors.Is(err, character.ErrNotFound) {
				return false, nil
			}
			return err == nil, err
		}, SubjectOwned: func(_ context.Context, actorID, target string) (bool, error) { return actorID == target, nil }},
		{ID: "join_guild", Parent: "town", SubjectKind: "guild", Pageable: true, SubjectAvailable: func(ctx context.Context, _, target string) (bool, error) {
			_, err := soc.guild.Get(ctx, target)
			if errors.Is(err, guild.ErrGuildNotFound) {
				return false, nil
			}
			return err == nil, err
		}},
		// ＠ぎるど: only an active member enters its own guild's room (system.cgi set_action).
		{ID: "guild", Parent: "town", CanEnter: func(ctx context.Context, c character.Character) (bool, error) {
			_, _, err := soc.guild.GetByCharacter(ctx, c.ID)
			if errors.Is(err, guild.ErrCharacterNotInGuild) {
				return false, nil
			}
			return err == nil, err
		}},
		{ID: "home_inbox", Parent: "home", OwnedParentOnly: true, Pageable: true, CursorPageable: true},
		{ID: "home_outbox", Parent: "home", OwnedParentOnly: true, Pageable: true, CursorPageable: true},
		{ID: "home_notices", Parent: "home", OwnedParentOnly: true, Pageable: true, CursorPageable: true},
		{ID: "home_collection", Parent: "home", InheritsSubject: true},
		{ID: "home_monster_book", Parent: "home", InheritsSubject: true},
		{ID: "home_job_master", Parent: "home", InheritsSubject: true},
		{ID: "home_profile", Parent: "home", InheritsSubject: true},
		{ID: "home_adventure_record", Parent: "home", InheritsSubject: true},
		{ID: "home_custom_skill", Parent: "home", OwnedParentOnly: true},
		{ID: "home_image", Parent: "home", OwnedParentOnly: true, CanEnter: func(ctx context.Context, c character.Character) (bool, error) {
			unlocks, err := core.charService.ImageUnlocks(ctx, c.ID)
			return unlocks.Image, err
		}},
		{ID: "quest", Parent: "town", SubjectKind: "party", Pageable: true, SubjectAvailable: func(ctx context.Context, _, target string) (bool, error) {
			_, err := cmbt.party.GetParty(ctx, target)
			if errors.Is(err, party.ErrNotFound) {
				return false, nil
			}
			return err == nil, err
		}},
		// ＠けんがく: run_spectate confines the actor to a room it may watch.
		{ID: "spectate", Parent: "quest", SubjectKind: "room", Confined: true, ObserveSubject: http.ObserveSpectatedRoom(cmbt.spectatedRooms())},
		// The exit result's [> Replay window (_battle.cgi:1269-1277).
		{ID: "replay", Parent: "quest", Pageable: true},
		{ID: "casino", Parent: "town", SubjectKind: "room", Pageable: true, SubjectAvailable: func(ctx context.Context, _, target string) (bool, error) {
			rooms, err := misc.casino.ListRooms(ctx)
			if err != nil {
				return false, err
			}
			for _, room := range rooms {
				if room.ID == target {
					return true, nil
				}
			}
			return false, nil
		}},
	}
	for _, t := range town.AllTowns() {
		scenes = append(scenes, playercontext.SceneDefinition{
			ID: t.ID, Parent: "town", SubjectKind: "store",
			SubjectAvailable: func(ctx context.Context, _, target string) (bool, error) {
				details, err := econ.store.GetStore(ctx, target)
				if errors.Is(err, store.ErrStoreNotFound) || errors.Is(err, store.ErrStoreExpired) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				return details.Store.TownID == t.ID, nil
			},
			SubjectOwned: func(ctx context.Context, actorID, target string) (bool, error) {
				details, err := econ.store.GetStore(ctx, target)
				if errors.Is(err, store.ErrStoreNotFound) || errors.Is(err, store.ErrStoreExpired) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				return details.Store.CharacterID == actorID, nil
			},
		})
	}
	for _, kind := range []shop.ShopType{shop.ShopTypeWeapon, shop.ShopTypeArmor, shop.ShopTypeItem, shop.ShopTypeAccessory} {
		scenes = append(scenes, playercontext.SceneDefinition{
			ID: "shop_" + string(kind), Parent: "town", SubjectKind: "item", Pageable: true,
			SubjectAvailable: func(ctx context.Context, actorID, targetID string) (bool, error) {
				catalog, err := econ.shop.GetCatalog(ctx, kind, actorID)
				if err != nil {
					return false, err
				}
				for _, item := range catalog.Items {
					if item.ID == targetID {
						return true, nil
					}
				}
				return false, nil
			},
		})
	}
	readers := newContextActivityReaders(cmbt, misc)
	return playercontext.NewService(core.charRepo, soc.schedRepo, contextSleepReader{TimerReader: soc.timer, home: soc.home}, append([]func(*playercontext.Service){playercontext.WithNavigation(core.navigation, scenes...), playercontext.WithGodVisitForfeit(misc.god.ForfeitVisit), playercontext.WithRunObserver(readers.observeRun), playercontext.WithActivities(readers.readOther), playercontext.WithPublicActivities(readers.publicActivity)}, options...)...)
}
