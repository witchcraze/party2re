package dungeon

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/runhost"
)

// seqDraws replays ints and floats, then draws zero.
type seqDraws struct {
	ints   []int
	floats []float64
}

func (d *seqDraws) Intn(n int) int {
	if len(d.ints) == 0 {
		return 0
	}
	v := d.ints[0]
	d.ints = d.ints[1:]
	return v % n
}
func (d *seqDraws) IntN(n int) int { return d.Intn(n) }
func (d *seqDraws) Float64() float64 {
	if len(d.floats) == 0 {
		return 0
	}
	v := d.floats[0]
	d.floats = d.floats[1:]
	return v
}

type blessing battle.Blessing

func (b blessing) GetActiveBlessing(context.Context, string) (battle.Blessing, error) {
	return battle.Blessing(b), nil
}

// map0Treasure places the party beside map0's chest on variant 1.
func map0Treasure(hp ...[2]int) (*RunService, *Run) {
	d := nativeMap0()
	return adapterService(d), adapterRun(d, 3, 0, hp...)
}

// Map0's treasure makes one chest per living member, each holding a hidden
// draw from the stage the request loads, keyed by the legacy symbol 2.
func TestRunMap0TreasureDrawsHiddenContents(t *testing.T) {
	s, r := map0Treasure([2]int{100, 100}, [2]int{100, 100}, [2]int{0, 100})
	room := mapRoom{s: s}
	if _, err := s.move(context.Background(), r, "a", DirectionEast); err != nil {
		t.Fatal(err)
	}
	// Zero draws: stage 0, weapon kind, its first weapon.
	if len(r.Boxes) != 2 || r.Boxes[0].ItemID != "weapon-01" || r.Boxes[1].AllowanceKey != "2" {
		t.Fatal(r.Boxes)
	}
	if c := room.Choices(r, "a"); len(c) != 1 || c[0].Action != "chest" || room.Responds(r) {
		t.Fatal("choices", c)
	}
	if _, err := s.move(context.Background(), r, "a", DirectionWest); !errors.Is(err, ErrCombatActive) {
		t.Fatal(err)
	}
	if obs := room.observe(r, "a").(RoomObservation); obs.Map == nil {
		t.Fatal("observation", obs)
	}
	// Opening the last chest frees movement.
	for i := range r.Boxes {
		r.Boxes[i].OpenedBy = "a"
	}
	if c := room.Choices(r, "a"); len(c) == 0 || c[0].Action == "chest" || !room.Responds(r) {
		t.Fatal("after opening", c)
	}
}

// Job 78 adds 1 + rand(2) and Blessing 4 adds one on a 1/5 roll (add_treasure).
func TestRunMap0TreasureCountWithJob78AndBlessing(t *testing.T) {
	s, r := map0Treasure([2]int{100, 100})
	s.cfg.Blessings = blessing(battle.BlessingTreasure)
	d := s.dungeons[r.Admission.StageID]
	n := s.nativeStep(context.Background(), r, d, d.Variants[0], corecharacter.Character{ID: "a", JobID: treasureJob}, 4, 0)
	if err := n.floor.event(n.cell).action.apply(n); err != nil {
		t.Fatal(err)
	}
	if err := s.applyStep(context.Background(), r, n); err != nil {
		t.Fatal(err)
	}
	if len(r.Boxes) != 3 {
		t.Fatal("1 living + 1 job 78 + 1 blessing", len(r.Boxes))
	}
}

// The pool is the request's stage draw (map/0/1.cgi:19–20); empty entries
// yield empty chests (stage/1.cgi @treasures).
func TestRunPlaceTreasurePicksStageAndKeepsEmptyEntries(t *testing.T) {
	s, r := map0Treasure([2]int{100, 100})
	src := *nativeMap0().Variants[0].events['C'].action.(treasureEvent).draw('C', &seqDraws{ints: []int{1}}) // stage 1
	// bonus roll (unblessed), name, Sunday orb, tool kind (v=4), the first tool entry.
	s.cfg.RNG = &seqDraws{ints: []int{0, 0, 0, 3, 0}}
	if err := s.placeTreasure(context.Background(), r, "a", src, 1); err != nil {
		t.Fatal(err)
	}
	if len(r.Boxes) != 1 || r.Boxes[0].ItemID != "" || r.Boxes[0].AllowanceKey != "2" {
		t.Fatal(r.Boxes)
	}
	s.cfg.RNG = &seqDraws{ints: []int{0, 0, 0, 3, 1}}
	if err := s.placeTreasure(context.Background(), r, "a", src, 1); err != nil || r.Boxes[0].ItemID != "item-001" {
		t.Fatal(r.Boxes, err)
	}
}

// Job 78's retry is gated on a cell without a treasure source.
func TestRunTreasureRetryNeedsACellSource(t *testing.T) {
	d := eventFloors()
	s := adapterService(d)
	r := adapterRun(d, 1, 0, [2]int{100, 100}) // the trap
	if err := s.treasureRetry(context.Background(), r, "a").Validate("job-78-entry-6"); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatal("retry without a source", err)
	}
}

// Job 78's treasure retry replaces the chests from the same source; the
// actor's opened key still applies (_skill.cgi:6201–6212).
func TestRunTreasureRetryReplacesChests(t *testing.T) {
	s, r := map0Treasure([2]int{100, 100}, [2]int{100, 100})
	if _, err := s.move(context.Background(), r, "a", DirectionEast); err != nil {
		t.Fatal(err)
	}
	r.Boxes[0].OpenedBy = "a"
	room := s.treasureRetry(context.Background(), r, "a")
	if err := room.Validate("job-78-entry-2"); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatal(err)
	}
	if err := room.Apply("job-78-entry-6"); err != nil {
		t.Fatal(err)
	}
	if len(r.Boxes) != 2 || slices.ContainsFunc(r.Boxes, func(b runhost.TreasureBox) bool { return !b.IsUnopened() || b.AllowanceKey != "2" }) {
		t.Fatal(r.Boxes)
	}
}

// treasureSite is one restored map's treasure cell and the @treasures tables
// its request loads: stage tables, or a map-owned table told apart by its
// first weapon and last tool.
type treasureSite struct {
	name       string
	d          Dungeon
	variant    int
	cell       byte
	stages     [2]int
	owned      [2]string
	eventStage bool
	retryOwned [2]string // the owned table a later request loads instead
	state      string
	consumed   []string
}

var treasureSites = []treasureSite{
	{name: "map1", d: nativeMap1(), variant: 1, cell: '2', stages: [2]int{2, 2}},
	{name: "map2 vault", d: nativeMap2(), variant: 9, cell: '3', stages: [2]int{3, 6}},
	{name: "map3", d: nativeMap3(), variant: 1, cell: '3', stages: [2]int{5, 8}},
	{name: "map4", d: nativeMap4(), variant: 1, cell: '2', stages: [2]int{4, 8}},
	{name: "map5", d: nativeMap5(), variant: 1, cell: '2', stages: [2]int{5, 8}},
	{name: "map6", d: nativeMap6(), variant: 1, cell: '2', stages: [2]int{7, 11}},
	{name: "map6 choice", d: nativeMap6(), variant: 2, cell: 'A', stages: [2]int{7, 11}},
	{name: "map7", d: nativeMap7(), variant: 1, cell: '2', stages: [2]int{8, 11}},
	{name: "map8", d: nativeMap8(), variant: 1, cell: '2', stages: [2]int{10, 14}},
	{name: "map9 sealed", d: nativeMap9(), variant: 1, cell: '2', owned: [2]string{"weapon-18", "item-107"}},
	{name: "map10 sealed", d: nativeMap10(), variant: 3, cell: '2', owned: [2]string{"weapon-20", "item-109"}},
	{name: "map11", d: nativeMap11(), variant: 1, cell: '4', stages: [2]int{13, 21}, eventStage: true},
	{name: "map12", d: nativeMap12(), variant: 1, cell: '4', stages: [2]int{14, 21}, eventStage: true},
	{name: "map13 normal", d: nativeMap13(), variant: 2, cell: 'h', owned: [2]string{"weapon-30", "item-266"}, state: `{"channels":15}`},
	{name: "map13 EX", d: nativeMap13(), variant: 3, cell: 'b', owned: [2]string{"weapon-30", "item-268"}},
	{name: "map14 _P", d: nativeMap14(), variant: 2, cell: 'a', owned: [2]string{"weapon-18", "item-263"}},
	{name: "map14 _K", d: nativeMap14(), variant: 3, cell: 't', owned: [2]string{"weapon-22", "item-264"}},
	{name: "map14 _T", d: nativeMap14(), variant: 4, cell: 'k', owned: [2]string{"weapon-16", "item-263"}},
	{name: "map15 _1", d: nativeMap15(), variant: 2, cell: 'a', owned: [2]string{"weapon-24", "item-264"}},
	{name: "map15 _2", d: nativeMap15(), variant: 3, cell: 'z', owned: [2]string{"weapon-18", "item-107"}, retryOwned: [2]string{"weapon-24", "item-264"}},
	{name: "map15 _2 live", d: nativeMap15(), variant: 3, cell: 'k', owned: [2]string{"weapon-18", "item-107"}, retryOwned: [2]string{"weapon-24", "item-264"}},
	{name: "map15 __1 w", d: nativeMap15(), variant: 4, cell: 'w', owned: [2]string{"weapon-24", "item-265"}},
	{name: "map15 __1 v", d: nativeMap15(), variant: 4, cell: 'v', owned: [2]string{"weapon-24", "item-265"}},
	{name: "map17 pair", d: nativeMap17(), variant: 2, cell: 'j', owned: [2]string{"weapon-13", "item-252"}},
	{name: "map17 __1", d: nativeMap17(), variant: 5, cell: 'E', owned: [2]string{"weapon-30", "item-265"}},
	{name: "map17 __1 vault", d: nativeMap17(), variant: 5, cell: 'M', owned: [2]string{"weapon-30", "item-265"}, consumed: []string{"j", "k"}},
}

// run places a fresh party of one on the site's cell.
func (c treasureSite) run(t *testing.T) (*RunService, *Run, int, int) {
	t.Helper()
	floor := c.d.Variants[c.variant-1]
	for y, row := range floor.Grid {
		if x := strings.IndexByte(row, c.cell); x >= 0 {
			s, r := adapterService(c.d), adapterRun(c.d, x, y, [2]int{100, 100})
			r.MapVariant = c.variant
			if c.state != "" {
				r.MapState = json.RawMessage(c.state)
			}
			r.ConsumedEvents = c.consumed
			return s, r, x, y
		}
	}
	t.Fatalf("%s: no cell %c", c.name, c.cell)
	return nil, nil, 0, 0
}

// checkPools reports whether pools are the site's i-th stage table, or its owned table.
func (c treasureSite) checkPools(t *testing.T, pools *runhost.TreasurePools, i int) {
	t.Helper()
	if c.owned[0] != "" {
		if pools == nil || pools.Weapons[0] != c.owned[0] || pools.Items[len(pools.Items)-1] != c.owned[1] {
			t.Fatalf("%s: owned table %+v", c.name, pools)
		}
		return
	}
	if want := stageTreasures(c.stages[0]+i, c.stages[0]+i); pools == nil || !reflect.DeepEqual(*pools, want[0]) {
		t.Fatalf("%s: not stage %d", c.name, c.stages[0]+i)
	}
}

// Every restored map's treasure event loads its legacy source, drawing the
// stage before job 78's extra chest draw (vs_dungeon.cgi:130–133). Draws reach
// both ends of each stage range, and the chests key by the cell's symbol.
func TestRunMapTreasureSourcesReachEveryStage(t *testing.T) {
	for _, c := range treasureSites {
		t.Run(c.name, func(t *testing.T) {
			last := c.stages[1] - c.stages[0]
			for _, i := range []int{0, last} {
				s, r, x, y := c.run(t)
				// The stage, then job 78's 1 + rand(2) = 2; the rest draws zero.
				s.cfg.RNG = &seqDraws{ints: []int{i, 1}}
				if last == 0 {
					s.cfg.RNG = &seqDraws{ints: []int{1}}
				}
				n := s.nativeStep(context.Background(), r, c.d, c.d.Variants[c.variant-1], corecharacter.Character{ID: "a", JobID: treasureJob}, x, y)
				if err := n.floor.event(n.cell).action.apply(n); err != nil {
					t.Fatal(err)
				}
				if n.treasure == nil {
					t.Fatal("unbound")
				}
				c.checkPools(t, n.treasure.pools, i)
				if err := s.applyStep(context.Background(), r, n); err != nil {
					t.Fatal(err)
				}
				if len(r.Boxes) != 3 || r.Boxes[2].AllowanceKey != string(c.cell) || r.Boxes[2].ItemID == "" {
					t.Fatalf("1 living + 2 for job 78 keyed %c: %+v", c.cell, r.Boxes)
				}
			}
		})
	}
}

// Job 78's retry loads the cell's source through any wrapping event. Maps 11
// and 12 load their stage inside the event, so the retry's request has only
// the weekday orb (map/11/1.cgi:34–36, _npc_action.cgi:543–549); map15's _2
// has the floor's __data.cgi table (_2.cgi:41,59–65).
func TestRunTreasureRetryLoadsTheCellSource(t *testing.T) {
	for _, c := range treasureSites {
		t.Run(c.name, func(t *testing.T) {
			s, r, _, _ := c.run(t)
			s.cfg.RNG = &seqDraws{ints: []int{c.stages[1] - c.stages[0]}}
			if err := s.treasureRetry(context.Background(), r, "a").Apply("job-78-entry-6"); err != nil {
				t.Fatal(err)
			}
			if len(r.Boxes) != 1 || r.Boxes[0].AllowanceKey != string(c.cell) {
				t.Fatal(r.Boxes)
			}
			ev, _ := c.d.Variants[c.variant-1].event(c.cell).action.(treasureHolder).treasure()
			want := ev.draw(c.cell, &seqDraws{ints: []int{c.stages[1] - c.stages[0]}}).pools
			switch {
			case c.eventStage:
				want = &runhost.TreasurePools{}
			case c.retryOwned[0] != "":
				want = ev.retry(c.cell, &seqDraws{}).pools
				treasureSite{name: c.name, owned: c.retryOwned}.checkPools(t, want, 0)
			}
			c.checkPoolsOrOrb(t, *want, r.Boxes[0].ItemID)
		})
	}
}

// checkPoolsOrOrb reports whether item is drawn from pools or the weekday orb.
func (c treasureSite) checkPoolsOrOrb(t *testing.T, pools runhost.TreasurePools, item string) {
	t.Helper()
	all := slices.Concat(pools.Weapons, pools.Armors, pools.Items)
	if !slices.Contains(all, item) && !(item >= "item-060" && item <= "item-065") {
		t.Fatalf("%s: retry chest %q outside its source", c.name, item)
	}
	if c.eventStage && len(all) != 0 {
		t.Fatalf("%s: retry loaded a table", c.name)
	}
}

// Every bound table names catalog items; stage tables may hold empty entries
// (stage/1.cgi @treasures).
func TestRunMapTreasureSourcesNameCatalogItems(t *testing.T) {
	catalog, err := item.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range treasureSites {
		ev, _ := c.d.Variants[c.variant-1].event(c.cell).action.(treasureHolder).treasure()
		for _, p := range ev.pools {
			for _, id := range slices.Concat(p.Weapons, p.Armors, p.Items) {
				if _, err := catalog.FindByID(id); id != "" && err != nil {
					t.Errorf("%s: %s: %v", c.name, id, err)
				}
			}
		}
	}
}

// Legacy list notation expands ranges in order and keeps repeated entries.
func TestLegacyTreasuresNotation(t *testing.T) {
	got := legacyTreasures("8..10", "3", "40,40,104..105")
	want := []runhost.TreasurePools{{Weapons: []string{"weapon-08", "weapon-09", "weapon-10"}, Armors: []string{"armor-03"}, Items: []string{"item-040", "item-040", "item-104", "item-105"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}

// Map-owned tables of maps 15, 16 and 17 draw both ends of each category, and
// a repeated tool is drawn once per entry (map/15/__data.cgi:2–6, _data.cgi:2–6,
// _2.cgi:59–65; map/16/_data.cgi:2–6, __data.cgi:2–6, __2.cgi:156–163,
// ___data.cgi:2–6, whose weapon and armor lists are empty; map/17/__data.cgi:2–6,
// ___data.cgi:2–6).
func TestMapOwnedTreasureTablesDrawEveryEnd(t *testing.T) {
	monday := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC) // the orb takes no draw
	draw := func(pools runhost.TreasurePools, kind, i int) string {
		return runhost.GenerateTreasureBoxes(1, pools, monday, (&seqDraws{ints: []int{0, kind, i}}).Intn)[0].ItemID
	}
	for _, c := range []struct {
		name    string
		pools   runhost.TreasurePools
		ends    [3][2]string
		weights map[string]int
	}{
		{"map15 __data", nm15DataTreasures[0], [3][2]string{{"weapon-24", "weapon-37"}, {"armor-26", "armor-38"}, {"item-087", "item-264"}}, nil},
		{"map15 _2", nm15SouthTreasure.pools[0], [3][2]string{{"weapon-18", "weapon-37"}, {"armor-18", "armor-38"}, {"item-004", "item-107"}}, map[string]int{"item-040": 2, "item-038": 1, "item-057": 1}},
		{"map15 _data", nm15FinalTreasure.pools[0], [3][2]string{{"weapon-24", "weapon-37"}, {"armor-26", "armor-38"}, {"item-104", "item-265"}}, nil},
		{"map17 __data", nm17OuterTreasure.pools[0], [3][2]string{{"weapon-13", "weapon-35"}, {"armor-16", "armor-38"}, {"item-260", "item-252"}}, nil},
		{"map17 ___data", nm17RoomTreasure.pools[0], [3][2]string{{"weapon-30", "weapon-35"}, {"armor-35", "armor-38"}, {"item-260", "item-265"}}, map[string]int{"item-258": 4, "item-259": 4, "item-260": 2, "item-261": 2, "item-249": 1}},
		{"map16 _data", nm16MainTreasure.pools[0], [3][2]string{2: {"item-004", "item-252"}}, map[string]int{"item-004": 3, "item-080": 3, "item-251": 2}},
		{"map16 __data", nm16SpringTreasure.pools[0], [3][2]string{2: {"item-004", "item-254"}}, map[string]int{"item-004": 2, "item-134": 1, "item-152": 1, "item-156": 1, "item-254": 2}},
		{"map16 __2", nm16GateTreasure.pools[0], [3][2]string{2: {"item-004", "item-254"}}, map[string]int{"item-004": 1, "item-155": 1, "item-253": 2}},
		{"map16 ___data", nm16SealedTreasure.pools[0], [3][2]string{2: {"item-107", "item-266"}}, map[string]int{"item-107": 2, "item-207": 1, "item-255": 2, "item-266": 1}},
	} {
		for k, list := range [][]string{c.pools.Weapons, c.pools.Armors, c.pools.Items} {
			if len(list) == 0 {
				if c.ends[k] != ([2]string{}) {
					t.Errorf("%s kind %d: empty, want ends %v", c.name, k, c.ends[k])
				}
				continue
			}
			kind := []int{0, 1, 3}[k] // 1 + rand(4): weapon, armor, tool
			if got := [2]string{draw(c.pools, kind, 0), draw(c.pools, kind, len(list)-1)}; got != c.ends[k] {
				t.Errorf("%s kind %d: ends %v want %v", c.name, k, got, c.ends[k])
			}
		}
		counts := map[string]int{}
		for i := range len(c.pools.Items) {
			counts[draw(c.pools, 3, i)]++
		}
		for id, want := range c.weights {
			if counts[id] != want {
				t.Errorf("%s: %s drawn %d of %d, want %d", c.name, id, counts[id], len(c.pools.Items), want)
			}
		}
	}
}

// Map15's __1 z holds @fixed_treasures' item 265, map16's __1 9 item 266 and
// map13's EX h item 268 in every chest, fallen members included, keyed by the
// symbol. Job 78's retry there is an ordinary _add_treasure from the floor's
// table (_npc_action.cgi:555–598, _skill.cgi:6201–6212; map/15/_data.cgi,
// map/16/___data.cgi:8, map/13/_data_EX.cgi).
func TestNativeFixedTreasureHoldsItsItem(t *testing.T) {
	for _, c := range []struct {
		d       Dungeon
		variant int
		x, y    int
		cell    byte
		item    string
		retry   treasureEvent
	}{
		{nativeMap15(), 4, 2, 1, 'z', "item-265", nm15FinalTreasure},
		{nativeMap16(), 4, 3, 0, '9', "item-266", nm16SealedTreasure},
		{nativeMap13(), 3, 4, 0, 'h', "item-268", nm13EXTreasure},
	} {
		t.Run(c.d.ID, func(t *testing.T) { checkFixedTreasure(t, c.d, c.variant, c.x, c.y, c.cell, c.item, c.retry) })
	}
}

func checkFixedTreasure(t *testing.T, d Dungeon, variant, x, y int, cell byte, item string, retry treasureEvent) {
	s := adapterService(d)
	s.cfg.Blessings = blessing(battle.BlessingTreasure)
	var r *Run
	place := func(ev nativeEvent, item, key string) {
		t.Helper()
		r = adapterRun(d, x, y, [2]int{100, 100}, [2]int{0, 100})
		r.MapVariant = variant
		n := s.nativeStep(context.Background(), r, d, d.Variants[variant-1], corecharacter.Character{ID: "a", JobID: treasureJob}, x, y)
		if err := ev.apply(n); err != nil {
			t.Fatal(err)
		}
		if err := s.applyStep(context.Background(), r, n); err != nil {
			t.Fatal(err)
		}
		if len(r.Boxes) != 2 || slices.ContainsFunc(r.Boxes, func(b runhost.TreasureBox) bool {
			return b.ItemID != item || !b.Fixed || b.AllowanceKey != key || !slices.ContainsFunc(fixedBoxNames, func(name string) bool { return strings.HasPrefix(b.Name, name) })
		}) {
			t.Fatal("fixed chests", r.Boxes)
		}
	}
	place(d.Variants[variant-1].event(cell).action, item, string(cell))
	if err := s.treasureRetry(context.Background(), r, "a").Apply("job-78-entry-6"); err != nil {
		t.Fatal(err)
	}
	if len(r.Boxes) == 0 || r.Boxes[0].Fixed || r.Boxes[0].AllowanceKey != string(cell) {
		t.Fatal("retry chests", r.Boxes)
	}
	treasureSite{name: d.ID}.checkPoolsOrOrb(t, retry.pools[0], r.Boxes[0].ItemID)
}

// Map17's switch drops a treasure from __data.cgi on its last branch, and job
// 78's retry there reloads that table (1.cgi:77–98).
func TestNativeMap17SwitchTreasureDrawsOuterTable(t *testing.T) {
	c := treasureSite{name: "map17 switch", d: nativeMap17(), variant: 1, cell: '7', owned: [2]string{"weapon-13", "item-252"}}
	s, r, x, y := c.run(t)
	n := s.nativeStep(context.Background(), r, c.d, c.d.Variants[0], corecharacter.Character{ID: "a"}, x, y)
	n.rng = &seqDraws{floats: []float64{0.5, 0.5, 0.5}} // past nothing, raise and warp
	if err := n.floor.event(n.cell).action.apply(n); err != nil {
		t.Fatal(err)
	}
	if n.treasure == nil {
		t.Fatal("unbound")
	}
	c.checkPools(t, n.treasure.pools, 0)
	if err := s.applyStep(context.Background(), r, n); err != nil {
		t.Fatal(err)
	}
	if len(r.Boxes) != 1 || r.Boxes[0].AllowanceKey != "7" || r.Boxes[0].ItemID == "" {
		t.Fatal("switch chest", r.Boxes)
	}
	if err := s.treasureRetry(context.Background(), r, "a").Apply("job-78-entry-6"); err != nil {
		t.Fatal(err)
	}
	c.checkPoolsOrOrb(t, nm17OuterTreasure.pools[0], r.Boxes[0].ItemID)
}

type errBlessing struct{ err error }

func (b errBlessing) GetActiveBlessing(context.Context, string) (battle.Blessing, error) {
	return battle.BlessingNone, b.err
}

type recordingDraws struct {
	ints  []int
	calls []int
}

func (d *recordingDraws) Intn(n int) int {
	d.calls = append(d.calls, n)
	if len(d.ints) == 0 {
		return 0
	}
	v := d.ints[0]
	d.ints = d.ints[1:]
	return v % n
}
func (d *recordingDraws) IntN(n int) int   { return d.Intn(n) }
func (d *recordingDraws) Float64() float64 { return 0 }

func TestRunPlaceTreasureBonusDrawOrderAndExemptions(t *testing.T) {
	t.Run("ordinary unblessed consumes bonus draw before box selection", func(t *testing.T) {
		s, r := map0Treasure([2]int{100, 100})
		pools := runhost.TreasurePools{Items: []string{"item-001"}}
		draws := &recordingDraws{ints: []int{0, 1, 0, 2, 0}}
		s.cfg.RNG = draws
		if err := s.placeTreasure(context.Background(), r, "a", nativeTreasure{key: "2", pools: &pools}, 1); err != nil {
			t.Fatal(err)
		}
		if len(r.Boxes) != 1 || r.Boxes[0].Name != "大きい宝箱A" || r.Boxes[0].ItemID != "item-001" {
			t.Fatalf("boxes = %+v", r.Boxes)
		}
		if !slices.Equal(draws.calls, []int{5, 7, 6, 4, 2}) {
			t.Fatalf("calls = %v, want [5 7 6 4 2]", draws.calls)
		}
	})

	t.Run("fixed treasure skips bonus draw and blessing lookup", func(t *testing.T) {
		s, r := map0Treasure([2]int{100, 100})
		s.cfg.Blessings = errBlessing{err: errors.New("should not read blessing")}
		draws := &recordingDraws{ints: []int{1}}
		s.cfg.RNG = draws
		if err := s.placeTreasure(context.Background(), r, "a", nativeTreasure{key: "z", fixed: true, item: "item-265"}, 1); err != nil {
			t.Fatal(err)
		}
		if len(r.Boxes) != 1 || r.Boxes[0].Name != "金の宝箱A" || r.Boxes[0].ItemID != "item-265" || !r.Boxes[0].Fixed {
			t.Fatalf("boxes = %+v", r.Boxes)
		}
		if !slices.Equal(draws.calls, []int{2}) {
			t.Fatalf("calls = %v, want [2]", draws.calls)
		}
	})

	t.Run("blessing lookup error aborts before drawing", func(t *testing.T) {
		wantErr := errors.New("blessing read failure")
		s, r := map0Treasure([2]int{100, 100})
		s.cfg.Blessings = errBlessing{err: wantErr}
		pools := runhost.TreasurePools{Items: []string{"item-001"}}
		draws := &recordingDraws{}
		s.cfg.RNG = draws
		if err := s.placeTreasure(context.Background(), r, "a", nativeTreasure{key: "2", pools: &pools}, 1); !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
		if len(r.Boxes) != 0 || len(draws.calls) != 0 {
			t.Fatalf("boxes = %+v, calls = %v", r.Boxes, draws.calls)
		}
	})
}
