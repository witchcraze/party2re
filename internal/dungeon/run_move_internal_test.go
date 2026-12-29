package dungeon

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
)

type zeroDraws struct{}

func (zeroDraws) Intn(int) int     { return 0 }
func (zeroDraws) Float64() float64 { return 0 }

type fixedClock struct{}

func (fixedClock) Now() time.Time { return time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) }

// rosterChars serves bare character records for the reset's requester level.
type rosterChars struct{}

func (rosterChars) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id, Level: 1}, nil
}
func (c rosterChars) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return c.FindByID(ctx, id)
}
func (rosterChars) Update(context.Context, corecharacter.Character) error { return nil }

func adapterService(d Dungeon) *RunService {
	return &RunService{cfg: RunConfig{Common: runhost.Common{Characters: rosterChars{}, RNG: zeroDraws{}, Clock: fixedClock{}, Blessings: runhosttest.Idle{}}, LoginMessage: func(context.Context, string) (string, error) { return "", nil }}, dungeons: map[string]Dungeon{d.ID: d}}
}

// adapterRun places members (HP, max HP) at (x, y) of d's first floor after the first advance.
func adapterRun(d Dungeon, x, y int, hp ...[2]int) *Run {
	r := &Run{State: runhost.State{ID: "run", Round: 1, Admission: runhost.Admission{StageID: d.ID}}, MapVariant: 1, PosX: x, PosY: y, RoundLimit: d.RoundLimit}
	for i, v := range hp {
		id := string(rune('a' + i))
		r.Roster = append(r.Roster, id)
		r.Battle.Actors = append(r.Battle.Actors, corebattle.LifetimeActor{
			Participant: corebattle.Participant{ID: id, Name: id, TeamID: "allies", HP: v[0], MaxHP: v[1], MP: 5, MaxMP: 10, Gear: &corebattle.BattleGearStats{}},
			Jobs:        corebattle.BattleJobs{JobID: "starter", OldJobID: "starter"}, Tension: 1, Hit: 95,
		})
	}
	r.LeaderID = r.Roster[0]
	return r
}

// eventFloors is a corridor west to east: S, trap T, mist M, chest C, stairs D;
// stairs lead to a second floor with limit 7.
func eventFloors() Dungeon {
	pool := EncounterPool{Monsters: []DungeonMonster{{ID: "m", Name: "M", HP: 10, Attack: 1}}}
	first := gridFloor(Floor{Pools: []EncounterPool{pool}, Exits: map[byte]FloorExit{'D': {Variants: []int{2}}}, events: map[byte]mapEvent{
		'T': {action: trapEvent{base: 50}}, 'M': {action: partyStatus{corebattle.StatusConfusion, mistEvent{}}}, 'C': {action: treasureEvent{pools: []runhost.TreasurePools{{Weapons: []string{"weapon-01"}, Armors: []string{"armor-01"}, Items: []string{"item-001"}}}}},
	}}, []string{"STMCD"})
	second := gridFloor(Floor{FloorNumber: 2, RoundLimit: 7}, []string{"SSSSS"})
	return Dungeon{ID: "events", Name: "Events", RoundLimit: 20, Variants: []Floor{first, second}}
}

// A trap hits all of @partys, fallen members included, and clamps at zero.
func TestRunMoveTrapHitsWholeParty(t *testing.T) {
	d := eventFloors()
	r := adapterRun(d, 0, 0, [2]int{100, 100}, [2]int{30, 100}, [2]int{0, 100})
	if _, err := adapterService(d).move(context.Background(), r, "a", DirectionEast); err != nil {
		t.Fatal(err)
	}
	// int(50 × 0.9) under the zero draw.
	if got := []int{r.Actor("a").HP, r.Actor("b").HP, r.Actor("c").HP}; !slices.Equal(got, []int{55, 0, 0}) || r.Round != 2 || r.PosX != 1 {
		t.Fatal(got, r.Round, r.PosX)
	}
}

// Mist confuses all of @partys, fallen members included, and spawns its
// group into explicit combat (map/3/1.cgi:27).
func TestRunMoveMistSpawnsWithoutCombat(t *testing.T) {
	d := eventFloors()
	r := adapterRun(d, 1, 0, [2]int{100, 100}, [2]int{0, 100})
	s := adapterService(d)
	if _, err := s.move(context.Background(), r, "a", DirectionEast); err != nil {
		t.Fatal(err)
	}
	if len(r.Enemies) != 1 || r.Actor(r.Enemies[0]).HP <= 0 || r.Actor(r.Enemies[0]).TeamID != "enemies" {
		t.Fatal("encounter", r.Enemies)
	}
	if r.Actor("a").Status != corebattle.StatusConfusion || r.Actor("b").Status != corebattle.StatusConfusion {
		t.Fatal("ally status", r.Actor("a").Status, r.Actor("b").Status)
	}
	if _, err := s.move(context.Background(), r, "a", DirectionEast); !errors.Is(err, ErrCombatActive) {
		t.Fatal(err)
	}
	if _, err := s.move(context.Background(), r, "b", DirectionEast); !errors.Is(err, ErrActorFallen) {
		t.Fatal(err)
	}
}

// Map9's treasure and map10's stairs set the party's seal on all of @partys,
// fallen members included, without an encounter; it lasts until the next
// move's reset (map/9/1.cgi event_2, map/10/1.cgi event_F).
func TestRunMoveEventStatusWithoutEncounter(t *testing.T) {
	for _, c := range []struct {
		d      Dungeon
		x, y   int
		dir    Direction
		status corebattle.StatusEffect
	}{
		{nativeMap9(), 2, 1, DirectionEast, corebattle.StatusMagicSeal},
		{nativeMap10(), 1, 1, DirectionNorth, corebattle.StatusPhysicalSeal},
	} {
		r := adapterRun(c.d, c.x, c.y, [2]int{100, 100}, [2]int{0, 100})
		r.MapVariant = 1
		if _, err := adapterService(c.d).move(context.Background(), r, "a", c.dir); err != nil {
			t.Fatal(c.d.ID, err)
		}
		if len(r.Enemies) != 0 || r.Actor("a").Status != c.status || r.Actor("b").Status != c.status {
			t.Fatal(c.d.ID, r.Enemies, r.Actor("a").Status, r.Actor("b").Status)
		}
	}
}

// Chests, one per living member, block movement and NPC responses; stairs
// keep the coordinate and round under the destination's limit.
func TestRunMoveChestsBlockAndStairsChangeFloor(t *testing.T) {
	d := eventFloors()
	r := adapterRun(d, 2, 0, [2]int{100, 100}, [2]int{100, 100}, [2]int{0, 100})
	s := adapterService(d)
	room := mapRoom{s: s}
	if _, err := s.move(context.Background(), r, "a", DirectionEast); err != nil {
		t.Fatal(err)
	}
	if c := room.Choices(r, "a"); len(r.Boxes) != 2 || room.Responds(r) || len(c) != 1 || c[0].Action != "chest" {
		t.Fatal("chests", r.Boxes)
	}
	if _, err := s.move(context.Background(), r, "a", DirectionEast); !errors.Is(err, ErrCombatActive) {
		t.Fatal(err)
	}
	// Destroyed chests no longer block.
	r.Boxes[0].Defeated, r.Boxes[1].Defeated = true, true
	if _, err := s.move(context.Background(), r, "a", DirectionEast); err != nil {
		t.Fatal(err)
	}
	if r.MapVariant != 2 || r.RoundLimit != 7 || r.PosX != 4 || r.Round != 3 {
		t.Fatal("floor change", r.MapVariant, r.RoundLimit, r.PosX, r.Round)
	}
	bump, err := s.move(context.Background(), r, "a", DirectionNorth)
	if err != nil || bump.WallBump != "＞＜" ||
		r.Actor("a").Face != "＞＜" || r.Actor("b").Face != "" || r.Round != 3 || r.PosX != 4 || r.PosY != 0 {
		t.Fatalf("boundary bump: %q, err=%v, state=%+v", bump.WallBump, err, r)
	}
}

// Map8's scatter moves the party without dropping the bump's log fact.
func TestMap8WallBumpRecordsTheFace(t *testing.T) {
	d := nativeMap8()
	r := adapterRun(d, 0, 3, [2]int{100, 100})
	bump, err := adapterService(d).move(context.Background(), r, "a", DirectionWest)
	if err != nil || bump.WallBump != "＞＜" || r.PosX != 3 || r.PosY != 3 {
		t.Fatalf("scatter bump: %q, err=%v, at (%d,%d)", bump.WallBump, err, r.PosX, r.PosY)
	}
}

// すすむ is the leader's only command at round 0; then the moves are offered.
func TestRunChoicesFollowTheRound(t *testing.T) {
	d := eventFloors()
	r := adapterRun(d, 0, 0, [2]int{100, 100}, [2]int{100, 100})
	r.Round = 0
	s := adapterService(d)
	room := mapRoom{s: s}
	if c := room.Choices(r, "a"); len(c) != 1 || c[0].Action != actionAdvance {
		t.Fatal(c)
	}
	if _, err := s.move(context.Background(), r, "a", DirectionEast); !errors.Is(err, ErrNotStarted) {
		t.Fatal(err)
	}
	if err := s.advance(context.Background(), r, "b"); !errors.Is(err, ErrLeaderOnly) {
		t.Fatal(err)
	}
	if err := s.advance(context.Background(), r, "a"); err != nil || r.Round != 1 {
		t.Fatal(err, r.Round)
	}
	var sources []string
	for _, c := range room.Choices(r, "a") {
		sources = append(sources, c.Source)
	}
	if !slices.Equal(sources, []string{"にし", "きた", "みなみ", "ひがし"}) {
		t.Fatal(sources)
	}
	r.Round = r.RoundLimit
	if _, err := s.move(context.Background(), r, "a", DirectionEast); !errors.Is(err, ErrMovementExhausted) {
		t.Fatal(err)
	}
}

// さいくつ digs at the active site without spending a round; a depleted site
// accepts the command with no change.
func TestRunMineDepletesTheSite(t *testing.T) {
	d := nativeMap16()
	r := adapterRun(d, d.Variants[0].StartX, d.Variants[0].StartY, [2]int{100, 100})
	r.MapState = json.RawMessage(`{"site":"B"}`)
	s := adapterService(d)
	if !s.canMine(r) || !slices.ContainsFunc(mapRoom{s: s}.Choices(r, "a"), func(c runhost.Choice) bool { return c.Action == actionMine }) {
		t.Fatal("mining not offered")
	}
	// Zero draws find nothing, then deplete the site (1.cgi:56–77).
	if _, err := s.mine(context.Background(), r, "a"); err != nil {
		t.Fatal(err)
	}
	st, err := decodeMapState[map16State](r.MapState, "map16")
	if err != nil || !st.depleted("B") || r.Round != 1 || len(r.Enemies) != 0 {
		t.Fatal(st, err, r.Round)
	}
	before := string(r.MapState)
	if _, err := s.mine(context.Background(), r, "a"); err != nil || string(r.MapState) != before {
		t.Fatal("depleted site changed", err)
	}
}

// _add_enemy's vs_dungeon pool: stages 13 and 17 summon nothing, stages up to
// 12 their own stage file, and 16 by floor.
func TestSummonPool(t *testing.T) {
	for _, c := range []struct {
		dungeon       Dungeon
		variant       int
		blocked, none bool
	}{
		{nativeMap0(), 1, false, false},
		{nativeMap12(), 1, false, false},
		{nativeMap13(), 1, true, true},
		{nativeMap17(), 1, true, true},
		{nativeMap14(), 1, false, false},
		{nativeMap15(), 1, false, false},
		{nativeMap15(), 4, false, false},
		{nativeMap16(), 3, false, false},
		{nativeMap16(), 4, false, false},
	} {
		pool, blocked := summonPool(c.dungeon, c.variant)
		if blocked != c.blocked || (len(pool.Monsters) == 0) != c.none {
			t.Errorf("%s/%d: blocked %v, %d monsters", c.dungeon.ID, c.variant, blocked, len(pool.Monsters))
		}
	}
	if pool, _ := summonPool(nativeMap16(), 3); pool.Monsters[0].ID != nm16MainPool.Monsters[0].ID {
		t.Error("map16 __2 does not fall through to _data.cgi")
	}
	// ___data.cgi's single block (___data.cgi:78–95).
	if pool, _ := summonPool(nativeMap16(), 4); len(pool.Monsters) != 1 || len(pool.Appears) != 0 {
		t.Errorf("map16 __1 pool %+v", pool)
	} else if a := pool.Monsters[0].payload(); a.Name != "イービルヒュドラ" || a.HP != 7000 || a.Attack != 400 || a.Defense != 320 || a.Agility != 500 ||
		a.ExperienceReward != 200 || a.GoldReward != 500 || a.Hit != 1000 || a.MP != 8500 || a.MaxMP != 9000 || a.Jobs != (corebattle.BattleJobs{JobID: "job-504", SP: 999, OldJobID: "starter"}) ||
		!slices.Equal(a.ItemDefinitionIDs, []string{"item-185"}) || a.CrystalReward != 0 {
		t.Errorf("map16 __1 summon %+v", a)
	}
	if pool, _ := summonPool(nativeMap15(), 2); pool.Monsters[0].ID == nm15Pool.Monsters[0].ID {
		t.Error("map15 summons from __data.cgi instead of _data.cgi")
	}
	if pool, _ := summonPool(nativeMap0(), 1); pool.Monsters[0].ID != stagePool(0).Monsters[0].ID {
		t.Error("map0 does not summon from stage 0")
	}

	t.Run("every floor of every map", func(t *testing.T) {
		catalog := DefaultDungeonCatalog()
		if len(catalog) != 18 {
			t.Fatalf("catalog len = %d, want 18", len(catalog))
		}
		wantFor := func(id string, variant int) (EncounterPool, bool) {
			switch id {
			case NativeMap13ID, NativeMap17ID:
				return EncounterPool{}, true
			case NativeMap14ID:
				return nm14Pools[0], false
			case NativeMap15ID:
				return nm15SummonPool, false
			case nativeMap16ID:
				switch variant {
				case 2:
					return nm16SpringPool, false
				case 4:
					return nm16SealedPool, false
				default:
					return nm16MainPool, false
				}
			}
			for n := 0; n <= 12; n++ {
				if id == catalog[n].ID {
					return stagePool(n), false
				}
			}
			t.Fatalf("unexpected dungeon ID %q", id)
			return EncounterPool{}, false
		}
		idsOf := func(p EncounterPool) []string {
			ids := make([]string, len(p.Monsters))
			for i, m := range p.Monsters {
				ids[i] = m.ID
			}
			return ids
		}

		for _, d := range catalog {
			if len(d.Variants) == 0 {
				t.Fatalf("%s has no variants", d.ID)
			}
			for variant := 1; variant <= len(d.Variants); variant++ {
				got, gotBlocked := summonPool(d, variant)
				want, wantBlocked := wantFor(d.ID, variant)
				if gotBlocked != wantBlocked || !slices.Equal(idsOf(got), idsOf(want)) || !slices.Equal(got.Appears, want.Appears) {
					t.Errorf("%s/%d: got (blocked=%v, monsters=%v, appears=%v), want (blocked=%v, monsters=%v, appears=%v)",
						d.ID, variant, gotBlocked, idsOf(got), got.Appears, wantBlocked, idsOf(want), want.Appears)
				}
			}
		}
	})

	t.Run("custom dungeon definitions", func(t *testing.T) {
		defaultPool := EncounterPool{Monsters: []DungeonMonster{{ID: "custom-default"}}, Appears: []int{0}}
		floorPool := EncounterPool{Monsters: []DungeonMonster{{ID: "custom-floor"}}, Appears: []int{0, 0}}

		bare := Dungeon{ID: "custom-test", Variants: []Floor{{}, {}}}
		if pool, blocked := summonPool(bare, 1); blocked || len(pool.Monsters) != 0 {
			t.Errorf("bare custom dungeon: got (%+v, %v), want empty non-blocked", pool, blocked)
		}

		withFloor := Dungeon{
			ID:         "custom-test",
			SummonPool: defaultPool,
			Variants:   []Floor{{}, {SummonPool: floorPool}},
		}
		if pool, blocked := summonPool(withFloor, 1); blocked || pool.Monsters[0].ID != "custom-default" {
			t.Errorf("variant 1 fallback: got (%+v, %v)", pool, blocked)
		}
		if pool, blocked := summonPool(withFloor, 2); blocked || pool.Monsters[0].ID != "custom-floor" || !slices.Equal(pool.Appears, floorPool.Appears) {
			t.Errorf("variant 2 override: got (%+v, %v)", pool, blocked)
		}

		noSummons := Dungeon{ID: "custom-test", NoSummons: true, SummonPool: defaultPool, Variants: []Floor{{SummonPool: floorPool}}}
		if pool, blocked := summonPool(noSummons, 1); !blocked || len(pool.Monsters) != 0 {
			t.Errorf("no-summons custom dungeon: got (%+v, %v), want empty blocked", pool, blocked)
		}
	})
}

// map15's summon pool is _data.cgi's @monsters and @appears (map/15/_data.cgi:70–231).
func TestMap15SummonPoolVectors(t *testing.T) {
	pool, _ := summonPool(nativeMap15(), 1)
	if want := []int{0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4, 5, 5, 6, 7, 8}; !slices.Equal(pool.Appears, want) || len(pool.Monsters) != 9 {
		t.Fatal(pool.Appears, len(pool.Monsters))
	}
	for i, want := range []struct {
		name                          string
		hp, at, df, ag, exp, gold, mp int
		job, old                      string
		sp, oldSP                     int
		tmp                           corebattle.TemporaryEffect
	}{
		{"PR-4", 150, 150, 120, 46, 54, 20, 140, "job-30", "starter", 999, 0, ""},
		{"RA-28", 300, 290, 110, 150, 98, 120, 680, "job-81", "job-50", 999, 999, corebattle.TemporaryNullMagic},
		{"SK-51", 260, 380, 50, 300, 122, 36, 300, "job-502", "job-52", 999, 999, ""},
		{"PO-45", 330, 280, 210, 130, 100, 100, 421, "job-24", "job-01", 999, 999, ""},
		{"GA-67", 200, 420, 340, 310, 128, 77, 555, "job-85", "job-20", 999, 999, corebattle.TemporaryReduceAttack},
		{"CB-40", 360, 300, 350, 90, 176, 124, 511, "job-501", "starter", 0, 0, corebattle.TemporaryReflectAttack},
		{"GN-2000", 480, 400, 410, 200, 340, 340, 2000, "job-501", "starter", 999, 0, corebattle.TemporaryReflectAttack},
		{"IF-31", 380, 300, 240, 160, 300, 100, 400, "job-54", "job-84", 999, 999, ""},
		{"BZ-13", 380, 300, 240, 160, 300, 100, 400, "job-54", "job-47", 999, 999, ""},
	} {
		a := pool.Monsters[i].payload()
		got := []int{a.HP, a.Attack, a.Defense, a.Agility, a.ExperienceReward, a.GoldReward, a.MP, a.Jobs.SP, a.Jobs.OldSP}
		if a.Name != want.name || !slices.Equal(got, []int{want.hp, want.at, want.df, want.ag, want.exp, want.gold, want.mp, want.sp, want.oldSP}) ||
			a.Jobs.JobID != want.job || a.Jobs.OldJobID != want.old || a.Temporary != want.tmp || !slices.Equal(a.ItemDefinitionIDs, []string{"item-208"}) || a.CrystalReward != 0 {
			t.Errorf("#%d %s: %+v %v %+v %q", i, a.Name, got, a.Jobs, a.ItemDefinitionIDs, a.Temporary)
		}
	}
}
