package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/altar"
	"github.com/witchcraze/party2re/internal/blackmarket"
	"github.com/witchcraze/party2re/internal/blacksmith"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/challenge"
	"github.com/witchcraze/party2re/internal/chapel"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/eventplaza"
	"github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/plantation"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/secretshop"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/tavern"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/town"
	"github.com/witchcraze/party2re/internal/validation"
	"github.com/witchcraze/party2re/internal/wallpaper"
)

type offeredValueRow struct {
	name    string
	command string
	input   string
	// observe returns the raw JSON object produced by GET /api/v1/characters/{id}/context for the scene.
	observe func(t *testing.T) map[string]any
	// accept validates one value extracted from the scene's declared x-source list
	// against the owning domain's acceptance rule.
	accept func(v any) error
	// except identifies values that are intentionally offered even though accept
	// rejects them (#4108). Every matching value must be rejected by accept, and
	// at least one matching value must be observed when except is non-nil.
	except func(v any) bool
}

func (r offeredValueRow) key() string { return r.command + "." + r.input }

// offeredValueExceptions lists OpenAPI list-backed command inputs whose choices are
// runtime entity, inventory, room, or combat IDs rather than static/catalog value domains.
// Any new list-backed x-source input in docs/api/base.json must be added either to
// offeredValueRows or here with a reason.
var offeredValueExceptions = map[string]string{
	// Live inventory, depot, gem box, monster box, and photo instance IDs.
	"home_item_use.instance_id":              "owned inventory instance ID",
	"home_phrase_forget.phrase_id":           "character-owned phrase ID",
	"home_notice_ack.notice_ids":             "character-owned notice IDs",
	"home_letter_read.letter_id":             "character-owned letter ID",
	"home_letter_delete.letter_id":           "character-owned letter ID",
	"custom_skill_set.gem1":                  "character-owned gem definition ID from gem box",
	"custom_skill_set.gem2":                  "character-owned gem definition ID from gem box",
	"custom_skill_set.gem3":                  "character-owned gem definition ID from gem box",
	"depot_send_item.item_id":                "held equipment instance ID",
	"depot_deposit.item_id":                  "held equipment instance ID",
	"depot_withdraw.item_id":                 "stored depot item instance ID",
	"depot_sell.item_id":                     "stored depot item instance ID",
	"depot_sell_batch.item_ids":              "stored depot item instance IDs",
	"blacksmith_withdraw.slot":               "active blacksmith deposit slot index",
	"blackmarket_sacrifice.item_instance_id": "depot item instance ID eligible for sacrifice",
	"fleamarket_list.item_id":                "depot item instance ID",
	"fleamarket_purchase.listing_id":         "active flea market listing ID",
	"fleamarket_cancel.listing_id":           "owned flea market listing ID",
	"store_list_gold.item_id":                "depot item instance ID",
	"store_list_barter.item_id":              "depot item instance ID",
	"store_withdraw.sale_id":                 "active store sale ID",
	"store_buy.sale_id":                      "active store gold sale ID",
	"store_trade.sale_id":                    "active store barter sale ID",
	"store_interior_rename.interior_id":      "owned store interior instance ID",
	"gemstore_sell.item_id":                  "gem box item instance ID",
	"gemstore_send.item_id":                  "gem box item instance ID",
	"gemstore_appraise.item_id":              "depot orb item instance ID",
	"shop_sell.item_instance_id":             "held item instance ID",
	"farm_bring_home.instance_id":            "monster box instance ID",
	"farm_rename.instance_id":                "monster box instance ID",
	"farm_deposit.instance_id":               "home monster instance ID",
	"farm_send.instance_id":                  "monster box instance ID",
	"farm_release.instance_id":               "monster box instance ID",
	"contest_enter.photo_id":                 "character-owned photo ID",
	"contest_vote.entry_id":                  "active contest entry ID",
	"contest_photo_delete.photo_id":          "character-owned photo ID",
	"job_future_recall.memory_id":            "character-owned future memory ID",
	"helper_complete.quest_id":               "active helper quest ID",
	"guild_assign.member_id":                 "guild member character ID",
	"exile_approve.target_name":              "active exile petition target name",
	"exile_oppose.target_name":               "active exile petition target name",

	// Live rooms, runs, navigation subjects, and dynamic combat/casino controls.
	"scene_select.target_id":               "live selectable subject ID (stores, guilds, items)",
	"sealing_join.run_id":                  "live sealing run ID",
	"run_spectate.room_id":                 "live spectatable room or run ID",
	"party_join.party_id":                  "live waiting party ID",
	"casino_room_join.room_id":             "live casino room ID",
	"casino_room_spectate.room_id":         "live casino room ID",
	"pvp_join.room_id":                     "live PvP arena room ID",
	"gvg_join.room_id":                     "live GvG battle room ID",
	"party_kick.target_character_id":       "active party member character ID",
	"pvp_kick.target_character_id":         "active PvP room member character ID",
	"gvg_kick.target_character_id":         "active GvG room member character ID",
	"casino_room_kick.target_character_id": "active casino room member character ID",
	"casino_room_action.action":            "live casino game turn action projected by casino service",
	"run_operation.operation":              "live combat run operation projected by runhost",
	"run_operation.target_id":              "live combat actor, box, or stored tool ID",
	"run_operation.input":                  "live combat operation sub-input projected by runhost",
	"run_operation.second_operation":       "live combat second operation projected by runhost",
	"run_operation.second_target_id":       "live combat second target actor or box ID",
	"run_operation.follow_up_operation":    "live combat follow-up operation projected by runhost",
	"run_operation.follow_up_target_id":    "live combat follow-up target actor or box ID",
	"run_chest.box_id":                     "live combat treasure box ID",

	// Character- or realm-dependent service catalogs whose scene builders pass through
	// service DTOs without HTTP-side value transformation (covered by their service tests).
	"alchemy_synthesize.recipe_id":                 "character compendium entries come directly from alchemy.Service",
	"god_wish.wish_id":                             "realm- and character-specific wishes come directly from god.Service.GetWishes",
	"medal_claim.item_id":                          "medal rewards come directly from medal.Service.GetRewards",
	"job_change.job_id":                            "character-eligible jobs come directly from job.Service.TempleStatus",
	"job_recall.job_id":                            "character-recallable jobs come directly from job.Service.TempleStatus",
	"job_recall.old_job_id":                        "character-recallable jobs come directly from job.Service.TempleStatus",
	"shop_purchase.item_definition_id":             "town- and helper-filtered shop items come directly from shop.Service.GetCatalog",
	"shop_batch_purchase.items.item_definition_id": "town- and helper-filtered shop batch items come directly from shop.Service.GetCatalog",
}

func TestOfferedValuesAcceptedByCommandRules(t *testing.T) {
	sources := listBackedInputs()
	rows := buildOfferedValueRows(t)

	if err := checkOfferedValueCoverage(sources, rows, offeredValueExceptions); err != nil {
		t.Fatal(err)
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			doc := row.observe(t)
			if err := checkOfferedValues(doc, sources[row.key()], row.accept, row.except); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestOfferedValuesCheckCatchesMismatches(t *testing.T) {
	sources := listBackedInputs()

	t.Run("reintroduced #4053 wallpaper mismatch fails", func(t *testing.T) {
		_, _, _, router := newGuildFixture(t, "join_guild", true, guild.RoleLeader)
		doc := navigationGETMap(t, router)
		data := doc["scene"].(map[string]any)["data"].(map[string]any)
		wallpapers := data["wallpapers"].([]any)
		// Reintroduce the #4053 bug: offer a file while LookupWallpaperPrice accepts an asset ID.
		wallpapers[0].(map[string]any)["wallpaper"] = "farm.gif"

		err := checkOfferedValues(doc, sources["guild_wallpaper.wallpaper"], func(v any) error {
			_, err := guild.LookupWallpaperPrice(v.(string))
			return err
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "farm.gif") {
			t.Fatalf("expected mismatch error for farm.gif, got %v", err)
		}
	})

	t.Run("uncovered list-backed input fails", func(t *testing.T) {
		extra := maps.Clone(sources)
		extra["hypothetical_cmd.choice"] = []map[string]any{{"list": "/scene/data/choices", "value": "id"}}
		err := checkOfferedValueCoverage(extra, buildOfferedValueRows(t), offeredValueExceptions)
		if err == nil || !strings.Contains(err.Error(), "hypothetical_cmd.choice") {
			t.Fatalf("expected uncovered input error, got %v", err)
		}
	})

	t.Run("match stage 22 exception requires rejection below 20", func(t *testing.T) {
		doc := observeQuestScene(t, 20)
		// Passing the <20 exception predicate at job level 20 must fail because stage 22 is accepted at 20.
		err := checkOfferedValues(doc, sources["pvp_create.stage"], func(v any) error {
			return checkMatchStage(v, 20)
		}, isStage22)
		if err == nil || !strings.Contains(err.Error(), "expected intentional rejection") {
			t.Fatalf("expected intentional-exception mismatch at job level 20, got %v", err)
		}
	})
}

// buildOfferedValueRows builds one or more scene-observation rows per tested command input.
// For HTTP-constructed choice lists (guild, home, store, town, quest match stages, casino,
// chapel, blacksmith, shop synthesis), this validates HTTP's emitted values against the owning
// domain rule; for catalog-backed service DTOs, it also guards the HTTP JSON projection and
// OpenAPI x-source path against the domain catalog lookup.
func buildOfferedValueRows(t *testing.T) []offeredValueRow {
	t.Helper()

	stages, err := adventure.InitialStageCatalog()
	if err != nil {
		t.Fatal(err)
	}
	gemCatalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	secretCatalog, err := secretshop.LoadDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	bmCatalog, err := blackmarket.LoadDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	tavernCatalog, err := tavern.LoadDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	bazaarItems, err := eventplaza.LoadDefaultBazaarCatalog()
	if err != nil {
		t.Fatal(err)
	}
	bazaarIDs := map[string]bool{}
	for _, it := range bazaarItems {
		bazaarIDs[it.ItemID] = true
	}
	itemCatalog, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	dungeonCatalog := dungeon.DefaultDungeonCatalog()
	dungeonIDs := map[string]bool{}
	for _, d := range dungeonCatalog {
		dungeonIDs[d.ID] = true
	}
	loadedTiers, err := challenge.LoadTiers()
	if err != nil {
		t.Fatal(err)
	}
	challengeTiers := make([]challenge.ChallengeTier, 0, len(loadedTiers))
	challengeIDs := map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(loadedTiers)) {
		challengeTiers = append(challengeTiers, loadedTiers[id])
		challengeIDs[id] = true
	}

	rows := []offeredValueRow{
		{
			name: "guild_wallpaper.wallpaper", command: "guild_wallpaper", input: "wallpaper",
			observe: func(t *testing.T) map[string]any {
				_, _, _, router := newGuildFixture(t, "join_guild", true, guild.RoleLeader)
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				_, err := guild.LookupWallpaperPrice(v.(string))
				return err
			},
		},
		{
			name: "guild_mark.mark", command: "guild_mark", input: "mark",
			observe: func(t *testing.T) map[string]any {
				_, _, _, router := newGuildFixture(t, "join_guild", true, guild.RoleLeader)
				return navigationGETMap(t, router)
			},
			accept: func(v any) error { return guild.ValidateMark(v.(string)) },
		},
		{
			name: "guild_color.color", command: "guild_color", input: "color",
			observe: func(t *testing.T) map[string]any {
				_, _, _, router := newGuildFixture(t, "guild", true, guild.RoleLeader)
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				_, err := guild.ValidateColorFormat(v.(string))
				return err
			},
		},
		{
			name: "home_color.color", command: "home_color", input: "color",
			observe: func(t *testing.T) map[string]any {
				_, _, router := homeSceneRouter(t)
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				c := corecharacter.Character{}
				return c.SetColor(v.(string))
			},
		},
		{
			name: "home_theme.theme", command: "home_theme", input: "theme",
			observe: func(t *testing.T) map[string]any {
				_, _, router := homeSceneRouter(t, WithThemes(offeredThemes))
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				_, err := offeredThemes.Choose(t.Context(), "hero", v.(string))
				return err
			},
		},
		{
			name: "home_image_update.aura_effect", command: "home_image_update", input: "aura_effect",
			observe: func(t *testing.T) map[string]any {
				f, store, router := homeSceneRouter(t, withFixtureHomeImage)
				f.imageUnlocks.Image = true
				store.selection = playercontext.Selection{Destination: "home_image"}
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				id, err := asInt(v)
				if err != nil {
					return err
				}
				return character.ValidateAuraEffect(id)
			},
		},
		{
			name: "home_profile_update.bio_data", command: "home_profile_update", input: "bio_data",
			observe: func(t *testing.T) map[string]any {
				_, store, router := homeSceneRouter(t)
				store.selection = playercontext.Selection{Destination: "home_profile"}
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				return character.ValidateBioData(map[string]string{v.(string): "sample"})
			},
		},
		{
			name: "adventure_start.stage_id", command: "adventure_start", input: "stage_id",
			observe: func(t *testing.T) map[string]any {
				return observeQuestSceneWithCatalogs(t, 50, stages, challengeTiers, dungeonCatalog)
			},
			accept: func(v any) error {
				_, err := stages.FindByID(v.(string))
				return err
			},
		},
		{
			name: "party_create.stage_id", command: "party_create", input: "stage_id",
			observe: func(t *testing.T) map[string]any {
				return observeQuestSceneWithCatalogs(t, 50, stages, challengeTiers, dungeonCatalog)
			},
			accept: func(v any) error {
				_, err := stages.FindByID(v.(string))
				return err
			},
		},
		{
			name: "adventure_start.mode", command: "adventure_start", input: "mode",
			observe: func(t *testing.T) map[string]any {
				return observeQuestSceneWithCatalogs(t, 50, stages, challengeTiers, dungeonCatalog)
			},
			accept: func(v any) error {
				_, err := adventure.ValidateCrawlMode(v.(string))
				return err
			},
		},
		{
			name: "party_create.mode", command: "party_create", input: "mode",
			observe: func(t *testing.T) map[string]any {
				return observeQuestSceneWithCatalogs(t, 50, stages, challengeTiers, dungeonCatalog)
			},
			accept: func(v any) error {
				_, err := adventure.ValidateCrawlMode(v.(string))
				return err
			},
		},
		{
			name: "challenge_create.stage_id", command: "challenge_create", input: "stage_id",
			observe: func(t *testing.T) map[string]any {
				return observeQuestSceneWithCatalogs(t, 50, stages, challengeTiers, dungeonCatalog)
			},
			accept: func(v any) error {
				if !challengeIDs[v.(string)] {
					return fmt.Errorf("unknown challenge tier %q", v)
				}
				return nil
			},
		},
		{
			name: "challenge_start.stage_id", command: "challenge_start", input: "stage_id",
			observe: func(t *testing.T) map[string]any {
				return observeQuestSceneWithCatalogs(t, 50, stages, challengeTiers, dungeonCatalog)
			},
			accept: func(v any) error {
				if !challengeIDs[v.(string)] {
					return fmt.Errorf("unknown challenge tier %q", v)
				}
				return nil
			},
		},
		{
			name: "dungeon_create.stage_id", command: "dungeon_create", input: "stage_id",
			observe: func(t *testing.T) map[string]any {
				return observeQuestSceneWithCatalogs(t, 50, stages, challengeTiers, dungeonCatalog)
			},
			accept: func(v any) error {
				if !dungeonIDs[v.(string)] {
					return fmt.Errorf("unknown dungeon map %q", v)
				}
				return nil
			},
		},
		{
			name: "dungeon_start.stage_id", command: "dungeon_start", input: "stage_id",
			observe: func(t *testing.T) map[string]any {
				return observeQuestSceneWithCatalogs(t, 50, stages, challengeTiers, dungeonCatalog)
			},
			accept: func(v any) error {
				if !dungeonIDs[v.(string)] {
					return fmt.Errorf("unknown dungeon map %q", v)
				}
				return nil
			},
		},
		{
			name: "casino_slot.bet", command: "casino_slot", input: "bet",
			observe: func(t *testing.T) map[string]any {
				f := newCasinoSceneFixture(t)
				return navigationGETMap(t, f.router())
			},
			accept: func(v any) error {
				bet, err := asInt(v)
				if err != nil {
					return err
				}
				if !casino.ValidBetRates[int64(bet)] {
					return casino.ErrInvalidBetRate
				}
				return nil
			},
		},
		{
			name: "casino_prize_exchange.cost_coins", command: "casino_prize_exchange", input: "cost_coins",
			observe: func(t *testing.T) map[string]any {
				f := newCasinoSceneFixture(t)
				return navigationGETMap(t, f.router())
			},
			accept: func(v any) error {
				cost, err := asInt(v)
				if err != nil {
					return err
				}
				_, err = casino.GetPrizeByCost(int64(cost))
				return err
			},
		},
		{
			name: "chapel_pray.blessing", command: "chapel_pray", input: "blessing",
			observe: func(t *testing.T) map[string]any {
				_, _, _, router := chapelGatewayRouter(t)
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				b := chapel.BlessingType(v.(string))
				if !chapel.ValidBlessings[b] || b == chapel.BlessingNone {
					return chapel.ErrInvalidBlessing
				}
				return nil
			},
		},
		{
			name: "blacksmith_seal.seal_id", command: "blacksmith_seal", input: "seal_id",
			observe: func(t *testing.T) map[string]any { return observeBlacksmithScene(t) },
			accept: func(v any) error {
				id, err := asInt(v)
				if err != nil {
					return err
				}
				if _, ok := blacksmith.GetSeal(id); !ok {
					return fmt.Errorf("unknown seal id %d", id)
				}
				return nil
			},
		},
		{
			name: "store_wallpaper.wallpaper", command: "store_wallpaper", input: "wallpaper",
			observe: func(t *testing.T) map[string]any {
				svc := newStoreSceneService()
				_, router := storeSceneRouter(t, svc, playercontext.Selection{Destination: "town1", Subject: playercontext.Subject{Kind: "store", ID: "mine"}})
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				if _, ok := wallpaper.Prices[v.(string)]; !ok {
					return store.ErrInvalidWallpaper
				}
				return nil
			},
		},
		{
			name: "store_interior_add.furniture_id", command: "store_interior_add", input: "furniture_id",
			observe: func(t *testing.T) map[string]any {
				svc := newStoreSceneService()
				_, router := storeSceneRouter(t, svc, playercontext.Selection{Destination: "town1", Subject: playercontext.Subject{Kind: "store", ID: "mine"}})
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				if !store.ValidFurnitures[v.(string)] {
					return store.ErrInvalidInterior
				}
				return nil
			},
		},
		{
			name: "oracle_buy.item_no", command: "oracle_buy", input: "item_no",
			observe: func(t *testing.T) map[string]any {
				f := newOracleFixture(t)
				_, router := f.router(t, "oracle", WithPlaceLog(&fakePlaceLog{}))
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				no, err := asInt(v)
				if err != nil {
					return err
				}
				costumes, err := store.AvailableCostumes(itemCatalog, 3)
				if err != nil {
					return err
				}
				if !slices.ContainsFunc(costumes, func(c store.OracleItem) bool { return c.ItemNo == no }) {
					return fmt.Errorf("unknown oracle costume item_no %d", no)
				}
				return nil
			},
		},
		{
			name: "oracle_wallpaper.wallpaper", command: "oracle_wallpaper", input: "wallpaper",
			observe: func(t *testing.T) map[string]any {
				f := newOracleFixture(t)
				f.status.AvailableWallpapers = wallpaper.Choices
				_, router := f.router(t, "oracle", WithPlaceLog(&fakePlaceLog{}))
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				if _, ok := wallpaper.Prices[v.(string)]; !ok {
					return store.ErrInvalidWallpaper
				}
				return nil
			},
		},
		{
			name: "plantation_sow.seed_id", command: "plantation_sow", input: "seed_id",
			observe: func(t *testing.T) map[string]any {
				f := newPlantationFixture(t)
				_, router := f.router(t, "plantation", WithPlaceLog(&fakePlaceLog{}))
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				if _, ok := plantation.FindSeedByID(v.(string)); !ok {
					return fmt.Errorf("unknown seed %q", v)
				}
				return nil
			},
		},
		{
			name: "plantation_fertilize.fertilizer_id", command: "plantation_fertilize", input: "fertilizer_id",
			observe: func(t *testing.T) map[string]any {
				f := newPlantationFixture(t)
				f.status.Fertilizers = plantation.AllFertilizers()
				_, router := f.router(t, "plantation", WithPlaceLog(&fakePlaceLog{}))
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				if _, ok := plantation.FindFertilizerByID(v.(string)); !ok {
					return fmt.Errorf("unknown fertilizer %q", v)
				}
				return nil
			},
		},
		{
			name: "gemstore_buy.gem_id", command: "gemstore_buy", input: "gem_id",
			observe: func(t *testing.T) map[string]any { return observeGemStoreScene(t, gemCatalog) },
			accept: func(v any) error {
				if _, ok := gemCatalog.FindGemByID(v.(string)); !ok {
					return fmt.Errorf("unknown gem %q", v)
				}
				return nil
			},
		},
		{
			name: "gemstore_synthesize.recipe_id", command: "gemstore_synthesize", input: "recipe_id",
			observe: func(t *testing.T) map[string]any { return observeGemStoreScene(t, gemCatalog) },
			accept: func(v any) error {
				if _, ok := gemCatalog.FindRecipeByID(v.(string)); !ok {
					return fmt.Errorf("unknown gem recipe %q", v)
				}
				return nil
			},
		},
		{
			name: "altar_wish.item_id", command: "altar_wish", input: "item_id",
			observe: func(t *testing.T) map[string]any {
				f := newFaithFixture(t)
				items := make([]altar.WishItemInfo, 0, len(altar.AllowedWishItems))
				for _, id := range altar.AllowedWishItems {
					items = append(items, altar.WishItemInfo{ID: id, Name: id})
				}
				f.status.AvailableItems = items
				_, router := f.router(t, "altar")
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				if !altar.IsValidWishItem(v.(string)) {
					return fmt.Errorf("invalid altar wish item %q", v)
				}
				return nil
			},
		},
		{
			name: "eventplaza_buy.item_id", command: "eventplaza_buy", input: "item_id",
			observe: func(t *testing.T) map[string]any { return observeEventPlazaScene(t, bazaarItems) },
			accept: func(v any) error {
				if !bazaarIDs[v.(string)] {
					return fmt.Errorf("unknown bazaar item %q", v)
				}
				return nil
			},
		},
		{
			name: "secretshop_purchase.item_id", command: "secretshop_purchase", input: "item_id",
			observe: func(t *testing.T) map[string]any {
				f := newSecretShopGatewayFixture(t)
				navStore := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "secretshop"}}
				pc := contexttest.NewService(f.gatewayFixture, timertest.NewMemoryService(),
					testNavigation(navStore, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "secretshop", Parent: "town"}))
				router := f.router(timertest.NewMemoryService(), WithPlayerContext(pc))
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				if _, ok := secretCatalog.FindByID(v.(string)); !ok {
					return fmt.Errorf("unknown secretshop item %q", v)
				}
				return nil
			},
		},
		{
			name: "blackmarket_trade.prize_id", command: "blackmarket_trade", input: "prize_id",
			observe: func(t *testing.T) map[string]any { return observeBlackMarketScene(t, bmCatalog) },
			accept: func(v any) error {
				if _, ok := bmCatalog.FindPrizeByID(v.(string)); !ok {
					return fmt.Errorf("unknown blackmarket prize %q", v)
				}
				return nil
			},
		},
		{
			name: "tavern_order.item_id", command: "tavern_order", input: "item_id",
			observe: func(t *testing.T) map[string]any { return observeTavernScene(t, tavernCatalog) },
			accept: func(v any) error {
				if _, ok := tavernCatalog.GetItem(v.(string)); !ok {
					return fmt.Errorf("unknown tavern item %q", v)
				}
				return nil
			},
		},
		{
			name: "tavern_delivery_reserve.item_id", command: "tavern_delivery_reserve", input: "item_id",
			observe: func(t *testing.T) map[string]any { return observeTavernScene(t, tavernCatalog) },
			accept: func(v any) error {
				if _, ok := tavernCatalog.GetItem(v.(string)); !ok {
					return fmt.Errorf("unknown tavern delivery item %q", v)
				}
				return nil
			},
		},
		{
			name: "shop_synthesize.recipe_target", command: "shop_synthesize", input: "recipe_target",
			observe: func(t *testing.T) map[string]any {
				_, navStore, router := shopSceneRouter(t)
				navStore.selection.Destination = "shop_accessory"
				return navigationGETMap(t, router)
			},
			accept: func(v any) error {
				_, err := shop.FindSynthesisRecipe(v.(string))
				return err
			},
		},
	}

	// Town house_styles across all towns (house_build and store_build).
	for _, tw := range town.AllTowns() {
		townID := tw.ID
		rows = append(rows,
			offeredValueRow{
				name: "house_build.house_style/" + townID, command: "house_build", input: "house_style",
				observe: func(t *testing.T) map[string]any {
					_, router := storeSceneRouter(t, newStoreSceneService(), playercontext.Selection{Destination: townID})
					return navigationGETMap(t, router)
				},
				accept: func(v any) error {
					if !town.IsValidHouseStyle(townID, v.(string)) {
						return fmt.Errorf("invalid house_style %q for %s", v, townID)
					}
					return nil
				},
			},
			offeredValueRow{
				name: "store_build.house_style/" + townID, command: "store_build", input: "house_style",
				observe: func(t *testing.T) map[string]any {
					_, router := storeSceneRouter(t, newStoreSceneService(), playercontext.Selection{Destination: townID})
					return navigationGETMap(t, router)
				},
				accept: func(v any) error {
					if !town.IsValidHouseStyle(townID, v.(string)) {
						return fmt.Errorf("invalid store house_style %q for %s", v, townID)
					}
					return nil
				},
			},
		)
	}

	// PvP / GvG match stages across job level boundaries (#4074 / #4108):
	// Stage 22 is intentionally offered from job level 6 (quest.cgi:207-227) even though
	// ValidMatchStage rejects it through level 19 and accepts it from 20 (quest.cgi:546-548).
	for _, cmd := range []string{"pvp_create", "gvg_create"} {
		for _, tc := range []struct {
			jobLevel int
			except   func(any) bool
		}{
			{jobLevel: 5, except: nil},
			{jobLevel: 6, except: isStage22},
			{jobLevel: 19, except: isStage22},
			{jobLevel: 20, except: nil},
			{jobLevel: 49, except: nil},
			{jobLevel: 50, except: nil},
		} {
			jobLevel := tc.jobLevel
			rows = append(rows, offeredValueRow{
				name:    fmt.Sprintf("%s.stage/job_lv_%d", cmd, jobLevel),
				command: cmd,
				input:   "stage",
				observe: func(t *testing.T) map[string]any { return observeQuestScene(t, jobLevel) },
				accept:  func(v any) error { return checkMatchStage(v, jobLevel) },
				except:  tc.except,
			})
		}
	}

	return rows
}

func isStage22(v any) bool {
	n, err := asInt(v)
	return err == nil && n == 22
}

func checkMatchStage(v any, jobLevel int) error {
	stage, err := asInt(v)
	if err != nil {
		return err
	}
	if !validation.ValidMatchStage(stage, jobLevel) {
		return fmt.Errorf("stage %d rejected at job level %d", stage, jobLevel)
	}
	return nil
}

// listBackedInputs returns every OpenAPI command input ("command.input") whose
// x-source declares at least one list source.
func listBackedInputs() map[string][]map[string]any {
	out := map[string][]map[string]any{}
	for command, params := range commandParams() {
		for name, input := range inputsOf(params) {
			rawList, ok := input["x-source"].([]any)
			if !ok {
				continue
			}
			var lists []map[string]any
			for _, item := range rawList {
				if m, ok := item.(map[string]any); ok {
					lists = append(lists, m)
				}
			}
			if len(lists) > 0 {
				out[command+"."+name] = lists
			}
		}
	}
	return out
}

func checkOfferedValueCoverage(sources map[string][]map[string]any, rows []offeredValueRow, exceptions map[string]string) error {
	covered := map[string]bool{}
	for _, r := range rows {
		covered[r.key()] = true
	}
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(sources)) {
		if !covered[key] && exceptions[key] == "" {
			errs = append(errs, fmt.Errorf("%s: list-backed x-source has neither a test row nor a known exception", key))
		}
		if covered[key] && exceptions[key] != "" {
			errs = append(errs, fmt.Errorf("%s: listed in both offeredValueRows and offeredValueExceptions", key))
		}
	}
	for key := range covered {
		if _, ok := sources[key]; !ok {
			errs = append(errs, fmt.Errorf("%s: test row is not a list-backed x-source input in OpenAPI", key))
		}
	}
	for key := range exceptions {
		if _, ok := sources[key]; !ok {
			errs = append(errs, fmt.Errorf("%s: known exception is not a list-backed x-source input in OpenAPI", key))
		}
	}
	return errors.Join(errs...)
}

func checkOfferedValues(doc map[string]any, sources []map[string]any, accept func(any) error, except func(any) bool) error {
	values, err := extractOfferedValues(doc, sources)
	if err != nil {
		return err
	}
	matchedExcept := false
	var errs []error
	for _, v := range values {
		err := accept(v)
		if except != nil && except(v) {
			matchedExcept = true
			if err == nil {
				errs = append(errs, fmt.Errorf("offered value %v: expected intentional rejection, but was accepted", v))
			}
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("offered value %v rejected: %w", v, err))
		}
	}
	if except != nil && !matchedExcept {
		errs = append(errs, errors.New("intentional exception matched no offered value"))
	}
	return errors.Join(errs...)
}

func extractOfferedValues(doc map[string]any, sources []map[string]any) ([]any, error) {
	if len(sources) == 0 {
		return nil, errors.New("no x-source lists declared")
	}
	var out []any
	var errs []error
	for _, src := range sources {
		listPath, _ := src["list"].(string)
		valuePath, _ := src["value"].(string)
		var matched []any
		for _, row := range walkJSON(doc, strings.TrimPrefix(listPath, "/")) {
			if valuePath == "" {
				matched = append(matched, row)
				continue
			}
			matched = append(matched, walkJSON(row, valuePath)...)
		}
		if len(matched) == 0 {
			errs = append(errs, fmt.Errorf("scene offered no values for x-source %s (value=%q)", listPath, valuePath))
			continue
		}
		out = append(out, matched...)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return out, nil
}

func walkJSON(root any, path string) []any {
	nodes := []any{root}
	if path != "" {
		for step := range strings.SplitSeq(path, "/") {
			var next []any
			for _, node := range nodes {
				switch v := node.(type) {
				case map[string]any:
					if step == "*" {
						for _, child := range v {
							next = append(next, child)
						}
					} else if child, ok := v[step]; ok {
						next = append(next, child)
					}
				case []any:
					if step == "*" {
						next = append(next, v...)
					} else if idx, err := strconv.Atoi(step); err == nil && idx >= 0 && idx < len(v) {
						next = append(next, v[idx])
					}
				}
			}
			nodes = next
		}
	}
	var out []any
	for _, node := range nodes {
		if arr, ok := node.([]any); ok {
			out = append(out, arr...)
		} else if node != nil {
			out = append(out, node)
		}
	}
	return out
}

func asInt(v any) (int, error) {
	switch n := v.(type) {
	case float64:
		if math.Trunc(n) != n {
			return 0, fmt.Errorf("expected integer, got %v", n)
		}
		return int(n), nil
	case int:
		return n, nil
	case int64:
		return int(n), nil
	default:
		return 0, fmt.Errorf("expected number, got %T (%v)", v, v)
	}
}

func navigationGETMap(t *testing.T, router http.Handler) map[string]any {
	t.Helper()
	status, observation := navigationGET(t, router)
	if status != http.StatusOK {
		t.Fatalf("navigation GET: status %d", status)
	}
	raw, err := json.Marshal(observation)
	if err != nil {
		t.Fatalf("marshal observation: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode observation JSON: %v", err)
	}
	return out
}

func observeQuestScene(t *testing.T, jobLevel int) map[string]any {
	t.Helper()
	stages, err := adventure.InitialStageCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return observeQuestSceneWithCatalogs(t, jobLevel, stages, nil, nil)
}

func observeQuestSceneWithCatalogs(t *testing.T, jobLevel int, stages *adventure.StageCatalog, tiers []challenge.ChallengeTier, dungeons []dungeon.Dungeon) map[string]any {
	t.Helper()
	f := newGatewayFixture(t)
	f.char.JobLevel = jobLevel
	navStore := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "quest"}}
	var opts []Option
	opts = append(opts, WithQuestStages(stages))
	if len(tiers) > 0 {
		opts = append(opts, WithChallenge(questTierStub{available: tiers}))
	}
	if len(dungeons) > 0 {
		opts = append(opts, WithDungeon(questDungeonStub{dungeons: dungeons}))
	}
	h, _ := questRouter(t, f, navStore, &partyLobbyStub{}, opts...)
	return navigationGETMap(t, h.Router())
}

type questDungeonStub struct {
	DungeonService
	dungeons []dungeon.Dungeon
}

func (questDungeonStub) ListQuestRooms(context.Context) ([]runhost.QuestRoom, error) { return nil, nil }

func (s questDungeonStub) ListDungeons(_ context.Context, _ corecharacter.Character) ([]dungeon.Dungeon, error) {
	return s.dungeons, nil
}

func observeTownFacility(t *testing.T, dest string, opts ...Option) map[string]any {
	t.Helper()
	f := newGatewayFixture(t)
	navStore := &gatewayNavigationStore{selection: playercontext.Selection{Destination: dest}}
	pc := contexttest.NewService(f, timertest.NewMemoryService(),
		testNavigation(navStore, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: dest, Parent: "town"}))
	all := append([]Option{WithPlayerContext(pc), func(h *Handler) { h.homes = f }}, opts...)
	h, err := NewTestHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{}, all...)
	if err != nil {
		t.Fatal(err)
	}
	return navigationGETMap(t, h.Router())
}

type offeredGemStoreStub struct {
	GemStoreService
	catalog []gemstore.Gem
	recipes []gemstore.Recipe
}

func (s offeredGemStoreStub) GetGemBox(_ context.Context, characterID string) (gemstore.GemBox, error) {
	return gemstore.GemBox{CharacterID: characterID}, nil
}
func (s offeredGemStoreStub) GetCatalog(int) []gemstore.Gem { return s.catalog }
func (s offeredGemStoreStub) GetRecipes() []gemstore.Recipe { return s.recipes }

func observeGemStoreScene(t *testing.T, cat *gemstore.Catalog) map[string]any {
	return observeTownFacility(t, "gemstore",
		WithGemStore(offeredGemStoreStub{catalog: cat.GetGemsForJobLevel(50), recipes: cat.AllRecipes()}),
		WithDepot(offeredDepotStub{}))
}

type offeredBlackMarketStub struct {
	BlackMarketService
	status *blackmarket.Status
}

func (s offeredBlackMarketStub) GetStatus(_ context.Context, _ string) (*blackmarket.Status, error) {
	return s.status, nil
}

func observeBlackMarketScene(t *testing.T, cat *blackmarket.Catalog) map[string]any {
	return observeTownFacility(t, "blackmarket", WithBlackMarket(offeredBlackMarketStub{
		status: &blackmarket.Status{Prizes: cat.RegularPrizes(), UPrizes: cat.UPrizes()},
	}))
}

type offeredEventPlazaStub struct {
	EventPlazaService
	goods []eventplaza.BazaarItem
}

func (s offeredEventPlazaStub) Observe(context.Context) (eventplaza.Plaza, error) {
	return eventplaza.Plaza{Tier: 1, Crowd: []eventplaza.Presence{{Name: "祝賀客 01"}}, Goods: s.goods}, nil
}

func observeEventPlazaScene(t *testing.T, goods []eventplaza.BazaarItem) map[string]any {
	return observeTownFacility(t, "eventplaza", WithEventPlaza(offeredEventPlazaStub{goods: goods}))
}

type offeredBlacksmithStub struct{ BlacksmithService }

func (offeredBlacksmithStub) Observe(context.Context, string) (blacksmith.Observation, error) {
	return blacksmith.Observation{AvailableSeals: blacksmith.Seals, Deposits: []blacksmith.StoredWeapon{}}, nil
}

func observeBlacksmithScene(t *testing.T) map[string]any {
	return observeTownFacility(t, "blacksmith", WithBlacksmith(offeredBlacksmithStub{}))
}

type offeredDepotStub struct{ DepotService }

func (offeredDepotStub) GetDepot(_ context.Context, characterID string) (depot.Depot, error) {
	return depot.Depot{CharacterID: characterID, Capacity: 40}, nil
}

type offeredTavernStub struct {
	TavernService
	menu []tavern.MenuItem
}

func (s offeredTavernStub) GetMenu() []tavern.MenuItem { return s.menu }
func (s offeredTavernStub) GetStatus(_ context.Context, actor string) (tavern.TavernStatus, error) {
	return tavern.TavernStatus{CharacterID: actor}, nil
}

func observeTavernScene(t *testing.T, cat *tavern.Catalog) map[string]any {
	return observeTownFacility(t, "tavern", WithTavern(offeredTavernStub{menu: cat.Items()}), WithPlaceLog(&fakePlaceLog{}))
}
