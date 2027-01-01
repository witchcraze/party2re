package playercontext

import (
	"context"
	"slices"
	"strings"

	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/town"
)

var (
	placeLogActions         = []string{"place_say", "place_whisper", "place_screenshot"}
	npcActions              = []string{"npc_talk", "npc_inspect"}
	placeNPCActions         = slices.Concat(placeLogActions, npcActions)
	homeOwnerActions        = []string{"home_sleep", "home_color", "home_item_use", "home_phrase_teach", "home_phrase_forget", "home_notice_ack", "home_letter_send", "home_theme", "home_token_issue"}
	guildAssociationActions = []string{"guild_create", "guild_mark", "guild_wallpaper", "guild_leave", "guild_disband"}
	townDistrictActions     = []string{"house_build", "store_build"}
	storeVisitorActions     = []string{"store_buy", "store_trade"}
	storeOwnerActions       = []string{"store_list_gold", "store_list_barter", "store_withdraw", "store_rename", "store_wallpaper", "store_interior_add", "store_interior_rename", "store_interior_clean"}
)

// withSharedActions appends shared scene commands while preserving nil vs non-nil empty slices.
func withSharedActions(commands, shared []string) []string {
	if commands == nil {
		return nil
	}
	return append(slices.Clone(commands), shared...)
}

func shopSceneActions(shopType string) (actions, subjectActions []string) {
	commands := []string{"shop_purchase", "shop_batch_purchase", "shop_sell"}
	if shopType == "item" {
		commands = append(commands, "shop_secretshop")
	}
	if shopType == "accessory" {
		commands = []string{"shop_purchase", "shop_sell", "shop_synthesize"}
	}
	// A batch is chosen from the list, which a selected product replaces.
	selected := slices.DeleteFunc(slices.Clone(commands), func(id string) bool { return id == "shop_batch_purchase" })
	return withSharedActions(commands, placeNPCActions), withSharedActions(selected, placeNPCActions)
}

// DefaultSceneActions returns the canonical admitted facility, subject, and
// owned-subject commands for sceneID, including shared place-log and NPC commands.
func DefaultSceneActions(sceneID string) (actions, subjectActions, ownedSubjectActions []string) {
	switch sceneID {
	case LocationTown:
		return withSharedActions([]string{"park_divinate"}, placeNPCActions), nil, nil
	case "alchemy":
		return withSharedActions([]string{"alchemy_synthesize", "alchemy_recipes"}, placeNPCActions), nil, nil
	case "altar":
		return withSharedActions([]string{"altar_pray", "altar_wish"}, placeNPCActions), nil, nil
	case "auction":
		return withSharedActions([]string{"depot_send_item", "depot_send_money"}, placeNPCActions), nil, nil
	case "bank":
		return withSharedActions([]string{"bank_deposit", "bank_withdraw"}, placeNPCActions), nil, nil
	case "blackmarket":
		return withSharedActions([]string{"blackmarket_sacrifice", "blackmarket_trade"}, placeNPCActions), nil, nil
	case "blacksmith":
		return withSharedActions([]string{"blacksmith_seal", "blacksmith_name", "blacksmith_deposit", "blacksmith_withdraw"}, placeNPCActions), nil, nil
	case "chapel":
		return withSharedActions([]string{"chapel_pray"}, placeNPCActions), nil, nil
	case "depot":
		return withSharedActions([]string{"depot_deposit", "depot_send_item", "depot_send_money", "depot_withdraw", "depot_expand", "depot_sell", "depot_sell_batch", "depot_sort"}, placeNPCActions), nil, nil
	case "exile":
		return withSharedActions([]string{"exile_petition", "exile_approve", "exile_oppose"}, placeNPCActions), nil, nil
	case "fleamarket":
		return withSharedActions([]string{"fleamarket_list", "fleamarket_purchase", "fleamarket_cancel"}, placeNPCActions), nil, nil
	case "gemstore":
		return withSharedActions([]string{"gemstore_buy", "gemstore_sell", "gemstore_send", "gemstore_synthesize", "gemstore_appraise", "gemstore_sort"}, placeNPCActions), nil, nil
	case "wishingwell":
		return withSharedActions([]string{"wishingwell_exchange"}, placeNPCActions), nil, nil
	case "tavern":
		return withSharedActions([]string{"tavern_order", "tavern_delivery_reserve", "tavern_delivery_cancel"}, placeNPCActions), nil, nil
	case "lottery":
		return withSharedActions([]string{"lottery_raffle"}, placeNPCActions), nil, nil
	case "takarakuji":
		return withSharedActions([]string{"takarakuji_buy"}, placeNPCActions), nil, nil
	case "plantation":
		return withSharedActions([]string{"plantation_sow", "plantation_fertilize", "plantation_harvest"}, placeNPCActions), nil, nil
	case "farm":
		return withSharedActions([]string{"farm_bring_home", "farm_rename", "farm_deposit", "farm_send", "farm_release"}, placeNPCActions), nil, nil
	case "oracle":
		return withSharedActions([]string{"oracle_buy", "oracle_wallpaper", "oracle_blackmarket"}, placeNPCActions), nil, nil
	case "contest":
		return withSharedActions([]string{"contest_enter", "contest_vote", "contest_photo_delete"}, placeNPCActions), nil, nil
	case "medal":
		return withSharedActions([]string{"medal_claim"}, placeNPCActions), nil, nil
	case "helper":
		return withSharedActions([]string{"helper_complete"}, placeNPCActions), nil, nil
	case "job":
		return withSharedActions([]string{"job_change", "job_recall", "job_restore", "job_future_recall"}, placeNPCActions), nil, nil
	case "naming_hall":
		return withSharedActions([]string{"name_change", "password_change", "gender_change"}, placeNPCActions), nil, nil
	case "eventplaza":
		return withSharedActions([]string{"eventplaza_buy"}, placeNPCActions), nil, nil
	case "god", "u_god":
		return withSharedActions([]string{"god_wish"}, placeNPCActions), nil, nil
	case "secretshop":
		return withSharedActions([]string{"secretshop_purchase", "secretshop_puffpuff"}, placeNPCActions), nil, nil
	case "home":
		return withSharedActions(homeOwnerActions, placeNPCActions),
			withSharedActions([]string{"home_sleep"}, placeNPCActions),
			withSharedActions(homeOwnerActions, placeNPCActions)
	case "join_guild":
		return withSharedActions(guildAssociationActions, placeNPCActions),
			withSharedActions(append(slices.Clone(guildAssociationActions), "guild_apply"), placeNPCActions),
			nil
	case "guild":
		return withSharedActions([]string{"guild_callout", "guild_color", "guild_message", "guild_assign"}, placeNPCActions), nil, nil
	case "home_inbox":
		return []string{"home_letter_read", "home_letter_delete"}, nil, nil
	case "home_outbox":
		return []string{"home_letter_delete"}, nil, nil
	case "home_notices":
		return []string{"home_notice_ack"}, nil, nil
	case "home_profile":
		return []string{"home_profile_update"}, []string{}, []string{"home_profile_update"}
	case "home_custom_skill":
		return []string{"custom_skill_set"}, nil, nil
	case "home_image":
		return []string{"home_image_update"}, nil, nil
	case "quest":
		return withSharedActions([]string{"adventure_start", "party_create", "challenge_create", "challenge_start", "dungeon_create", "dungeon_start", "pvp_create", "gvg_create", "pvp_join", "gvg_join", "run_spectate", "sealing_join"}, placeLogActions),
			withSharedActions([]string{"party_join"}, placeLogActions),
			nil
	case "spectate":
		return slices.Clone(placeLogActions), nil, nil
	case "casino":
		return withSharedActions([]string{"casino_slot", "casino_exchange", "casino_prize_exchange", "casino_room_create"}, placeNPCActions),
			withSharedActions([]string{"casino_room_join", "casino_room_spectate"}, placeNPCActions),
			nil
	default:
		if shopType, ok := strings.CutPrefix(sceneID, "shop_"); ok {
			a, s := shopSceneActions(shopType)
			return a, s, nil
		}
		if _, ok := town.GetTown(sceneID); ok {
			return withSharedActions(townDistrictActions, placeLogActions),
				withSharedActions(storeVisitorActions, placeLogActions),
				withSharedActions(storeOwnerActions, placeLogActions)
		}
		return nil, nil, nil
	}
}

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
// and supplied town and shop catalogs, including each scene's admitted commands.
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
	for i := range scenes {
		scenes[i].Actions, scenes[i].SubjectActions, scenes[i].OwnedSubjectActions = DefaultSceneActions(scenes[i].ID)
	}

	for _, townID := range p.TownIDs {
		scenes = append(scenes, SceneDefinition{
			ID: townID, Parent: LocationTown, SubjectKind: "store", HideLocation: true,
			SubjectAvailable: func(ctx context.Context, _, targetID string) (bool, error) {
				return p.StoreAvailable(ctx, townID, targetID)
			},
			SubjectOwned:        p.StoreOwned,
			Actions:             withSharedActions(townDistrictActions, placeLogActions),
			SubjectActions:      withSharedActions(storeVisitorActions, placeLogActions),
			OwnedSubjectActions: withSharedActions(storeOwnerActions, placeLogActions),
		})
	}
	for _, shopType := range p.ShopTypes {
		actions, subjectActions := shopSceneActions(shopType)
		scenes = append(scenes, SceneDefinition{
			ID: "shop_" + shopType, Parent: LocationTown, SubjectKind: "item", Pageable: true,
			SubjectAvailable: func(ctx context.Context, actorID, itemID string) (bool, error) {
				return p.ShopAvailable(ctx, shopType, actorID, itemID)
			},
			Actions:        actions,
			SubjectActions: subjectActions,
		})
	}
	return scenes
}
