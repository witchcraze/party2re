package dungeon_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/dungeon"
)

// Sealed floors of map16: __2 (variant 3) lands at (4,5) above V (4,7), v
// (4,8) and z (1,8); __1 (variant 4) lands at (1,8) west of Q (4,8), with
// Z (3,5), h (3,2), H (3,1) and 9 (3,0) up column 3.

var map16AllKinds = []string{"i", "j", "k", "l", "m", "n"}

// map16Step moves the leader with scripted draws, then clears whatever the
// event spawned or left, as its resolution would.
func (f *nativeFixture) map16Step(t *testing.T, dir dungeon.Direction, floats []float64, ints []int) {
	t.Helper()
	f.rng.floats, f.rng.ints = floats, ints
	f.moveOK(t, dir)
	f.clearEncounter()
}

// Each sealed floor is fully reachable from its landing.
func TestNativeMap16_SealedLayout(t *testing.T) {
	d := dungeon.NativeMap16()
	for _, c := range []struct{ variant, x, y int }{{3, 4, 5}, {4, 1, 8}} {
		fl := d.Variants[c.variant-1]
		fl.StartX, fl.StartY = c.x, c.y
		seen := reachable(fl, true)
		for y, row := range fl.Grid {
			for x := range len(row) {
				if row[x] != '1' && !seen[[2]int{x, y}] {
					t.Fatalf("floor %d (%d,%d) %q unreachable", c.variant, x, y, row[x])
				}
			}
		}
	}
	if d.Variants[3].Name != "封印結界" || !d.Once {
		t.Fatalf("__1 name %q, once %v", d.Variants[3].Name, d.Once)
	}
}

// _1's 2 always refills the springs and leads to __2 at the same coordinate,
// dispatching nothing on landing (_1.cgi:36).
func TestNativeMap16_SpringStairs(t *testing.T) {
	f := newMap16Fixture(t, "down", map16Monday)
	f.setFloor(2, 4, 6)
	f.setMap16State(t, map16State{SpringUsed: true}, 6)
	f.moveOK(t, dungeon.DirectionNorth)
	if f.run.MapVariant != 3 || f.run.PosX != 4 || f.run.PosY != 5 || f.run.Round != 7 || f.run.RoundLimit != 150 || len(f.run.Enemies) != 0 || f.map16State(t).SpringUsed {
		t.Fatalf("stairs: %+v state %s", f.run, f.run.MapState)
	}
}

// V fires once: six recorded kinds spawn the final demon and open z; fewer,
// including none after a Sunday 0, spawn the ghost knights (__2.cgi:37).
func TestNativeMap16_Gate(t *testing.T) {
	for _, tc := range []struct {
		name  string
		kinds []string
		want  []string
		gate  bool
	}{
		{"six kinds", map16AllKinds, []string{"nm16-morion-demon"}, true},
		{"five kinds", map16AllKinds[:5], []string{"nm16-ghost-swordsman-A", "nm16-gate-cavalier", "nm16-ghost-swordsman-B"}, false},
		{"no kind", nil, []string{"nm16-ghost-swordsman-A", "nm16-gate-cavalier", "nm16-ghost-swordsman-B"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newMap16Fixture(t, "gate", map16Monday)
			f.setFloor(3, 4, 6)
			f.setMap16State(t, map16State{Kinds: tc.kinds}, 5)
			f.moveOK(t, dungeon.DirectionSouth)
			if ids := f.spawnedIDs(); !slices.Equal(ids, tc.want) || !slices.Contains(f.run.ConsumedEvents, "V") || f.map16State(t).Gate != tc.gate {
				t.Fatalf("V: enemies %v consumed %v state %s", ids, f.run.ConsumedEvents, f.run.MapState)
			}
			f.clearEncounter()
			f.setFloor(3, 4, 6)
			if f.moveOK(t, dungeon.DirectionSouth); len(f.run.Enemies) != 0 || f.map16State(t).Gate != tc.gate {
				t.Fatalf("spent V: %+v", f.run)
			}
		})
	}
}

// The gate demon and ghost knights carry their source blocks (__2.cgi:50–154).
func TestNativeMap16_GateVectors(t *testing.T) {
	f := newMap16Fixture(t, "vec", map16Monday)
	f.setFloor(3, 4, 6)
	f.setMap16State(t, map16State{Kinds: map16AllKinds}, 5)
	f.moveOK(t, dungeon.DirectionSouth)
	demon := f.member(t, f.run.Enemies[0])
	if demon.Name != "モリオンデーモン" || demon.Jobs.JobID != "job-20" || demon.Jobs.OldJobID != "job-19" || demon.Hit != 95 || demon.Temporary == "" ||
		demon.CrystalReward != 9 || demon.NPCLoadout == nil || demon.NPCLoadout.Gems != [3]string{"gem_secret_art_sky", "gem_inflict_seal_magic"} {
		t.Fatalf("demon %+v", demon)
	}
	g := newMap16Fixture(t, "vec", map16Monday)
	g.setFloor(3, 4, 6)
	g.moveOK(t, dungeon.DirectionSouth)
	ghost, cavalier := g.member(t, g.run.Enemies[0]), g.member(t, g.run.Enemies[1])
	if ghost.Name != "亡霊剣士A" || ghost.Jobs.JobID != "job-02" || ghost.Hit != 150 || ghost.CrystalReward != 2 || len(ghost.ItemDefinitionIDs) != 0 ||
		cavalier.Jobs.JobID != "job-23" || cavalier.Jobs.SP != 140 || cavalier.Jobs.OldSP != 300 || cavalier.CrystalReward != 5 {
		t.Fatalf("ghost %+v cavalier %+v", ghost, cavalier)
	}
	if b := g.member(t, g.run.Enemies[2]); !slices.Equal(b.ItemDefinitionIDs, []string{"item-158"}) {
		t.Fatalf("ghost B items %v", b.ItemDefinitionIDs)
	}
}

// Closed z does nothing; open z moves to __1 (1,8), keeps the round count and
// installs sealed, dispatching nothing on landing (__2.cgi:39–45).
func TestNativeMap16_Seal(t *testing.T) {
	f := newMap16Fixture(t, "seal", map16Monday)
	f.setFloor(3, 2, 8)
	f.setMap16State(t, map16State{}, 9)
	if f.moveOK(t, dungeon.DirectionWest); f.run.MapVariant != 3 || f.run.PosX != 1 || f.run.Round != 10 || f.run.Battle.Fields.Default != "" {
		t.Fatalf("closed z: %+v", f.run)
	}
	f.setFloor(3, 2, 8)
	f.setMap16State(t, map16State{Gate: true}, 10)
	f.moveOK(t, dungeon.DirectionWest)
	if f.run.MapVariant != 4 || f.run.PosX != 1 || f.run.PosY != 8 || f.run.Round != 11 || f.run.RoundLimit != 150 || f.run.Battle.Fields.Default != "sealed" || len(f.run.Enemies) != 0 {
		t.Fatalf("open z: %+v fields %+v", f.run, f.run.Battle.Fields)
	}
}

// Q heals HP and MP once with base 300 (__1.cgi:30).
func TestNativeMap16_Circle(t *testing.T) {
	f := newNativeFixture(t, map16Hero("lead"), withMaps(dungeon.NativeMap16()))
	f.chars.chars["ally"] = map16Hero("ally")
	f.startNativeParty(t, dungeon.NativeMap16ID, 1, 3, 6)
	f.setFloor(4, 3, 8)
	f.setVitality(t, "ally", 1, 0)
	f.moveOK(t, dungeon.DirectionEast)
	if a := f.member(t, "ally"); a.HP <= 1 || a.MP == 0 || !slices.Contains(f.run.ConsumedEvents, "Q") {
		t.Fatalf("Q: ally %d/%d consumed %v", a.HP, a.MP, f.run.ConsumedEvents)
	}
	f.setVitality(t, "ally", 1, 0)
	f.setFloor(4, 3, 8)
	if f.moveOK(t, dungeon.DirectionEast); f.member(t, "ally").HP != 1 || f.rng.calls() != 0 {
		t.Fatalf("spent Q healed: %d draws", f.rng.calls())
	}
}

// Z fires once: sealed before ___data.cgi's group, then the special boss
// field (__1.cgi:29).
func TestNativeMap16_SealBoss(t *testing.T) {
	f := newMap16Fixture(t, "z", map16Monday)
	f.setFloor(4, 3, 6)
	f.moveOK(t, dungeon.DirectionNorth)
	if ids := f.spawnedIDs(); !slices.Equal(ids, []string{"nm16-evil-hydra-A", "nm16-demons-hydra", "nm16-evil-hydra-B"}) || !slices.Contains(f.run.ConsumedEvents, "Z") {
		t.Fatalf("Z: enemies %v consumed %v", ids, f.run.ConsumedEvents)
	}
	if fl := f.run.Battle.Fields; fl.Default != "sealed" || !f.run.Battle.SpecialBossField {
		t.Fatalf("fields %+v special %v", fl, f.run.Battle.SpecialBossField)
	}
	small, big := f.member(t, f.run.Enemies[0]), f.member(t, f.run.Enemies[1])
	// The small hydras repeat sp; the later 9 wins (___data.cgi:22–25).
	if small.Jobs.JobID != "job-504" || small.Jobs.SP != 9 || small.MaxMP != 6000 || small.Hit != 1000 || small.CrystalReward != 4 ||
		big.Jobs.SP != 999 || big.MaxMP != 9000 || big.CrystalReward != 18 {
		t.Fatalf("small %+v big %+v", small, big)
	}
	f.clearEncounter()
	f.setFloor(4, 3, 6)
	if f.moveOK(t, dungeon.DirectionNorth); len(f.run.Enemies) != 0 {
		t.Fatalf("spent Z: %v", f.run.Enemies)
	}
}

// v and 9 create chests once; 9 has one per roster member, the fallen
// included (__2.cgi:38, __1.cgi:26).
func TestNativeMap16_SealedTreasure(t *testing.T) {
	f := newNativeFixture(t, map16Hero("lead"), withMaps(dungeon.NativeMap16()))
	f.chars.chars["ally"] = map16Hero("ally")
	f.startNativeParty(t, dungeon.NativeMap16ID, 1, 3, 6)
	f.setFloor(3, 4, 7)
	f.moveOK(t, dungeon.DirectionSouth)
	if len(f.run.Boxes) == 0 || !slices.Contains(f.run.ConsumedEvents, "v") {
		t.Fatalf("v: %+v", f.run)
	}
	f.clearEncounter()
	f.setFloor(3, 4, 7)
	if f.moveOK(t, dungeon.DirectionSouth); len(f.run.Boxes) != 0 {
		t.Fatal("spent v made chests")
	}
	f.setVitality(t, "ally", 0, 0)
	f.setFloor(4, 3, 1)
	f.moveOK(t, dungeon.DirectionNorth)
	if len(f.run.Boxes) != 2 || !slices.Contains(f.run.ConsumedEvents, "9") {
		t.Fatalf("9: %d chests consumed %v", len(f.run.Boxes), f.run.ConsumedEvents)
	}
	f.clearEncounter()
	f.setFloor(4, 3, 1)
	if f.moveOK(t, dungeon.DirectionNorth); len(f.run.Boxes) != 0 {
		t.Fatal("spent 9 made chests")
	}
}

// Mining at H, and at 9 with H's flag carried, always uncovers treasure and
// depletes at 1/3; h clears the site (__1.cgi:27–28,36–59).
func TestNativeMap16_SealedMine(t *testing.T) {
	for _, tc := range []struct {
		name     string
		x, y     int
		r        float64
		depleted bool
	}{
		{"H depletes", 3, 1, 0.3333, true},
		{"H stays", 3, 1, 0.3334, false},
		{"9 depletes", 3, 0, 0.3333, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newMap16Fixture(t, "mine", map16Monday)
			f.setFloor(4, tc.x, tc.y)
			f.setMap16State(t, map16State{Site: "H"}, 150)
			f.rng.floats = []float64{tc.r}
			if err := f.mine("mine"); err != nil {
				t.Fatal(err)
			}
			if st := f.map16State(t); len(f.run.Boxes) == 0 || len(f.run.Enemies) != 0 || slices.Contains(st.Depleted, "H") != tc.depleted || f.run.Round != 150 {
				t.Fatalf("boxes %d state %s round %d", len(f.run.Boxes), f.run.MapState, f.run.Round)
			}
		})
	}
	f := newMap16Fixture(t, "site", map16Monday)
	f.setFloor(4, 3, 2)
	f.moveOK(t, dungeon.DirectionNorth)
	if f.map16State(t).Site != "H" {
		t.Fatal("H did not activate")
	}
	f.moveOK(t, dungeon.DirectionNorth)
	if f.map16State(t).Site != "H" {
		t.Fatal("9 cleared the site")
	}
	f.clearEncounter()
	f.moveOK(t, dungeon.DirectionSouth)
	f.moveOK(t, dungeon.DirectionSouth)
	if f.map16State(t).Site != "" || len(f.run.Enemies) != 0 {
		t.Fatalf("h: state %s enemies %v", f.run.MapState, f.run.Enemies)
	}
	if err := f.mine("site"); !errors.Is(err, dungeon.ErrNoMiningSite) {
		t.Fatalf("mine after h: %v", err)
	}
}

// Sealed-floor marks follow their events; z shows whether it is open.
func TestNativeMap16_SealedObservation(t *testing.T) {
	f := newMap16Fixture(t, "view", map16Monday)
	tiles := func(variant, x, y int) [][]string {
		t.Helper()
		f.setFloor(variant, x, y)
		return f.observe("view").Map.Tiles
	}
	// The view is 3×3 around the party: [row][column], the party at [1][1].
	if got := tiles(3, 4, 7); got[1][1] == "★" || got[2][1] != "宝" {
		t.Fatalf("__2 at V %v", got)
	}
	if got := tiles(3, 4, 6); got[2][1] != "★" {
		t.Fatalf("V %v", got)
	}
	if got := tiles(3, 2, 8); got[1][0] != "×" {
		t.Fatalf("closed z %v", got)
	}
	f.setMap16State(t, map16State{Gate: true}, 1)
	if got := tiles(3, 2, 8); got[1][0] != "●" {
		t.Fatalf("open z %v", got)
	}
	if got := tiles(4, 3, 8); got[1][2] != "○" {
		t.Fatalf("Q %v", got)
	}
	if got := tiles(4, 3, 6); got[0][1] != "◎" {
		t.Fatalf("Z %v", got)
	}
	if got := tiles(4, 3, 2); got[0][1] != "★" {
		t.Fatalf("H %v", got)
	}
	if got := tiles(4, 3, 1); got[0][1] != "宝" {
		t.Fatalf("9 %v", got)
	}
	f.consume("V", "v", "Q", "Z", "9")
	if got := tiles(3, 4, 6); got[2][1] != "□" {
		t.Fatalf("spent V %v", got)
	}
	if got := tiles(4, 3, 8); got[1][2] != "□" {
		t.Fatalf("spent Q %v", got)
	}
	if got := tiles(4, 3, 6); got[0][1] != "□" {
		t.Fatalf("spent Z %v", got)
	}
	if got := tiles(4, 3, 1); got[0][1] != "□" {
		t.Fatalf("spent 9 %v", got)
	}
	if got := tiles(4, 3, 2); got[0][1] != "★" {
		t.Fatalf("H after use %v", got)
	}
}

// Start to 9 with forced draws: X and Y, a gem boss on each of _1's five field
// cells before the stairs, the gate demon, z, Q, Z, then mining at H and 9.
func TestNativeMap16_RouteToFinalTreasure(t *testing.T) {
	f := newMap16Fixture(t, "route", map16Monday)
	N, S, E, W := dungeon.DirectionNorth, dungeon.DirectionSouth, dungeon.DirectionEast, dungeon.DirectionWest
	for _, d := range []dungeon.Direction{N, N, W, W, S} { // X at (1,4), stairs (1,5)
		f.map16Step(t, d, nil, nil)
	}
	f.map16Step(t, E, nil, nil) // Y on Monday records i
	for _, d := range []dungeon.Direction{S, S, E, E, N} {
		f.map16Step(t, d, []float64{0}, []int{0}) // a gem boss of the first unrecorded kind
	}
	if st := f.map16State(t); !slices.Equal(st.Kinds, map16AllKinds) || f.run.MapVariant != 2 {
		t.Fatalf("kinds %v on floor %d", st.Kinds, f.run.MapVariant)
	}
	f.map16Step(t, N, nil, nil) // stairs to __2
	f.map16Step(t, S, nil, nil)
	f.map16Step(t, S, nil, nil) // V: the gate demon
	f.map16Step(t, S, nil, nil) // v
	for _, d := range []dungeon.Direction{W, W, W} {
		f.map16Step(t, d, nil, nil) // z to __1
	}
	if f.run.MapVariant != 4 || f.run.Battle.Fields.Default != "sealed" {
		t.Fatalf("after z: floor %d fields %+v", f.run.MapVariant, f.run.Battle.Fields)
	}
	for _, d := range []dungeon.Direction{E, E, E, W, N, N, N, N, N, N, N} { // Q, Z, h, H
		f.map16Step(t, d, nil, nil)
	}
	f.rng.floats = []float64{0.99}
	if err := f.mine("route"); err != nil || len(f.run.Boxes) == 0 {
		t.Fatalf("mine at H: %v", err)
	}
	f.clearEncounter()
	f.moveOK(t, N) // 9
	if len(f.run.Boxes) != 1 || f.run.PosY != 0 {
		t.Fatalf("9: %+v", f.run)
	}
	f.clearEncounter()
	f.rng.floats = []float64{0.99}
	if err := f.mine("route"); err != nil || len(f.run.Boxes) == 0 {
		t.Fatalf("mine at 9: %v", err)
	}
	want := []string{"X", "Y", "V", "v", "Q", "Z", "9"}
	for _, k := range want {
		if !slices.Contains(f.run.ConsumedEvents, k) {
			t.Fatalf("route consumed %v, missing %s", f.run.ConsumedEvents, k)
		}
	}
}
