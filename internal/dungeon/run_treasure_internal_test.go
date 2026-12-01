package dungeon

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/runhost"
)

// seqDraws replays ints, then draws zero.
type seqDraws struct{ ints []int }

func (d *seqDraws) Intn(n int) int {
	if len(d.ints) == 0 {
		return 0
	}
	v := d.ints[0]
	d.ints = d.ints[1:]
	return v % n
}
func (d *seqDraws) IntN(n int) int   { return d.Intn(n) }
func (d *seqDraws) Float64() float64 { return 0 }

type blessing string

func (b blessing) GetActiveBlessing(context.Context, string) (string, error) { return string(b), nil }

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
	if err := s.move(context.Background(), r, "a", DirectionEast); err != nil {
		t.Fatal(err)
	}
	// Zero draws: stage 0, weapon kind, its first weapon.
	if len(r.Boxes) != 2 || r.Boxes[0].ItemID != "weapon-01" || r.Boxes[1].AllowanceKey != "2" {
		t.Fatal(r.Boxes)
	}
	if c := room.Choices(r, "a"); len(c) != 1 || c[0].Action != "chest" || room.Responds(r) {
		t.Fatal("choices", c)
	}
	if err := s.move(context.Background(), r, "a", DirectionWest); !errors.Is(err, ErrCombatActive) {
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
	s.cfg.Blessings = blessing("DROP")
	d := s.dungeons[r.Admission.StageID]
	n := s.nativeStep(r, d, d.Variants[0], corecharacter.Character{ID: "a", JobID: treasureJob}, 4, 0)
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
	// name, Sunday orb, tool kind (v=4), the first tool entry.
	s.cfg.RNG = &seqDraws{ints: []int{0, 0, 3, 0}}
	if err := s.placeTreasure(context.Background(), r, "a", src, 1); err != nil {
		t.Fatal(err)
	}
	if len(r.Boxes) != 1 || r.Boxes[0].ItemID != "" || r.Boxes[0].AllowanceKey != "2" {
		t.Fatal(r.Boxes)
	}
	s.cfg.RNG = &seqDraws{ints: []int{0, 0, 3, 1}}
	if err := s.placeTreasure(context.Background(), r, "a", src, 1); err != nil || r.Boxes[0].ItemID != "item-001" {
		t.Fatal(r.Boxes, err)
	}
}

// Unbound sources make chests nobody may open; destroying them is the only way on.
func TestRunUnboundTreasureCannotBeOpened(t *testing.T) {
	d := eventFloors()
	s := adapterService(d)
	r := adapterRun(d, 2, 0, [2]int{100, 100})
	if err := s.move(context.Background(), r, "a", DirectionEast); err != nil {
		t.Fatal(err)
	}
	if len(r.Boxes) != 1 || r.Boxes[0].AllowanceKey != "" || r.Boxes[0].ItemID != "" || (mapRoom{s: s}).Choices(r, "a") != nil {
		t.Fatal(r.Boxes)
	}
	room := s.treasureRetry(context.Background(), r, "a")
	if err := room.Validate("job-78-entry-6"); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatal("unbound retry", err)
	}
}

// Job 78's treasure retry replaces the chests from the same source; the
// actor's opened key still applies (_skill.cgi:6201–6212).
func TestRunTreasureRetryReplacesChests(t *testing.T) {
	s, r := map0Treasure([2]int{100, 100}, [2]int{100, 100})
	if err := s.move(context.Background(), r, "a", DirectionEast); err != nil {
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
	state      string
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
	{name: "map14 _P", d: nativeMap14(), variant: 2, cell: 'a', owned: [2]string{"weapon-18", "item-263"}},
	{name: "map14 _K", d: nativeMap14(), variant: 3, cell: 't', owned: [2]string{"weapon-22", "item-264"}},
	{name: "map14 _T", d: nativeMap14(), variant: 4, cell: 'k', owned: [2]string{"weapon-16", "item-263"}},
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
				n := s.nativeStep(r, c.d, c.d.Variants[c.variant-1], corecharacter.Character{ID: "a", JobID: treasureJob}, x, y)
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
// the weekday orb (map/11/1.cgi:34–36, _npc_action.cgi:543–549).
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
			if c.eventStage {
				want = &runhost.TreasurePools{}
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
