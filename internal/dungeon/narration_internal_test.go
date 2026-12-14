package dungeon

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"math/rand"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/runhost"
)

type seededDraws struct{ *rand.Rand }

func (d seededDraws) IntN(n int) int { return d.Intn(n) }

// silentCells are the cells whose event legacy runs without a word at least
// once, by map: S is always a bare passage.
var silentCells = map[string]string{
	NativeMap2ID:  "Q",      // an empty event sub
	NativeMap3ID:  "acdefg", // warps
	NativeMap4ID:  "0",
	NativeMap8ID:  "W",          // scatters the party
	NativeMap9ID:  "0",          // seals the party before a spawn that may not come
	NativeMap10ID: "0",          // likewise
	NativeMap15ID: "0",          // _4.cgi's bare passage
	nativeMap16ID: "3BCDEFGHbh", // sites that only offer さいくつ
	NativeMap17ID: "09",         // bare underground passages, the lowered wall
}

// narratedKinds applies the event (or the mining) at a cell under a spread of
// draws, jobs and prior events, and returns every kind it wrote. silent
// reports a run change that wrote nothing.
func narratedKinds(t *testing.T, d Dungeon, variant, x, y int, mine bool) (kinds map[corebattle.NarrationKind]bool, silent bool) {
	t.Helper()
	kinds = map[corebattle.NarrationKind]bool{}
	s := adapterService(d)
	s.cfg.LoginMessage = func(context.Context, string) (string, error) { return "やあ", nil }
	floor := d.Variants[variant-1]
	for seed := range int64(24) {
		rng := rand.New(rand.NewSource(seed))
		s.cfg.RNG = seededDraws{rng}
		for _, job := range []string{"starter", jobLockpick, "job-04", jobRemedy} {
			for _, consumed := range []string{"", "K", "Y", "Z", "b", "jkjk", string(floor.Grid[y][x])} {
				r := adapterRun(d, x, y, [2]int{100, 900}, [2]int{900, 900}, [2]int{0, 900})
				r.MapVariant, r.Admission.Name = variant, "room"
				for _, key := range consumed {
					r.ConsumedEvents = append(r.ConsumedEvents, string(key))
				}
				if d.newState != nil {
					r.MapState = d.newState(s.cfg.RNG)
				}
				odd := strconv.FormatBool(seed%2 == 1)
				switch d.ID {
				case NativeMap13ID:
					r.MapState = encodeMapState(map13State{Channels: uint8(seed % 16), Target: uint8(seed%15 + 1), Activated: seed > 15})
				case nativeMap16ID:
					r.MapState = json.RawMessage(`{"site":"B","gate":` + odd + `}`)
				case NativeMap17ID:
					r.MapState = json.RawMessage(`{"raised":` + odd + `}`)
				}
				before := *r
				before.Battle.Actors, before.ConsumedEvents = slices.Clone(r.Battle.Actors), slices.Clone(r.ConsumedEvents)
				n := s.nativeStep(context.Background(), r, d, floor, corecharacter.Character{ID: "a", JobID: job}, x, y)
				action := n.floor.event(n.cell).action
				if mine {
					action = floor.mine
				}
				if err := action.apply(n); err != nil {
					t.Fatalf("%s variant %d %c: %v", d.ID, variant, n.cell, err)
				}
				wrote := n.wallFace != ""
				if wrote {
					kinds["wall bump"] = true // the host writes it
				}
				for _, f := range n.found {
					kinds[f.Kind], wrote = true, true
				}
				for _, f := range r.Battle.TakeNarration() {
					kinds[f.Kind], wrote = true, true
				}
				if !wrote && !n.consumed && (n.battle != nil || n.treasure != nil || n.wallet != 0 || !reflect.DeepEqual(*r, before)) {
					silent = true
				}
			}
		}
	}
	return kinds, silent
}

// Every event a shipped map dispatches writes its facts whenever it changes
// the run, and every map narration kind has an event that writes it.
func TestEveryMapEventNarrates(t *testing.T) {
	written := map[corebattle.NarrationKind]bool{NarrateStep: true, NarrateMineDepleted: true} // move and mine write these
	silent := map[string]string{}
	for _, d := range DefaultDungeonCatalog() {
		walk := func(variant, x, y int, mine bool) {
			kinds, quiet := narratedKinds(t, d, variant, x, y, mine)
			for k := range kinds {
				written[k] = true
			}
			cell := string(d.Variants[variant-1].Grid[y][x])
			if (quiet || len(kinds) == 0) && cell != "S" && !strings.Contains(silent[d.ID], cell) {
				silent[d.ID] += cell
				if !strings.Contains(silentCells[d.ID], cell) {
					t.Errorf("%s variant %d event %q changed the run without facts: narrate it, or list it if legacy is silent", d.ID, variant, cell)
				}
			}
		}
		for i, floor := range d.Variants {
			seen := map[byte]bool{'1': true}
			for y, row := range floor.Grid {
				for x := range len(row) {
					if !seen[row[x]] && floor.event(row[x]).action != nil {
						seen[row[x]] = true
						walk(i+1, x, y, false)
					}
				}
			}
			if floor.mine != nil {
				walk(i+1, floor.StartX, floor.StartY, true)
			}
		}
	}
	for id, cells := range silentCells {
		for _, cell := range cells {
			if !strings.ContainsRune(silent[id], cell) {
				t.Errorf("%s event %q is not silent: remove it from silentCells", id, cell)
			}
		}
	}
	file, err := parser.ParseFile(token.NewFileSet(), "narration.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if v, ok := n.(*ast.ValueSpec); ok && strings.HasPrefix(v.Names[0].Name, "Narrate") {
			kind, err := strconv.Unquote(v.Values[0].(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			if !written[corebattle.NarrationKind(kind)] {
				t.Errorf("no shipped event writes %s", v.Names[0].Name)
			}
		}
		return true
	})
}

// jobChars serves every character as one job.
type jobChars struct {
	rosterChars
	job string
}

func (c jobChars) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id, Level: 1, JobID: c.job}, nil
}

// moveFacts steps onto the first cell of variant that a neighbour opens to,
// with member a (HP 900) moving and leading the fallen b, and returns the NPC
// row's and the actor row's facts in order, as kind[:actor][>target][=amount][#name].
func moveFacts(t *testing.T, d Dungeon, variant int, cell byte, job string, consumed ...string) (npc, actor []string, face string) {
	t.Helper()
	s := adapterService(d)
	s.cfg.Characters = jobChars{job: job}
	s.cfg.LoginMessage = func(context.Context, string) (string, error) { return "やあ", nil }
	grid := d.Variants[variant-1].Grid
	for y, row := range grid {
		for x := range len(row) {
			if row[x] != cell {
				continue
			}
			for i, p := range [][2]int{{x - 1, y}, {x + 1, y}, {x, y - 1}, {x, y + 1}} {
				dir := []Direction{DirectionEast, DirectionWest, DirectionSouth, DirectionNorth}[i]
				if p[0] < 0 || p[1] < 0 || p[1] >= len(grid) || p[0] >= len(grid[p[1]]) || grid[p[1]][p[0]] == '1' {
					continue
				}
				r := adapterRun(d, p[0], p[1], [2]int{900, 900}, [2]int{0, 900})
				r.MapVariant, r.ConsumedEvents, r.Admission.Name = variant, consumed, "探検隊"
				fx, err := s.move(context.Background(), r, "a", dir)
				if err != nil {
					t.Fatal(err)
				}
				for _, f := range fx.ResponseNarration {
					npc = append(npc, factText(string(f.Kind), nameText(f.Actor), nameText(f.Target), f.Amount, f.Name))
				}
				if step := "map_step:探検隊#" + string(dir); len(npc) == 0 || npc[0] != step {
					t.Fatalf("facts %q do not start with %q", npc, step)
				}
				npc = npc[1:]
				for _, f := range r.Battle.TakeNarration() {
					actor = append(actor, factText(string(f.Kind), f.Actor, f.Target, f.Amount, f.Name))
				}
				return npc, actor, fx.WallBump
			}
		}
	}
	t.Fatalf("no way onto %q", cell)
	return nil, nil, ""
}

func nameText(n *runhost.LoggedName) string {
	if n == nil {
		return ""
	}
	return n.Name
}

func factText(kind, actor, target string, amount int, name string) string {
	for _, part := range [][2]string{{":", actor}, {">", target}, {"#", name}} {
		if part[1] != "" {
			kind += part[0] + part[1]
		}
	}
	if amount != 0 {
		kind += "=" + strconv.Itoa(amount)
	}
	return kind
}

// An accepted move writes its step, then the event's lines in legacy order;
// $com lines go to the actor row, and a spent event writes only what legacy
// repeats.
func TestMoveNarratesEachEventKind(t *testing.T) {
	const room = "#探検隊"
	for _, c := range []struct {
		name       string
		d          Dungeon
		variant    int
		cell       byte
		job        string
		consumed   []string
		npc, actor []string
		bump       bool
	}{
		{name: "key", d: nativeMap1(), variant: 1, cell: 'K', npc: []string{"map_key_found:a" + room}},
		{name: "spent key", d: nativeMap1(), variant: 1, cell: 'K', consumed: []string{"K"}},
		{name: "locked door", d: nativeMap1(), variant: 1, cell: 'D', npc: []string{"map_door_stuck:a" + room}},
		{name: "unlocked door", d: nativeMap1(), variant: 1, cell: 'D', consumed: []string{"K"}, npc: []string{"map_door_unlocked:a" + room}},
		{name: "open door", d: nativeMap1(), variant: 1, cell: 'D', consumed: []string{"K", "D"}},
		{name: "picked door", d: nativeMap1(), variant: 1, cell: 'D', job: jobLockpick, npc: []string{"map_door_picked:a" + room}, actor: []string{"map_login_message#やあ"}},
		{name: "stairs", d: nativeMap2(), variant: 1, cell: 'F', npc: []string{"map_next_floor:a" + room}},
		{name: "pitfall", d: nativeMap2(), variant: 4, cell: 'T', npc: []string{"map_pitfall:a", "damage>a=27", "damage>b=27", "fell>b"}},
		{name: "warning", d: nativeMap4(), variant: 1, cell: 'M', npc: []string{"map_maze_warning:a" + room}},
		{name: "remedy table", d: nativeMap5(), variant: 1, cell: 'H', npc: []string{"map_remedy_table:a" + room}},
		{name: "remedy", d: nativeMap5(), variant: 1, cell: 'H', job: jobRemedy, npc: []string{"map_remedy_table:a" + room, "map_remedy_brewed:a" + room}},
		{name: "pulled lever", d: nativeMap5(), variant: 1, cell: 'L', consumed: []string{"L"}, npc: []string{"map_lever_loved:a" + room}},
		{name: "arrows", d: nativeMap5(), variant: 1, cell: 't', npc: []string{"map_arrow_rain:a" + room, "damage>a=72", "damage>b=72", "fell>b"}},
		{name: "sign", d: nativeMap6(), variant: 5, cell: '6', npc: []string{"map_sign=10"}},
		{name: "closed wall", d: nativeMap15(), variant: 2, cell: 'd', bump: true},
		{name: "tomb door", d: nativeMap17(), variant: 1, cell: 'z', actor: []string{"map_tomb_door_locked:a"}},
		{name: "tomb door with the key", d: nativeMap17(), variant: 1, cell: 'z', consumed: []string{"Y"}, actor: []string{"map_tomb_door_opened:a"}},
		{name: "omen without the key", d: nativeMap17(), variant: 2, cell: 'X'},
		{name: "omen", d: nativeMap17(), variant: 2, cell: 'X', consumed: []string{"Y"}, npc: []string{"map_eerie_ahead:a" + room}},
		{name: "rest", d: nativeMap17(), variant: 2, cell: 'n',
			// The fallen b's HP share goes to the mover (_check_party).
			actor: []string{"map_rested:a", "healed>a=180", "healed>a=180", "healed>a=180"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			npc, actor, face := moveFacts(t, c.d, c.variant, c.cell, c.job, c.consumed...)
			if !slices.Equal(npc, c.npc) || !slices.Equal(actor, c.actor) || (face != "") != c.bump {
				t.Fatalf("npc %q actor %q face %q, want %q %q", npc, actor, face, c.npc, c.actor)
			}
		})
	}
}

// Encounters list every enemy after the event's own line, and a chest follows
// in its place.
func TestMoveNarratesSpawnsAndChests(t *testing.T) {
	for _, c := range []struct {
		name  string
		d     Dungeon
		cell  byte
		first []string
	}{
		{"boss", nativeMap1(), 'B', []string{string(NarrateBossPresence)}},
		{"mist", nativeMap3(), 'M', []string{string(NarrateIllusionMist)}},
		{"lever", nativeMap5(), 'L', []string{string(NarrateLeverPulled)}},
	} {
		npc, _, _ := moveFacts(t, c.d, 1, c.cell, "")
		for i, line := range npc {
			want := string(NarrateEnemyListed) + ">"
			switch {
			case i < len(c.first):
				want = c.first[i]
			case i == len(npc)-1:
				want = string(corebattle.NarrateEnemyAppeared) + ">"
			}
			if !strings.HasPrefix(line, want) {
				t.Errorf("%s line %d is %q, want %q", c.name, i, line, want)
			}
		}
		if len(npc) <= len(c.first) {
			t.Errorf("%s listed no enemies: %q", c.name, npc)
		}
	}
	if npc, _, _ := moveFacts(t, eventFloors(), 1, 'C', ""); !slices.Equal(npc, []string{"map_treasure_found:a#探検隊"}) {
		t.Errorf("chest wrote %q", npc)
	}
}

// さいくつ narrates a depleted site on every command.
func TestMineNarratesDepletedSite(t *testing.T) {
	d := nativeMap16()
	s, r := adapterService(d), adapterRun(d, 6, 8, [2]int{100, 100})
	r.MapState = json.RawMessage(`{"site":"B"}`)
	for _, want := range []corebattle.NarrationKind{NarrateMineNothing, NarrateMineDepleted, NarrateMineDepleted} {
		fx, err := s.mine(context.Background(), r, "a")
		if err != nil || len(fx.ResponseNarration) != 1 || fx.ResponseNarration[0].Kind != want {
			t.Fatalf("%+v %v, want %s", fx.ResponseNarration, err, want)
		}
	}
}
