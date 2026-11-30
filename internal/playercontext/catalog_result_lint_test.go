package playercontext_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/playercontext"
)

// resultPending lists Gateway commands whose results are still described only
// in the executeCharacterAction 200 description. It may only shrink: new
// commands ship with a CharacterActionSuccess result condition.
var resultPending = []string{
	"adventure_start", "challenge_create", "challenge_party_start", "challenge_start", "dungeon_escape", "dungeon_fight",
	"dungeon_mine", "dungeon_move", "gvg_advance", "gvg_leave", "gvg_start", "party_create",
	"party_join", "party_kick", "party_leave", "party_start", "pvp_invite", "pvp_kick",
	"pvp_leave", "pvp_start", "pvp_team", "run_chest", "run_exit", "run_operation",
	"run_recover",
	"alchemy_recipes", "alchemy_synthesize", "blacksmith_deposit", "blacksmith_name", "blacksmith_seal", "blacksmith_withdraw",
	"custom_skill_set",
	"bank_deposit", "bank_withdraw", "depot_deposit", "depot_expand", "depot_sell", "depot_sell_batch",
	"depot_send_item", "depot_send_money", "depot_sort", "depot_withdraw", "fleamarket_cancel", "fleamarket_list",
	"fleamarket_purchase", "house_build", "store_build", "store_buy", "store_interior_add", "store_interior_clean",
	"store_interior_rename", "store_list_barter", "store_list_gold", "store_rename", "store_trade", "store_wallpaper",
	"store_withdraw",
	"casino_exchange", "casino_prize_exchange", "casino_slot", "contest_enter", "contest_photo_delete", "contest_vote",
	"lottery_raffle", "takarakuji_buy", "tavern_delivery_cancel", "tavern_delivery_reserve", "tavern_order",
	"altar_pray", "altar_wish", "farm_bring_home", "farm_deposit", "farm_release", "farm_rename",
	"farm_send", "god_wish", "job_change", "job_future_recall", "job_recall", "job_restore",
	"medal_claim", "plantation_fertilize", "plantation_harvest", "plantation_sow", "wishingwell_exchange",
	"guild_apply", "guild_assign", "guild_callout", "guild_color", "guild_create", "guild_disband",
	"guild_leave", "guild_mark", "guild_message", "guild_wallpaper",
	"chapel_pray", "home_color", "home_image_update", "home_item_use", "home_letter_delete", "home_letter_read",
	"home_letter_send", "home_notice_ack", "home_phrase_forget", "home_phrase_teach", "home_profile_update", "home_sleep",
	"home_wake",
	"scene_back", "scene_enter", "scene_page", "scene_select",
	"npc_inspect", "npc_talk", "park_divinate", "secretshop_puffpuff",
	"blackmarket_sacrifice", "blackmarket_trade", "gemstore_appraise", "gemstore_buy", "gemstore_sell", "gemstore_send",
	"gemstore_sort", "gemstore_synthesize", "oracle_blackmarket", "oracle_buy", "oracle_wallpaper", "secretshop_purchase",
	"shop_batch_purchase", "shop_purchase", "shop_secretshop", "shop_sell", "shop_synthesize",
	"casino_room_action", "casino_room_create", "casino_room_invite", "casino_room_join", "casino_room_kick", "casino_room_leave",
	"casino_room_spectate", "casino_room_start", "exile_approve", "exile_oppose", "exile_petition", "helper_complete",
	"place_say", "place_whisper", "presence_refresh",
}

// verifyGatewayResults checks that each Gateway command has exactly one
// CharacterActionSuccess condition referencing a named result schema.
func verifyGatewayResults(spec *openAPISpec, pending []string) []string {
	var errs []string
	count := make(map[string]int)
	for i, condition := range spec.Components.Schemas["CharacterActionSuccess"].AllOf {
		id, err := actionDiscriminator(spec, condition)
		if err != nil {
			errs = append(errs, fmt.Sprintf("result condition %d: %v", i, err))
			continue
		}
		count[id]++
		var result openAPISchema
		if condition.Then != nil {
			result = condition.Then.Properties["result"]
		}
		if result.Ref == "" {
			errs = append(errs, fmt.Sprintf("result condition for %q must reference a result schema", id))
		} else if _, err := resolveSchema(spec, result); err != nil {
			errs = append(errs, fmt.Sprintf("result condition for %q: %v", id, err))
		}
	}
	gateway := make(map[string]bool)
	for _, act := range playercontext.AllActions() {
		if act.OperationID != "executeCharacterAction" {
			continue
		}
		gateway[act.ID] = true
		switch exempt := slices.Contains(pending, act.ID); {
		case count[act.ID] > 1:
			errs = append(errs, fmt.Sprintf("found %d result conditions for %q; require exactly one", count[act.ID], act.ID))
		case count[act.ID] == 1 && exempt:
			errs = append(errs, fmt.Sprintf("remove %q from resultPending: its result condition exists", act.ID))
		case count[act.ID] == 0 && !exempt:
			errs = append(errs, fmt.Sprintf("missing result condition for %q", act.ID))
		}
	}
	for id := range count {
		if !gateway[id] {
			errs = append(errs, fmt.Sprintf("result condition for unknown Gateway command %q", id))
		}
	}
	for _, id := range pending {
		if !gateway[id] {
			errs = append(errs, fmt.Sprintf("resultPending lists unknown Gateway command %q", id))
		}
	}
	return errs
}

func TestCatalog_GatewayResultContracts(t *testing.T) {
	for _, err := range verifyGatewayResults(loadOpenAPISpec(t), resultPending) {
		t.Error(err)
	}
}

func TestCatalog_GatewayResultDiagnostics(t *testing.T) {
	tests := []struct {
		name, want string
		mutate     func(*openAPISpec, *[]string)
	}{
		{"duplicate", `found 2 result conditions for "rescue_request"`, func(s *openAPISpec, _ *[]string) {
			schema := s.Components.Schemas["CharacterActionSuccess"]
			schema.AllOf = append(schema.AllOf, schema.AllOf...)
			s.Components.Schemas["CharacterActionSuccess"] = schema
		}},
		{"exempt with condition", `remove "rescue_request" from resultPending`, func(_ *openAPISpec, p *[]string) {
			*p = append(*p, "rescue_request")
		}},
		{"missing", `missing result condition for "bank_deposit"`, func(_ *openAPISpec, p *[]string) {
			*p = slices.DeleteFunc(slices.Clone(*p), func(id string) bool { return id == "bank_deposit" })
		}},
		{"unknown pending", `resultPending lists unknown Gateway command "no_such_action"`, func(_ *openAPISpec, p *[]string) {
			*p = append(*p, "no_such_action")
		}},
		{"unknown condition", `unknown Gateway command "no_such_action"`, func(s *openAPISpec, _ *[]string) {
			s.Components.Schemas["CharacterActionSuccess"].AllOf[0].If.Properties["action"] = openAPISchema{Const: []byte(`"no_such_action"`)}
		}},
		{"malformed", "malformed action discriminator", func(s *openAPISpec, _ *[]string) {
			s.Components.Schemas["CharacterActionSuccess"].AllOf[0].If = nil
		}},
		{"inline result", "must reference a result schema", func(s *openAPISpec, _ *[]string) {
			s.Components.Schemas["CharacterActionSuccess"].AllOf[0].Then.Properties["result"] = openAPISchema{Type: "object"}
		}},
		{"unresolved", "unresolved schema reference", func(s *openAPISpec, _ *[]string) {
			s.Components.Schemas["CharacterActionSuccess"].AllOf[0].Then.Properties["result"] = openAPISchema{Ref: "#/components/schemas/Missing"}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spec, pending := loadOpenAPISpec(t), slices.Clone(resultPending)
			tc.mutate(spec, &pending)
			errs := verifyGatewayResults(spec, pending)
			if !slices.ContainsFunc(errs, func(e string) bool { return strings.Contains(e, tc.want) }) {
				t.Fatalf("want %q, got %v", tc.want, errs)
			}
		})
	}
}
