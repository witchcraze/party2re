package dungeon_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
)

// mapDef returns a listed native map.
func mapDef(t *testing.T, id string) dungeon.Dungeon {
	t.Helper()
	for _, d := range dungeon.DefaultDungeonCatalog() {
		if d.ID == id {
			return d
		}
	}
	t.Fatalf("%s missing from default catalog", id)
	return dungeon.Dungeon{}
}

// scriptedRNG replays fixed draws and counts every draw.
type scriptedRNG struct {
	ints       []int
	floats     []float64
	intCalls   int
	floatCalls int
}

func (r *scriptedRNG) Intn(n int) int {
	r.intCalls++
	if len(r.ints) == 0 || n <= 0 {
		return 0
	}
	v := r.ints[0]
	r.ints = r.ints[1:]
	return v % n
}

func (r *scriptedRNG) Float64() float64 {
	r.floatCalls++
	if len(r.floats) == 0 {
		return 0.99 // passage roll 1.98: no spawn
	}
	v := r.floats[0]
	r.floats = r.floats[1:]
	return v
}

func (r *scriptedRNG) IntN(n int) int { return r.Intn(n) }

func (r *scriptedRNG) calls() int { return r.intCalls + r.floatCalls }

// roomChars is the character port the room reads: the mover's level and wallet.
type roomChars struct {
	chars map[string]corecharacter.Character
}

func (m *roomChars) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, errors.New("character not found")
	}
	return c, nil
}

func (m *roomChars) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *roomChars) Update(_ context.Context, c corecharacter.Character) error {
	m.chars[c.ID] = c
	return nil
}

// nativeFixture applies the room library's map commands to one run, as the
// run host's command transaction would; combat stays with the host.
type nativeFixture struct {
	room  *dungeon.RunService
	run   *dungeon.Run
	chars *roomChars
	rng   *scriptedRNG
	// items are the members' carried item definitions, copied onto their actors.
	items map[string][]string
	cfg   dungeon.RunConfig
}

func newNativeFixture(t *testing.T, hero corecharacter.Character, opts ...func(*dungeon.RunConfig)) *nativeFixture {
	t.Helper()
	f := &nativeFixture{
		chars: &roomChars{chars: map[string]corecharacter.Character{hero.ID: hero}},
		rng:   &scriptedRNG{},
		items: map[string][]string{},
	}
	f.cfg = dungeon.RunConfig{Characters: f.chars, RNG: f.rng, Clock: fixtureClock{}}
	for _, o := range opts {
		o(&f.cfg)
	}
	f.room = dungeon.RoomForTest(f.cfg)
	return f
}

type fixtureClock struct{}

func (fixtureClock) Now() time.Time { return time.Date(2026, 3, 1, 3, 0, 0, 0, time.UTC) }

// clockAt is a room clock stopped at a time.
type clockAt time.Time

func (c clockAt) Now() time.Time { return time.Time(c) }

// actorOf is a member's battle row as the host builds it: saved vitality,
// job and carried items.
func actorOf(c corecharacter.Character, items []string) corebattle.LifetimeActor {
	return corebattle.LifetimeActor{
		Participant: corebattle.Participant{
			ID: c.ID, Name: c.Name, TeamID: "allies", HP: c.Stats.HP, MaxHP: c.Stats.MaxHP, MP: c.Stats.MP, MaxMP: c.Stats.MaxMP,
			Attack: c.Stats.Attack, Defense: c.Stats.Defense, Agility: c.Stats.Agility, Gear: &corebattle.BattleGearStats{},
			ItemDefinitionIDs: slices.Clone(items),
		},
		Jobs:    corebattle.BattleJobs{JobID: c.JobID, OldJobID: c.JobID},
		Tension: 1, Hit: 95,
	}
}

// openRaw opens mapID's room with members in roster order (the first
// leads) on the scripted draws, and leaves the run at round 0.
func (f *nativeFixture) openRaw(mapID string, members ...string) error {
	r := &dungeon.Run{State: runhost.State{ID: "run", Admission: runhost.Admission{Name: "room", StageID: mapID, ActorID: members[0]}}}
	for _, id := range members {
		r.Roster = append(r.Roster, id)
		r.Battle.Actors = append(r.Battle.Actors, actorOf(f.chars.chars[id], f.items[id]))
	}
	r.LeaderID = members[0]
	if err := f.room.OpenForTest(context.Background(), r); err != nil {
		return err
	}
	f.run = r
	return nil
}

// open is openRaw drawing variant for the layout.
func (f *nativeFixture) open(t *testing.T, mapID string, variant int, members ...string) error {
	t.Helper()
	f.rng.ints = append([]int{variant - 1}, f.rng.ints...)
	if err := f.openRaw(mapID, members...); err != nil {
		return err
	}
	if f.run.MapVariant != variant {
		t.Fatalf("variant %d, want %d", f.run.MapVariant, variant)
	}
	return nil
}

// placeNative opens mapID for id alone on variant, then sets the position
// and round as if the party had walked there.
func (f *nativeFixture) placeNative(t *testing.T, mapID string, id string, variant, x, y, round int) {
	t.Helper()
	if err := f.open(t, mapID, variant, id); err != nil {
		t.Fatal(err)
	}
	f.run.PosX, f.run.PosY, f.run.Round = x, y, round
	f.rng.ints, f.rng.floats, f.rng.intCalls, f.rng.floatCalls = nil, nil, 0, 0
}

// startNativeParty opens lead and ally on variant after the first advance, then moves them.
func (f *nativeFixture) startNativeParty(t *testing.T, mapID string, variant, x, y int) {
	t.Helper()
	if err := f.open(t, mapID, variant, "lead", "ally"); err != nil {
		t.Fatal(err)
	}
	f.run.PosX, f.run.PosY, f.run.Round = x, y, 1
	f.rng.ints, f.rng.floats, f.rng.intCalls, f.rng.floatCalls = nil, nil, 0, 0
}

func (f *nativeFixture) moveTo(x, y int) {
	f.run.PosX, f.run.PosY = x, y
	f.rng.intCalls, f.rng.floatCalls = 0, 0
}

// move applies actor's move to the run.
func (f *nativeFixture) move(actor string, dir dungeon.Direction) error {
	return f.room.MoveForTest(context.Background(), f.run, actor, dir)
}

// moveOK applies the run leader's move and fails the test on rejection.
func (f *nativeFixture) moveOK(t *testing.T, dir dungeon.Direction) {
	t.Helper()
	if err := f.move(f.run.LeaderID, dir); err != nil {
		t.Fatalf("move %s: %v", dir, err)
	}
}

func (f *nativeFixture) mine(actor string) error {
	return f.room.MineForTest(context.Background(), f.run, actor)
}

func (f *nativeFixture) observe(actor string) dungeon.RoomObservation {
	return f.room.ObserveForTest(f.run, actor)
}

// snapshot is a deep copy of the run for unchanged-state assertions.
func (f *nativeFixture) snapshot(t *testing.T) []byte {
	t.Helper()
	b, err := json.Marshal(f.run)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// member is the battle row of id.
func (f *nativeFixture) member(t *testing.T, id string) *corebattle.LifetimeActor {
	t.Helper()
	a := f.run.Actor(id)
	if a == nil {
		t.Fatalf("member %s missing", id)
	}
	return a
}

// setVitality overwrites one member's HP/MP.
func (f *nativeFixture) setVitality(t *testing.T, member string, hp, mp int) {
	t.Helper()
	a := f.member(t, member)
	a.HP, a.MP = hp, mp
}

// spawned lists the living enemies' names in spawn order.
func (f *nativeFixture) spawned() []string {
	var names []string
	for _, id := range f.run.Enemies {
		if a := f.run.Actor(id); a != nil && a.HP > 0 {
			names = append(names, a.Name)
		}
	}
	return names
}

// spawnedIDs lists the living enemies' source identities in spawn order:
// each EncounterIdentity without the spawn-order letter the room appends.
func (f *nativeFixture) spawnedIDs() []string {
	var ids []string
	for i, id := range f.run.Enemies {
		if a := f.run.Actor(id); a != nil && a.HP > 0 {
			ids = append(ids, strings.TrimSuffix(a.EncounterIdentity, string(rune('A'+i))))
		}
	}
	return ids
}

// defeatEnemies fells every enemy, as the host's combat would, so the party may move on.
func (f *nativeFixture) defeatEnemies() {
	for _, id := range f.run.Enemies {
		if a := f.run.Actor(id); a != nil {
			a.HP = 0
		}
	}
}

// consume marks once-events as spent and clears any encounter.
func (f *nativeFixture) consume(keys ...string) {
	f.run.ConsumedEvents = append(f.run.ConsumedEvents, keys...)
	f.clearEncounter()
	f.rng.intCalls, f.rng.floatCalls = 0, 0
}

// clearEncounter removes the enemies and chests, as their resolution would.
func (f *nativeFixture) clearEncounter() {
	f.run.Battle.Actors = slices.DeleteFunc(f.run.Battle.Actors, func(a corebattle.LifetimeActor) bool { return slices.Contains(f.run.Enemies, a.ID) })
	f.run.Enemies, f.run.Boxes = nil, nil
}

// setFloor moves the run to variant at (x, y).
func (f *nativeFixture) setFloor(variant, x, y int) {
	f.run.MapVariant, f.run.PosX, f.run.PosY = variant, x, y
	f.rng.intCalls, f.rng.floatCalls = 0, 0
}

// withMaps adds unlisted maps to the room's catalog, with a fresh once quota
// for those that consume it.
func withMaps(maps ...dungeon.Dungeon) func(*dungeon.RunConfig) {
	return func(c *dungeon.RunConfig) {
		c.Dungeons = append(dungeon.DefaultDungeonCatalog(), maps...)
		c.Quota = timer.NewOnceQuota(timer.NewMemoryService())
	}
}

// openBoxes marks every chest opened.
func (f *nativeFixture) openBoxes() {
	for i := range f.run.Boxes {
		f.run.Boxes[i].OpenedBy = f.run.LeaderID
	}
}

func cellOf(fl dungeon.Floor, sym byte) [][2]int {
	var out [][2]int
	for y, row := range fl.Grid {
		for x := range len(row) {
			if row[x] == sym {
				out = append(out, [2]int{x, y})
			}
		}
	}
	return out
}

// approach returns an open neighbour of p and the direction that enters p.
func approach(fl dungeon.Floor, p [2]int) ([2]int, dungeon.Direction) {
	for _, c := range []struct {
		dx, dy int
		dir    dungeon.Direction
	}{{-1, 0, dungeon.DirectionEast}, {1, 0, dungeon.DirectionWest}, {0, -1, dungeon.DirectionSouth}, {0, 1, dungeon.DirectionNorth}} {
		x, y := p[0]+c.dx, p[1]+c.dy
		if x >= 0 && y >= 0 && x < fl.Width && y < fl.Height && fl.Grid[y][x] != '1' {
			return [2]int{x, y}, c.dir
		}
	}
	return [2]int{-1, -1}, ""
}

// reachable floods from start; the door is passable only when open.
func reachable(fl dungeon.Floor, open bool) map[[2]int]bool {
	seen := map[[2]int]bool{{fl.StartX, fl.StartY}: true}
	queue := [][2]int{{fl.StartX, fl.StartY}}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			n := [2]int{p[0] + d[0], p[1] + d[1]}
			if n[0] < 0 || n[1] < 0 || n[0] >= fl.Width || n[1] >= fl.Height || seen[n] {
				continue
			}
			if c := fl.Grid[n[1]][n[0]]; c == '1' || (c == 'D' && !open) {
				continue
			}
			seen[n] = true
			queue = append(queue, n)
		}
	}
	return seen
}

// monsterIDs lists a spawned group's source IDs in spawn order.
func monsterIDs(ms []dungeon.DungeonMonster) []string {
	ids := make([]string, len(ms))
	for i, m := range ms {
		ids[i] = m.ID
	}
	return ids
}

// zeroRNG draws 0: every passage spawns a one-member group, and a solo
// party's roll scales stats by 0.8.
type zeroRNG struct{}

func (zeroRNG) Intn(int) int     { return 0 }
func (zeroRNG) IntN(int) int     { return 0 }
func (zeroRNG) Float64() float64 { return 0 }

// listAt is ListDungeons for a viewer at jobLevel whose once quota is unused.
func listAt(t *testing.T, jobLevel int) []dungeon.Dungeon {
	t.Helper()
	room := dungeon.RoomForTest(dungeon.RunConfig{Quota: timer.NewOnceQuota(timer.NewMemoryService())})
	out, err := room.ListDungeons(t.Context(), corecharacter.Character{ID: "viewer", JobLevel: jobLevel})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// createTestChar is a character at full HP with 40 agility and 500 gold.
func createTestChar(id string, level, hp, attack, defense int) corecharacter.Character {
	return corecharacter.Character{
		ID:    id,
		Name:  "Hero_" + id,
		Level: level,
		Stats: corecharacter.Stats{
			HP:      hp,
			MaxHP:   hp,
			Attack:  attack,
			Defense: defense,
			Agility: 40,
		},
		Money: 500,
	}
}

func strongHero(id string) corecharacter.Character {
	return createTestChar(id, 30, 5000, 900, 900)
}
