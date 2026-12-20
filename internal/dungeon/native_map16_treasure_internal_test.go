package dungeon

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/runhost"
)

// noPockets serves empty inventories: a treasure claim that needs item 215 fails.
type noPockets struct{ runhost.Inventories }

func (noPockets) FindByCharacterID(context.Context, string) (coreinventory.Inventory, error) {
	return coreinventory.Inventory{}, nil
}

// map16Dig stands members (HP, max HP) on map16's (x, y) of variant and runs
// one さいくつ at site under rng, or the cell's event when site is empty.
func map16Dig(t *testing.T, variant, x, y int, site string, rng *seqDraws, hp ...[2]int) *Run {
	t.Helper()
	d := nativeMap16()
	s, r := adapterService(d), adapterRun(d, x, y, hp...)
	s.cfg.RNG, r.MapVariant = rng, variant
	var err error
	if site != "" {
		r.MapState = json.RawMessage(`{"site":"` + site + `"}`)
		_, err = s.mine(context.Background(), r, "a")
	} else {
		n := s.nativeStep(context.Background(), r, d, d.Variants[variant-1], corecharacter.Character{ID: "a"}, x, y)
		if err = n.floor.event(n.cell).action.apply(n); err == nil {
			err = s.applyStep(context.Background(), r, n)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Each map16 source feeds its event through the shared placement: draws reach
// the first and last tool and, one past the last, the weekday orb, which pins
// the table's length (map/16/1.cgi:34, _1.cgi:56, __2.cgi:38, __1.cgi:33).
// Chests key by the cell's symbol, so mining at __1's 9 keys 9. Job 78's retry
// there draws the floor's table: __data.cgi at v (__2.cgi:48), the mining table
// at a site.
func TestNativeMap16TreasureSources(t *testing.T) {
	for _, c := range []struct {
		name          string
		variant, x, y int
		site          string
		ends          [2]string
		n             int
		retry         treasureEvent
	}{
		{"main B", 1, 6, 8, "B", [2]string{"item-004", "item-252"}, 19, nm16MainTreasure},
		{"spring E", 2, 4, 3, "E", [2]string{"item-004", "item-254"}, 25, nm16SpringTreasure},
		{"__2 v", 3, 4, 8, "", [2]string{"item-004", "item-254"}, 20, nm16SpringTreasure},
		{"__1 H", 4, 3, 1, "H", [2]string{"item-107", "item-266"}, 10, nm16SealedTreasure},
		{"__1 9", 4, 3, 0, "H", [2]string{"item-107", "item-266"}, 10, nm16SealedTreasure},
	} {
		t.Run(c.name, func(t *testing.T) {
			cell := string(nativeMap16Floors[c.variant-1][c.y][c.x])
			var got [3]string
			for k, i := range []int{0, c.n - 1, c.n} {
				// Past nothing and the monster, the site kept; bonus roll, then Sunday: name, orb, tool kind, entry.
				r := map16Dig(t, c.variant, c.x, c.y, c.site, &seqDraws{ints: []int{0, 0, 0, 3, i}, floats: []float64{0.5, 0.5, 0.99}}, [2]int{100, 100})
				if len(r.Boxes) != 1 || r.Boxes[0].AllowanceKey != cell {
					t.Fatalf("chests keyed %s: %+v", cell, r.Boxes)
				}
				got[k] = r.Boxes[0].ItemID
			}
			if want := [3]string{c.ends[0], c.ends[1], "item-060"}; got != want {
				t.Fatalf("draws %v, want %v", got, want)
			}
			// The retry's last entry of its table pins which table it loaded.
			last := len(c.retry.pools[0].Items) - 1
			r := map16Dig(t, c.variant, c.x, c.y, c.site, &seqDraws{floats: []float64{0.5, 0.5, 0.99}}, [2]int{100, 100})
			s := adapterService(nativeMap16())
			s.cfg.RNG = &seqDraws{ints: []int{0, 0, 0, 3, last}}
			if err := s.treasureRetry(context.Background(), r, "a").Apply("job-78-entry-6"); err != nil {
				t.Fatal(err)
			}
			if len(r.Boxes) != 1 || r.Boxes[0].AllowanceKey != cell || r.Boxes[0].ItemID != c.retry.pools[0].Items[last] {
				t.Fatalf("retry: %+v", r.Boxes)
			}
		})
	}
}

// A mined treasure clears every member's allowance key, fallen included: a
// member who opened at the site opens a new chest without item 215, and the
// next chest of the same treasure needs it again. Nothing and monster outcomes
// keep the keys (1.cgi:68–83).
func TestNativeMap16MinedTreasureClearsAllowance(t *testing.T) {
	for _, c := range []struct {
		name    string
		floats  []float64
		cleared bool
	}{
		{"treasure", []float64{0.5, 0.5, 0.99}, true},
		{"nothing", []float64{0.1, 0.99}, false},
		{"monster", []float64{0.5, 0.1}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := nativeMap16()
			s, r := adapterService(d), adapterRun(d, 6, 8, [2]int{100, 100}, [2]int{100, 100}, [2]int{0, 100})
			s.cfg.RNG = &seqDraws{floats: c.floats}
			r.MapState = json.RawMessage(`{"site":"B"}`)
			r.Recipients = map[string]runhost.Recipient{"a": {TreasureKey: "B"}, "c": {TreasureKey: "B"}}
			if _, err := s.mine(context.Background(), r, "a"); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"a", "c"} {
				if got := r.Recipients[id].TreasureKey; (got == "") != c.cleared {
					t.Fatalf("%s: key %q", id, got)
				}
			}
			if !c.cleared {
				return
			}
			if len(r.Boxes) != 2 {
				t.Fatal("two living members", r.Boxes)
			}
			if _, _, err := r.ClaimChest(context.Background(), noPockets{}, "a", "box-1"); err != nil {
				t.Fatal("first chest after the clear", err)
			}
			if _, _, err := r.ClaimChest(context.Background(), noPockets{}, "a", "box-2"); !errors.Is(err, runhost.ErrTreasureLimitReached) {
				t.Fatal("second chest of the same treasure", err)
			}
		})
	}
}
