package playercontext

import (
	"context"

	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/runhost"
)

// SceneProviders supplies read-only feature checks and catalog IDs for the
// scene graph. All callbacks must be read-only and propagate read errors.
type SceneProviders struct {
	BlackMarketEligible   func(character.Character) bool
	GodHeavenEligible     func(character.Character) bool
	GodUnderworldEligible func(character.Character) bool
	SecretShopEligible    func(character.Character) bool
	SecretShopAvailable   func(ctx context.Context, actorID, itemID string) (bool, error)
	HomeAvailable         func(ctx context.Context, actorID, ownerID string) (bool, error)
	HomeOwned             func(ctx context.Context, actorID, ownerID string) (bool, error)
	HomeImageCanEnter     func(ctx context.Context, c character.Character) (bool, error)
	GuildAvailable        func(ctx context.Context, actorID, guildID string) (bool, error)
	GuildCanEnter         func(ctx context.Context, c character.Character) (bool, error)
	PartyAvailable        func(ctx context.Context, actorID, partyID string) (bool, error)
	SpectateRooms         runhost.Spectating
	CasinoAvailable       func(ctx context.Context, actorID, roomID string) (bool, error)
	TownIDs               []string
	StoreAvailable        func(ctx context.Context, townID, storeID string) (bool, error)
	StoreOwned            func(ctx context.Context, actorID, storeID string) (bool, error)
	ShopTypes             []string
	ShopAvailable         func(ctx context.Context, shopType, actorID, itemID string) (bool, error)
}

// DefaultScenes builds the closed navigation scene graph from feature checks
// and supplied town and shop catalogs.
func DefaultScenes(p SceneProviders) []SceneDefinition {
	if p.BlackMarketEligible == nil || p.GodHeavenEligible == nil || p.GodUnderworldEligible == nil ||
		p.SecretShopEligible == nil || p.SecretShopAvailable == nil ||
		p.HomeAvailable == nil || p.HomeOwned == nil || p.HomeImageCanEnter == nil ||
		p.GuildAvailable == nil || p.GuildCanEnter == nil ||
		p.PartyAvailable == nil || p.SpectateRooms == nil || p.CasinoAvailable == nil {
		panic("playercontext: missing required scene provider")
	}
	if len(p.TownIDs) > 0 && (p.StoreAvailable == nil || p.StoreOwned == nil) {
		panic("playercontext: missing required store scene provider")
	}
	if len(p.ShopTypes) > 0 && p.ShopAvailable == nil {
		panic("playercontext: missing required shop scene provider")
	}

	scenes := []SceneDefinition{
		{ID: LocationTown, Pageable: true},
		{ID: "alchemy", Parent: LocationTown, Pageable: true},
		{ID: "altar", Parent: LocationTown},
		{ID: "auction", Parent: LocationTown},
		{ID: "bank", Parent: LocationTown},
		// Reached only through the Oracle shop's ＠やみいちば (goods.cgi).
		{ID: "blackmarket", Parent: "oracle", ParentOnly: true, Pageable: true, HideLocation: true, CanEnter: ByCharacter(p.BlackMarketEligible)},
		{ID: "blacksmith", Parent: LocationTown},
		{ID: "chapel", Parent: LocationTown},
		{ID: "depot", Parent: LocationTown, Pageable: true},
		{ID: "exile", Parent: LocationTown},
		{ID: "fleamarket", Parent: LocationTown, Pageable: true},
		{ID: "gemstore", Parent: LocationTown},
		{ID: "wishingwell", Parent: LocationTown},
		{ID: "tavern", Parent: LocationTown},
		{ID: "lottery", Parent: LocationTown},
		{ID: "takarakuji", Parent: LocationTown},
		{ID: "plantation", Parent: LocationTown},
		{ID: "farm", Parent: LocationTown},
		{ID: "oracle", Parent: LocationTown},
		{ID: "contest", Parent: LocationTown},
		{ID: "medal", Parent: LocationTown},
		{ID: "helper", Parent: LocationTown},
		{ID: "job", Parent: LocationTown},
		{ID: "naming_hall", Parent: LocationTown},
		{ID: "eventplaza", Parent: LocationTown},
		// Reached only by Home reins; the recorded visit, not navigation, admits.
		{ID: "god", Parent: LocationTown, HideLocation: true, CanEnter: ByCharacter(p.GodHeavenEligible)},
		{ID: "u_god", Parent: LocationTown, HideLocation: true, CanEnter: ByCharacter(p.GodUnderworldEligible)},
		// Reached only through the item shop's ＠ひみつのみせ (item.cgi).
		{ID: "secretshop", Parent: "shop_item", ParentOnly: true, SubjectKind: "item", Pageable: true, HideLocation: true, CanEnter: ByCharacter(p.SecretShopEligible), SubjectAvailable: p.SecretShopAvailable},
		{ID: "home", Parent: LocationTown, SubjectKind: "home", SubjectAvailable: p.HomeAvailable, SubjectOwned: p.HomeOwned},
		{ID: "join_guild", Parent: LocationTown, SubjectKind: "guild", Pageable: true, SubjectAvailable: p.GuildAvailable},
		// ＠ぎるど: only an active member enters its own guild's room (system.cgi set_action).
		{ID: "guild", Parent: LocationTown, HideLocation: true, CanEnter: p.GuildCanEnter},
		{ID: "home_inbox", Parent: "home", OwnedParentOnly: true, Pageable: true, CursorPageable: true},
		{ID: "home_outbox", Parent: "home", OwnedParentOnly: true, Pageable: true, CursorPageable: true},
		{ID: "home_notices", Parent: "home", OwnedParentOnly: true, Pageable: true, CursorPageable: true},
		{ID: "home_collection", Parent: "home", InheritsSubject: true},
		{ID: "home_monster_book", Parent: "home", InheritsSubject: true},
		{ID: "home_job_master", Parent: "home", InheritsSubject: true},
		{ID: "home_profile", Parent: "home", InheritsSubject: true},
		{ID: "home_adventure_record", Parent: "home", InheritsSubject: true},
		{ID: "home_custom_skill", Parent: "home", OwnedParentOnly: true},
		{ID: "home_image", Parent: "home", OwnedParentOnly: true, CanEnter: p.HomeImageCanEnter},
		{ID: "quest", Parent: LocationTown, SubjectKind: "party", Pageable: true, SubjectAvailable: p.PartyAvailable},
		// ＠けんがく: run_spectate confines the actor to a room it may watch.
		{ID: "spectate", Parent: "quest", SubjectKind: "room", Confined: true, ObserveSubject: ObserveSpectatedRoom(p.SpectateRooms), AdmitSubject: p.SpectateRooms.AdmitSpectator},
		// The exit result's [> Replay window (_battle.cgi:1269-1277).
		{ID: "replay", Parent: "quest", Pageable: true},
		{ID: "casino", Parent: LocationTown, SubjectKind: "room", Pageable: true, SubjectAvailable: p.CasinoAvailable},
	}

	for _, townID := range p.TownIDs {
		scenes = append(scenes, SceneDefinition{
			ID: townID, Parent: LocationTown, SubjectKind: "store", HideLocation: true,
			SubjectAvailable: func(ctx context.Context, _, targetID string) (bool, error) {
				return p.StoreAvailable(ctx, townID, targetID)
			},
			SubjectOwned: p.StoreOwned,
		})
	}
	for _, shopType := range p.ShopTypes {
		scenes = append(scenes, SceneDefinition{
			ID: "shop_" + shopType, Parent: LocationTown, SubjectKind: "item", Pageable: true,
			SubjectAvailable: func(ctx context.Context, actorID, itemID string) (bool, error) {
				return p.ShopAvailable(ctx, shopType, actorID, itemID)
			},
		})
	}
	return scenes
}
