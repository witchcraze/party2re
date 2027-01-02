package playercontext

import (
	"maps"
	"slices"
	"testing"
)

// A command without a ＠ name says so here, with the reason.
var namelessCommands = map[string]string{
	"scene_select":       "named by what it selects when offered (http.contextAction)",
	"scene_page":         "the original lists everything at once",
	"scene_back":         "the original has no selection to leave",
	"place_say":          "speech is the text without a ＠ command",
	"home_wake":          "sleep.cgi wakes by itself",
	"home_letter_delete": "the original only drops old letters",
	"home_notice_ack":    "notices are not in the original",
	"home_token_issue":   "tokens are not in the original",
	"rescue_request":     "rescue.cgi is a page of its own",
	"run_recover":        "recovery of an abandoned run is not in the original",
	"presence_enter":     "login.cgi, not a command",
	"presence_refresh":   "a page reload, not a command",
}

func TestCatalog_EveryCommandHasAVerbOrAReason(t *testing.T) {
	nameless := map[string]bool{}
	for _, def := range DefaultCatalog {
		if def.LegacyVerb == "" {
			nameless[def.ID] = true
		}
	}
	got, want := slices.Sorted(maps.Keys(nameless)), slices.Sorted(maps.Keys(namelessCommands))
	if !slices.Equal(got, want) {
		t.Fatalf("commands without a verb = %v, want %v", got, want)
	}
}

// Commands may share a verb, as in the original. A client that cannot tell them
// apart by the listed target asks by label, so an equal label needs a reason.
var sameVerbAndLabel = map[[2]string]string{
	{"npc_inspect", "player_inspect"}:        "only a player is a target (lib/system.cgi:322)",
	{"home_color", "guild_color"}:            "separate places",
	{"store_buy", "eventplaza_buy"}:          "separate places",
	{"store_wallpaper", "guild_wallpaper"}:   "separate places",
	{"store_interior_rename", "farm_rename"}: "separate places",
}

func TestCatalog_SharedVerbsAreDistinguishable(t *testing.T) {
	seen := map[[2]string]bool{}
	for i, a := range DefaultCatalog {
		for _, b := range DefaultCatalog[i+1:] {
			// Different activities never meet, but global support is offered in each of them.
			apart := a.ActivityKind != b.ActivityKind && !a.GlobalSupport && !b.GlobalSupport
			if a.LegacyVerb == "" || a.LegacyVerb != b.LegacyVerb || a.Label != b.Label || apart {
				continue
			}
			pair := [2]string{a.ID, b.ID}
			if seen[pair] = true; sameVerbAndLabel[pair] == "" {
				t.Errorf("%v share ＠%s and the label %q", pair, a.LegacyVerb, a.Label)
			}
		}
	}
	for pair := range sameVerbAndLabel {
		if !seen[pair] {
			t.Errorf("%v no longer share a verb and a label", pair)
		}
	}
}
