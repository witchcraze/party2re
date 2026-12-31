package runhost

import (
	"fmt"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
)

// BoxLook is one kind of closed chest: its name and its image's asset ID.
type BoxLook struct{ Name, Icon string }

// OrdinaryBoxes are add_treasure's chests (_npc_action.cgi:508–516).
var OrdinaryBoxes = []BoxLook{{"普通の宝箱", "mon_900"}, {"大きい宝箱", "mon_901"}, {"小さい宝箱", "mon_902"}, {"黒い宝箱", "mon_903"},
	{"青い宝箱", "mon_904"}, {"古い宝箱", "mon_905"}, {"丸い宝箱", "mon_906"}}

// FixedBoxes are add_fixed_treasure's chests (_npc_action.cgi:564–567).
var FixedBoxes = []BoxLook{{"煤けた宝箱", "mon_907"}, {"金の宝箱", "mon_908"}}

// TreasurePools are a stage's @treasures weapon, armor and tool tables.
type TreasurePools struct {
	Weapons []string
	Armors  []string
	Items   []string
}

// TreasureCount is add_treasure's chest count (_npc_action.cgi:499–505,519):
// a zero room count falls back to $#partys (total−1), a 1/5 roll runs for
// every actor and adds one with the treasure blessing, each fallen member
// removes one, and the loop 0..count is inclusive. total and fallen count
// @partys, fallen included.
func TreasureCount(count, total, fallen int, blessed bool, rng func(int) int) int {
	if count == 0 {
		count = total - 1
	}
	if rng(5) == 0 && blessed {
		count++
	}
	return max(count-fallen+1, 0)
}

// GenerateTreasureBoxes is add_treasure's chest draw: each chest first adds
// the weekday orb to the tool pool (so orbs accumulate), then picks weapon,
// armor or tool as 1/4, 1/4, 1/2, falling back to tools when the chosen pool
// is empty. An empty pool entry ("") yields an empty chest.
func GenerateTreasureBoxes(count int, pools TreasurePools, now time.Time, rng func(int) int) []TreasureBox {
	if count <= 0 {
		return nil
	}
	items := slices.Clone(pools.Items)
	boxes := make([]TreasureBox, count)
	for i := range count {
		look := OrdinaryBoxes[rng(len(OrdinaryBoxes))]
		items = append(items, dayOfWeekOrb(now, rng))
		pool := items
		switch v := rng(4) + 1; {
		case v == 1 && len(pools.Weapons) > 0:
			pool = pools.Weapons
		case v == 2 && len(pools.Armors) > 0:
			pool = pools.Armors
		}
		boxes[i] = TreasureBox{ID: fmt.Sprintf("box-%d", i+1), Name: BoxName(look.Name, i), Icon: look.Icon, ItemID: pool[rng(len(pool))]}
	}
	return boxes
}

// dayOfWeekOrb is the weekday orb (_npc_action.cgi:541–543) in JST server
// time: Sunday draws among item-060..065, Monday..Saturday are item-060..065.
func dayOfWeekOrb(t time.Time, rng func(int) int) string {
	wday := t.In(timer.JST).Weekday()
	if wday == time.Sunday {
		return fmt.Sprintf("item-%03d", 60+rng(6))
	}
	return fmt.Sprintf("item-%03d", 60+int(wday)-1)
}

// BoxName suffixes the i-th chest so equal names stay distinct.
func BoxName(base string, i int) string {
	suffix := rune('A' + (i % 26))
	if i >= 26 {
		suffix = rune('a' + ((i - 26) % 26))
	}
	return fmt.Sprintf("%s%c", base, suffix)
}
