package dungeon

import (
	"errors"
	"fmt"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// NativeMap0ID is the first native map (legacy map/0, six initial variants).
const NativeMap0ID = "native-map-0"

// nativeMap0 uses the layouts and round limit from map/0/1.cgi–6.cgi and
// stages 0–1 (int(rand(2))). Legacy I and 2 are written H and C.
func nativeMap0() Dungeon {
	grids := [][]string{
		{"0000C", "11B11", "00000", "H1110", "00S00"},
		{"0000C", "11B11", "00000", "0111H", "00S00"},
		{"0H00C", "01B11", "0H000", "01110", "00S00"},
		{"0100C", "01B11", "0H000", "01110", "00S00"},
		{"C0000", "11B11", "00000", "11110", "00S00"},
		{"C0000", "11B11", "00000", "01111", "00S00"},
	}
	variants := variantFloors(Floor{Pools: stagePools(0, 1),
		events: map[byte]mapEvent{'H': {action: hiddenEvent{}}, 'C': {action: treasureEvent{symbol: "2", pools: stageTreasures(0, 1)}}}}, grids)
	return Dungeon{
		ID:          NativeMap0ID,
		Name:        "地下迷路",
		Description: "小さな地下迷路。隠し通路と宝箱、奥に潜む主が待つ。",
		RoundLimit:  20,
		Variants:    variants,
	}
}

// gridFloor completes tmpl with one transcribed grid, deriving its size and
// start; floors without S keep the arriving position. A ragged grid is a
// transcription error and fails catalog construction.
func gridFloor(tmpl Floor, rows []string) Floor {
	if len(rows) == 0 {
		panic("dungeon: empty grid")
	}
	tmpl.Grid, tmpl.Width, tmpl.Height = rows, len(rows[0]), len(rows)
	for y, row := range rows {
		if len(row) != tmpl.Width {
			panic(fmt.Sprintf("dungeon: ragged grid row %d %q", y, row))
		}
		if x := strings.IndexByte(row, cellStart); x >= 0 {
			tmpl.StartX, tmpl.StartY = x, y
		}
	}
	return tmpl
}

// variantFloors builds one initial variant per grid from a shared template.
func variantFloors(tmpl Floor, grids [][]string) []Floor {
	floors := make([]Floor, len(grids))
	for i, rows := range grids {
		floors[i] = gridFloor(tmpl, rows)
	}
	return floors
}

var errInvalidFloor = errors.New("invalid floor index")

type nativeStep struct {
	exp           *ActiveExpedition
	leader, actor *corecharacter.Character
	dungeon       Dungeon
	floor         Floor
	cell          byte
	rng           RandomSource
	key           string
	consumed      bool
	step          StepParams
	battle        *nativeBattle
	recovery      bool
	// status is set on every @partys member, fallen included, whether or not
	// the event spawns (map/9 and map/10 event subs, map3/5/7 event_T); the
	// next move's reset_status_all clears it.
	status corebattle.StatusEffect
	// defaultField is the run's default field the event installs (defaultField.cgi).
	defaultField string
	// treasure is a treasure event's chest source; nil leaves the chests unbound.
	treasure *nativeTreasure
	// wallet is the actor's signed gold change, applied in the command
	// transaction; the Valkey engine drops it (#2890).
	wallet int
}

type nativeBattle struct {
	enemies []DungeonMonster
	kind    TileEventType
	key     string
	// specialField applies the special boss field after the group spawns
	// (createExBossField, _battle.cgi:1476–1532).
	specialField bool
}

// partySize is legacy @partys: the whole roster, fallen members included.
func (n *nativeStep) partySize() int { return max(1, len(n.exp.Members)) }

// fightGroup spawns an ordinary group from pool (add_monster).
func (n *nativeStep) fightGroup(pool EncounterPool, key string) {
	n.battle = &nativeBattle{enemies: pool.group(n.partySize(), n.rng), kind: EventBattle, key: key}
}

// fightRoster spawns every member of a boss roster (add_boss).
func (n *nativeStep) fightRoster(roster []DungeonMonster, key string) {
	n.battle = &nativeBattle{enemies: spawnRoster(roster, n.partySize(), n.rng), kind: EventBoss, key: key}
}

// trapRoll is _trap_d's per-member damage: int(base × (0.9 + rand(0.3))).
// The base may be fractional (map6 rand(200)).
func trapRoll(base float64, rng RandomSource) int {
	return int(base * (0.9 + 0.3*rng.Float64()))
}

// partyTrap hits every roster member; fallen members stay at 0. The run-level
// HP mirrors the leader, as combat keeps it.
func partyTrap(step *StepParams, exp *ActiveExpedition, leaderID string, base float64, rng RandomSource) {
	if len(exp.Members) == 0 {
		step.HPDelta = -trapRoll(base, rng)
		return
	}
	step.MemberHPDeltas = make(map[string]int, len(exp.Members))
	for _, m := range exp.Members {
		step.MemberHPDeltas[m.CharacterID] = -trapRoll(base, rng)
	}
	step.HPDelta = step.MemberHPDeltas[leaderID]
}

// encounterPool draws the content pool for one event; a floor with no or one
// pool draws nothing.
func (n *nativeStep) encounterPool() EncounterPool {
	f := n.floor
	switch len(f.Pools) {
	case 0:
		return EncounterPool{}
	case 1:
		return f.Pools[0]
	}
	return f.Pools[n.rng.Intn(len(f.Pools))]
}

// group is add_monster: int(rand(2.5 + party × 0.6)) + 1 members, each drawn
// through the weighted index list (an unknown index falls back to 0), rolled,
// and named A..H in spawn order.
func (p EncounterPool) group(party int, rng RandomSource) []DungeonMonster {
	templates := make([]corebattle.LifetimeActor, len(p.Monsters))
	for i, m := range p.Monsters {
		templates[i] = m.payload()
	}
	rolled := stagedata.EncounterGroup(templates, p.Appears, party, 1, rng.Float64, rng.Intn)
	out := make([]DungeonMonster, len(rolled))
	for i, a := range rolled {
		if i < stagedata.MaxEncounterEnemies {
			a.Name += string(rune('A' + i))
		}
		out[i] = dungeonMonsterFromActor(a)
	}
	return out
}

// treasureEncounter counts _add_treasure's chests: one per living member, plus
// 1–2 when the mover is job 78. The run host's boxes carry their contents.
func treasureEncounter(exp *ActiveExpedition, actorJob string, rng RandomSource, x, y int) *ActiveEncounter {
	count := 0
	for _, m := range exp.Members {
		if m.CurrentHP > 0 {
			count++
		}
	}
	if len(exp.Members) == 0 && exp.CurrentHP > 0 {
		count = 1
	}
	if actorJob == treasureJob {
		count += 1 + rng.Intn(2)
	}
	if count <= 0 {
		return nil
	}
	return &ActiveEncounter{EventType: EventTreasure, X: x, Y: y, Chests: make([]TreasureChest, count)}
}
