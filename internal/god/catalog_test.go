package god

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/fleamarket"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/store"
)

func TestWishCatalogListsEveryWishInOrder(t *testing.T) {
	row := func(w Wish) string { return fmt.Sprintf("%s|%s|%s|%s", w.Realm, w.ID, w.Name, w.Description) }
	listed := []string{
		"heaven|wish_stats|力を授けてください|全ステータス＋40",
		"heaven|wish_sp|技を学ぶためのSPを|SP＋50",
		"heaven|wish_money|旅の資金をください|10 万G",
		"heaven|wish_casino_coins|カジノで遊ぶコインを|50,000枚",
		"heaven|wish_small_medals|小さなメダルを集めたい|20 枚",
		"heaven|wish_lottery_tickets|福引券を山ほどください|1000 枚",
		"heaven|wish_guild_rank|ギルドに功績を|1000 ポイント",
		"heaven|wish_guild_gorgeous|ギルドを華やかに|ギルドの装いに変化が…",
		"heaven|wish_refresh|旅の疲れを取りたい|疲労度 -150 %",
		"heaven|wish_all_orbs|六つのオーブをこの手に|全オーブ",
		"heaven|wish_celestial_dragon|天竜人に転職させてください|転職 (空竜の民)",
		"heaven|wish_god_of_new_world|新世界の神の座をこの手に|わが家に変化が…",
		"heaven|wish_ortega|オルテガにもう一度命を|わが家に新しい仲間が…",
		"heaven|wish_cat|家に猫を迎えたい|わが家に新しい仲間が…",
		"heaven|wish_erotic_book|エッチな本を一冊|アイテム (預かり所へ送致)",
		"heaven|wish_alchemy_recipe|錬金レシピを授けてください|アイテム (預かり所へ送致)",
		"heaven|wish_lover|恋人と巡り会いたい|恋の行方は…？",
	}
	limitBreak := "heaven|wish_limit_break_level|レベルの限界を超えたい|レベル上限の引き上げ"
	restore := "heaven|wish_restore_level_limit|レベルの限界を元どおりに|通常のレベル上限に復帰"

	for _, tc := range []struct {
		name        string
		char        corecharacter.Character
		inGuild     bool
		want        []string
		unavailable []string
	}{
		{"normal outside a guild", corecharacter.Character{Level: 98}, false, listed, []string{WishGuildRank, WishGuildGorgeous}},
		{"level 99 in a guild", corecharacter.Character{Level: 99}, true, append(slices.Clone(listed), limitBreak), nil},
		{"over level still sees the stat amount", corecharacter.Character{Level: 120, OverLevel: true}, true, append(slices.Clone(listed), restore), []string{WishStats}},
		{"celestial dragon", corecharacter.Character{Level: 1, OldJobID: "job-70"}, true, listed, []string{WishCelestialDragon}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got, unavailable []string
			for _, w := range buildHeavenWishes(tc.char, tc.inGuild) {
				got = append(got, row(w))
				if !w.Available {
					unavailable = append(unavailable, w.ID)
				}
			}
			if !slices.Equal(got, tc.want) || !slices.Equal(unavailable, tc.unavailable) {
				t.Errorf("got %q (unavailable %q), want %q (unavailable %q)", got, unavailable, tc.want, tc.unavailable)
			}
		})
	}

	if got, want := row(SecretMaidWish()), "heaven|wish_secret_maid|家にメイドを迎えたい|お世話係"; got != want {
		t.Errorf("maid wish %q, want %q", got, want)
	}

	char := corecharacter.Character{OverDepot: 1, OverMonster: 2, OverFuture: 3, OverFlea: 4, OverStore: 5}
	want := []Wish{
		{WishExpandDepot, "預かり所に空きを増やして", RealmUnderworld, "+50枠", true, 1, 5, ""},
		{WishExpandMonster, "魔物を預ける枠を広げて", RealmUnderworld, "+50枠", true, 2, 5, ""},
		{WishExpandJobMemory, "未来の職を記憶する枠を増やして", RealmUnderworld, "+1枠", true, 3, 5, ""},
		{WishExpandFleaMarket, "フリーマーケットの出品枠を増やして", RealmUnderworld, "+1枠", true, 4, 5, ""},
		{WishExpandShopStore, "店の出品枠を増やして", RealmUnderworld, "+2枠", false, 5, 5, ""},
	}
	if got := buildUnderworldWishes(char); !slices.Equal(got, want) {
		t.Errorf("underworld wishes %+v, want %+v", got, want)
	}
}

// The increments belong to the packages that apply the tiers.
func TestUnderworldWishesShowTheCapacityOneTierAdds(t *testing.T) {
	for id, capacity := range map[string]func(tier int) int{
		WishExpandDepot: func(tier int) int { return depot.CalculateCapacity(1, 0, tier) },
		WishExpandMonster: func(tier int) int {
			return monster.BoxCapacityForCharacter(corecharacter.Character{OverMonster: tier})
		},
		WishExpandFleaMarket: fleamarket.MaxListings,
		WishExpandShopStore:  store.MaxListings,
	} {
		want := fmt.Sprintf("+%d枠", capacity(1)-capacity(0))
		if got := catalogWish(buildUnderworldWishes(corecharacter.Character{}), id).Description; got != want {
			t.Errorf("%s shows %q, want %q", id, got, want)
		}
	}
}

func TestLoadWishCatalogRejectsInvalidDefinitions(t *testing.T) {
	const (
		stats = `{"id": "wish_stats", "name": "力を授けてください", "description": "全ステータス＋{amount}", "amount": 40}`
		orbs  = `{"id": "wish_all_orbs", "name": "六つのオーブをこの手に", "description": "全オーブ"}`
	)
	for _, tc := range []struct{ name, old, new string }{
		{"malformed JSON", `"heaven": [`, `"heaven": `},
		{"unknown field", `"amount": 40`, `"amount": 40, "effect": "x"`},
		{"unknown wish", `"wish_stats"`, `"wish_unknown"`},
		{"wish of the other realm", `"wish_stats"`, `"wish_expand_depot"`},
		{"missing wish", stats + ",", ""},
		{"duplicate wish", orbs, orbs + "," + orbs},
		{"blank name", `"力を授けてください"`, `""`},
		{"padded name", `"力を授けてください"`, `"力を授けてください "`},
		{"duplicate name", `"力を授けてください"`, `"技を学ぶためのSPを"`},
		{"blank description", `"全オーブ"`, `""`},
		{"padded description", `"全オーブ"`, `" 全オーブ"`},
		{"missing amount", `, "amount": 40`, ``},
		{"zero amount", `"amount": 40`, `"amount": 0`},
		{"negative amount", `"amount": 40`, `"amount": -40`},
		{"amount on a wish without one", `"全オーブ"`, `"{amount}", "amount": 6`},
		{"amount not shown", `ステータス＋{amount}`, `ステータス＋40`},
		{"unknown placeholder", `ステータス＋{amount}`, `ステータス＋{amount}{unit}`},
		{"placeholder without amount", `"全オーブ"`, `"{amount}オーブ"`},
		{"amount not a multiple of 10,000", `"amount": 100000`, `"amount": 105000`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := string(defaultWishesData)
			if strings.Count(data, tc.old) != 1 {
				t.Fatalf("%q must occur once in the catalog", tc.old)
			}
			if _, err := loadWishCatalog([]byte(strings.Replace(data, tc.old, tc.new, 1))); err == nil {
				t.Fatal("invalid catalog accepted")
			}
		})
	}
	if _, err := loadWishCatalog(append(slices.Clone(defaultWishesData), "{}"...)); err == nil {
		t.Error("trailing content accepted")
	}
}
