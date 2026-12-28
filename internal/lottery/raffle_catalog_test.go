package lottery

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
)

// Expected rows come from party2/lib/lot.cgi:25-71.
func TestRaffleRollsMatchLegacyTables(t *testing.T) {
	items, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		first, last                        int
		tier, color, colorName, item, name string
	}
	standard := []row{
		{1, 3, PrizeTier1st, "#FF3333", "赤", "item-030", "精霊の守り"},
		{4, 7, PrizeTier2nd, "#CC66FF", "紫", "item-033", "粘体の心"},
		{8, 13, PrizeTier3rd, "#FFFF00", "黄", "item-023", "小さなメダル"},
		{14, 19, PrizeTier4th, "#FF33FF", "桃", "item-016", "命の木の実"},
		{20, 24, PrizeTier4th, "#FF33FF", "桃", "item-017", "不思議な木の実"},
		{25, 29, PrizeTier4th, "#FF33FF", "桃", "item-018", "力の種"},
		{30, 34, PrizeTier4th, "#FF33FF", "桃", "item-019", "守りの種"},
		{35, 39, PrizeTier4th, "#FF33FF", "桃", "item-020", "素早さの種"},
		{40, 44, PrizeTier4th, "#FF33FF", "桃", "item-021", "スキルの種"},
		{45, 54, PrizeTier5th, "#6666FF", "青", "item-012", "祈りの指輪"},
		{55, 74, PrizeTier6th, "#33FF33", "緑", "item-125", "福袋"},
		{75, 999, PrizeTierMiss, "#FFFFFF", "白", "", "なし"},
	}
	special := []row{
		{3, 14, PrizeTier1st, "silver", "シルバー", "item-060", "シルバーオーブ"},
		{15, 29, PrizeTier2nd, "red", "レッド", "item-061", "レッドオーブ"},
		{30, 39, PrizeTier3rd, "blue", "ブルー", "item-062", "ブルーオーブ"},
		{40, 49, PrizeTier4th, "green", "グリーン", "item-063", "グリーンオーブ"},
		{50, 59, PrizeTier5th, "yellow", "イエロー", "item-064", "イエローオーブ"},
		{60, 69, PrizeTier6th, "purple", "パープル", "item-065", "パープルオーブ"},
		{70, 99, PrizeTierMiss, "white", "ホワイト", "", "なし"},
	}
	check := func(raffleType RaffleType, roll, wday, sub int, want row) {
		t.Helper()
		got := evaluateRaffleRoll(items, raffleType, roll, wday, sub)
		if got != (RafflePrize{Tier: want.tier, Name: want.name, Color: want.color, ColorName: want.colorName, ItemDefinitionID: want.item}) {
			t.Errorf("%s roll %d weekday %d sub-roll %d: got %+v, want %+v", raffleType, roll, wday, sub, got, want)
		}
	}
	for raffleType, rows := range map[RaffleType][]row{RaffleStandard: standard, RaffleSpecial: special} {
		for _, want := range rows {
			check(raffleType, want.first, 0, 0, want)
			check(raffleType, want.last, 0, 0, want)
		}
	}

	for wday, want := range []struct{ item, name string }{
		{"item-027", "賢者の悟り"}, {"item-035", "ドラゴンの心"}, {"item-036", "闇のロザリオ"}, {"item-088", "魔銃"},
		{"item-037", "走鳥の野菜"}, {"item-038", "幻獣の実"}, {"item-039", "ギャンブルハート"},
	} {
		check(RaffleStandard, 0, wday, 0, row{tier: PrizeTierGrand, color: "#FFCC33", colorName: "金", item: want.item, name: want.name})
	}
	for _, roll := range []int{0, 2} {
		check(RaffleSpecial, roll, 0, 0, row{tier: PrizeTierGrand, color: "gold", colorName: "ゴールド", item: "item-090", name: "水滴のピアス"})
		check(RaffleSpecial, roll, 0, 11, row{tier: PrizeTierGrand, color: "gold", colorName: "ゴールド", item: "item-142", name: "蝶の翅"})
	}
	materials := []string{"item-090", "item-091", "item-092", "item-093", "item-094", "item-095", "item-096", "item-097", "item-098", "item-099", "item-100", "item-142"}
	if got := raffleTables[RaffleSpecial].GrandPrizeIDs; !slices.Equal(got, materials) {
		t.Errorf("special grand prizes %q, want %q", got, materials)
	}

	for _, tc := range []struct {
		tickets, cost int
		raffleType    RaffleType
		maxRoll       int
	}{{299, 3, RaffleStandard, 1000}, {300, 300, RaffleSpecial, 100}} {
		if raffleType, cost, maxRoll := raffleMode(tc.tickets); raffleType != tc.raffleType || cost != tc.cost || maxRoll != tc.maxRoll {
			t.Errorf("%d tickets: got %s cost %d range %d, want %+v", tc.tickets, raffleType, cost, maxRoll, tc)
		}
	}
}

func TestStandardRaffleTableShowsEveryPrize(t *testing.T) {
	items, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for wday := range 7 {
		var shown []string
		for _, tier := range rafflePrizeTiers(items, RaffleStandard, wday) {
			shown = append(shown, fmt.Sprint(tier.Tier, tier.Color, tier.ColorName, tier.ItemDefinitionID))
		}
		var won []string
		for roll := range 75 {
			prize := evaluateRaffleRoll(items, RaffleStandard, roll, wday)
			if prize.Tier == PrizeTier4th { // shown as one seed row
				prize.ItemDefinitionID = ""
			}
			won = append(won, fmt.Sprint(prize.Tier, prize.Color, prize.ColorName, prize.ItemDefinitionID))
		}
		if won = slices.Compact(won); !slices.Equal(shown, won) {
			t.Errorf("weekday %d shows %q, rolls win %q", wday, shown, won)
		}
	}
}

func TestLoadRaffleTablesRejectsInvalidCatalogs(t *testing.T) {
	items, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	const (
		first = `{"upper_bound": 4, "tier": "1ST_PRIZE", "color": "#FF3333", "color_name": "赤", "item_definition_id": "item-030"}`
		miss  = `{"upper_bound": 1000, "tier": "MISS", "color": "#FFFFFF", "color_name": "白"}`
	)
	for _, tc := range []struct{ name, old, new string }{
		{"unknown field", `"upper_bound": 4,`, `"upper_bound": 4, "weight": 1,`},
		{"missing raffle", `"special"`, `"unused"`},
		{"six weekdays", `"item-027", `, ``},
		{"eight weekdays", `"item-027", `, `"item-027", "item-027", `},
		{"unknown grand prize", `"item-142"`, `"item-9999"`},
		{"zero bound", `"upper_bound": 1,`, `"upper_bound": 0,`},
		{"repeated bound", `"upper_bound": 4,`, `"upper_bound": 1,`},
		{"unknown tier", `"1ST_PRIZE", "color": "#FF3333"`, `"7TH_PRIZE", "color": "#FF3333"`},
		{"tier out of order", `"1ST_PRIZE", "color": "#FF3333"`, `"3RD_PRIZE", "color": "#FF3333"`},
		{"no miss", ",\n      " + miss, ``},
		{"miss before the last slot", first, `{"upper_bound": 4, "tier": "MISS", "color": "white", "color_name": "白"}`},
		{"blank color", `"#FF3333"`, `""`},
		{"blank color name", `"赤"`, `""`},
		{"repeated tier in another color", `"color": "#FF33FF", "color_name": "桃", "item_definition_id": "item-018"`, `"color": "#FF33FE", "color_name": "桃", "item_definition_id": "item-018"`},
		{"missing item", `, "item_definition_id": "item-030"`, ``},
		{"unknown item", `"item-030"`, `"item-9999"`},
		{"grand slot with an item", `"color_name": "金"`, `"color_name": "金", "item_definition_id": "item-027"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := string(defaultRafflePrizesData)
			if strings.Count(data, tc.old) != 1 {
				t.Fatalf("%q must occur once in the catalog", tc.old)
			}
			if _, err := loadRaffleTables([]byte(strings.Replace(data, tc.old, tc.new, 1)), items); err == nil {
				t.Fatal("invalid catalog accepted")
			}
		})
	}
	if _, err := loadRaffleTables(append(slices.Clone(defaultRafflePrizesData), "{}"...), items); err == nil {
		t.Error("trailing content accepted")
	}
}
