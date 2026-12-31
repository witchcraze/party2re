// Package wallpaper holds the legacy wallpaper catalog that the Guild and Store
// features both charge from, so neither owns the other's prices.
package wallpaper

import (
	"cmp"
	"slices"
	"strings"
)

// Choice is one ＠かべがみ choice: its asset ID, the name typed for it and its price.
type Choice struct {
	Wallpaper string `json:"wallpaper"`
	Name      string `json:"name"`
	Price     int    `json:"price"`
}

// Choices lists the catalog cheapest first, as legacy does (join_guild.cgi:103–106, store.cgi:598–617).
var Choices = func() []Choice {
	out := make([]Choice, 0, len(Prices))
	for id, price := range Prices {
		out = append(out, Choice{id, Name(id), price})
	}
	slices.SortFunc(out, func(a, b Choice) int {
		return cmp.Or(cmp.Compare(a.Price, b.Price), strings.Compare(a.Wallpaper, b.Wallpaper))
	})
	return out
}()

// Name is what players call and type a wallpaper by, such as "farm" for bg_farm.
func Name(id string) string { return strings.TrimPrefix(id, "bg_") }

// Prices maps each wallpaper's asset ID to its price in Gold (_data.cgi:330–388).
var Prices = map[string]int{
	"bg_none":       0,
	"bg_farm":       1000,
	"bg_lot":        1000,
	"bg_sp_change":  1500,
	"bg_exile":      1500,
	"bg_depot":      1500,
	"bg_item":       2000,
	"bg_medal":      2000,
	"bg_bar":        2500,
	"bg_casino":     2500,
	"bg_goods":      2500,
	"bg_armor":      3000,
	"bg_job_change": 3000,
	"bg_park":       3500,
	"bg_auction":    4000,
	"bg_weapon":     5000,
	"bg_event":      5000,
	"bg_stage0":     6000,
	"bg_stage1":     6500,
	"bg_stage2":     7000,
	"bg_stage3":     7500,
	"bg_stage4":     8000,
	"bg_stage5":     8500,
	"bg_stage6":     9000,
	"bg_stage7":     9500,
	"bg_stage8":     10000,
	"bg_stage9":     10500,
	"bg_stage10":    11000,
	"bg_stage11":    11500,
	"bg_stage12":    12000,
	"bg_stage13":    12500,
	"bg_stage14":    13000,
	"bg_stage15":    20000,
	"bg_stage16":    22000,
	"bg_stage17":    24000,
	"bg_stage18":    25000,
	"bg_stage19":    30000,
	"bg_stage20":    50000,
	"bg_stage22":    10000,
	"bg_stage23":    10000,
	"bg_stage24":    10000,
	"bg_stage25":    10000,
	"bg_stage26_1":  10000,
	"bg_stage26_2":  10000,
	"bg_stage26_3":  10000,
	"bg_stage26_4":  10000,
	"bg_map1":       3000,
	"bg_map2":       4500,
	"bg_map3":       5000,
	"bg_map14":      10000,
}
