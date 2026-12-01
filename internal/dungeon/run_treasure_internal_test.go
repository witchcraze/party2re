package dungeon

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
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
	// stage 1, name, Sunday orb, tool kind (v=4), the first tool entry.
	s.cfg.RNG = &seqDraws{ints: []int{1, 0, 0, 3, 0}}
	src := nativeMap0().Variants[0].events['C'].action.(treasureEvent).source()
	if err := s.placeTreasure(context.Background(), r, "a", src, 1); err != nil {
		t.Fatal(err)
	}
	if len(r.Boxes) != 1 || r.Boxes[0].ItemID != "" || r.Boxes[0].AllowanceKey != "2" {
		t.Fatal(r.Boxes)
	}
	s.cfg.RNG = &seqDraws{ints: []int{1, 0, 0, 3, 1}}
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

// Both map3 sites draw one of stages 5–8 per generating step (map/3/1.cgi:32),
// keyed by their own symbol.
func TestRunMap3TreasureDrawsEachStage(t *testing.T) {
	d := nativeMap3()
	want := stageTreasures(5, 8)
	contents := []int{0, 0, 1, 0} // name, orb, armor kind, first armor
	for _, sym := range []string{"2", "3"} {
		src := d.Variants[0].events[sym[0]].action.(treasureEvent).source()
		if src.key != sym || !reflect.DeepEqual(src.pools, want) {
			t.Fatalf("site %s source %q with %d pools", sym, src.key, len(src.pools))
		}
		seen := map[string]bool{}
		for i := range want {
			s, r := adapterService(d), adapterRun(d, 0, 0, [2]int{100, 100})
			s.cfg.RNG = &seqDraws{ints: append([]int{i}, contents...)}
			if err := s.placeTreasure(context.Background(), r, "a", src, 1); err != nil {
				t.Fatal(err)
			}
			exp := runhost.GenerateTreasureBoxes(1, want[i], fixedClock{}.Now(), (&seqDraws{ints: slices.Clone(contents)}).Intn)
			if r.Boxes[0].ItemID != exp[0].ItemID || r.Boxes[0].AllowanceKey != sym {
				t.Fatalf("site %s stage %d: %+v, want item %q", sym, i+5, r.Boxes[0], exp[0].ItemID)
			}
			seen[exp[0].ItemID] = true
		}
		if len(seen) != len(want) {
			t.Fatalf("draws do not tell the stages apart: %v", seen)
		}
	}
}
