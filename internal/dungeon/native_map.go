package dungeon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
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

// activeFloor resolves the layout saved on a run.
func (s *Service) activeFloor(exp *ActiveExpedition) (Dungeon, Floor, error) {
	d, ok := s.dungeonMap[exp.DungeonID]
	if !ok {
		return Dungeon{}, Floor{}, ErrDungeonNotFound
	}
	idx := exp.MapVariant - 1
	if idx < 0 || idx >= len(d.Variants) {
		return d, Floor{}, errInvalidFloor
	}
	return d, d.Variants[idx], nil
}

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

// moveNative applies one admitted native step: the pre-move revival pass runs
// before the destination's map event is dispatched (legacy vs_dungeon.cgi _susumu).
func (s *Service) moveNative(ctx context.Context, exp *ActiveExpedition, leader, actor *corecharacter.Character, d Dungeon, floor Floor, x, y int) (ExpeditionStepResult, error) {
	// Only an encounter without living members reaches here; the step drops it.
	clearing := exp.Encounter != nil
	exp.Encounter = nil
	revived, err := reviveOnMove(exp, s.rng)
	if err != nil {
		return ExpeditionStepResult{}, err
	}
	cell := floor.Grid[y][x]
	ev := floor.event(cell)
	key := ev.stateKey(cell, x, y)
	n := nativeStep{
		exp: exp, leader: leader, actor: actor, dungeon: d, floor: floor, cell: cell, rng: s.rng,
		key: key, consumed: slices.Contains(exp.ConsumedEvents, key),
		step: StepParams{
			ExpectedExpeditionID: exp.ID,
			ExpectedRevision:     &exp.Revision,
			Combat:               clearing,
			NewX:                 x,
			NewY:                 y,
			RoundDelta:           1,
			StockDrain:           actor.ID,
			Now:                  s.now().UTC(),
		},
	}
	if err := ev.action.apply(&n); err != nil {
		return ExpeditionStepResult{}, err
	}
	return s.finishNative(ctx, &n, revived, x, y)
}

// finishNative resolves a step's battle at (x, y) or commits the step,
// reporting a treasure it created.
func (s *Service) finishNative(ctx context.Context, n *nativeStep, revived map[string]int, x, y int) (ExpeditionStepResult, error) {
	exp, leader := n.exp, n.leader
	var damages map[string]int
	if !n.recovery {
		damages = negate(n.step.MemberHPDeltas)
	}
	if battle := n.battle; battle != nil {
		revived = preCombatDamage(exp, n.step, revived)
		return s.resolveMonsterCombat(ctx, exp, leader, battle.enemies, battle.kind, x, y, battle.key, n.status, revived, n.step, damages)
	}
	addHPDeltas(&n.step, leader.ID, revived)

	out, err := s.commitStep(ctx, exp, leader.ID, n.step)
	if err != nil {
		return ExpeditionStepResult{}, err
	}
	res := ExpeditionStepResult{Expedition: out.Expedition, EventType: EventMove, MemberDamages: damages}
	if out.Expedition.Encounter != nil {
		res.EventType = EventTreasure
	}
	return res, nil
}

// reviveOnMove runs reset_status_all's item-188 revival pass on the saved
// roster before the destination event (vs_dungeon.cgi:93, _battle.cgi:1411–1422).
func reviveOnMove(exp *ActiveExpedition, rng RandomSource) (map[string]int, error) {
	state, ids := rosterState(exp)
	if err := state.ReviveOnAdvance(ids, adaptRandomSource(rng)); err != nil {
		return nil, err
	}
	var hp map[string]int
	for i := range exp.Members {
		if d := state.Actors[i].HP - exp.Members[i].CurrentHP; d != 0 {
			if hp == nil {
				hp = make(map[string]int)
			}
			id := exp.Members[i].CharacterID
			hp[id] = d
			exp.Members[i].CurrentHP = state.Actors[i].HP
			if id == exp.CharacterID {
				exp.CurrentHP = state.Actors[i].HP
			}
		}
	}
	return hp, nil
}

// preCombatDamage applies an event's damage before its fight (map17 v/x
// traps) to the roster the battle starts from, as reviveOnMove does, and
// adds the effective change to deltas for the saved step.
func preCombatDamage(exp *ActiveExpedition, step StepParams, deltas map[string]int) map[string]int {
	apply := func(id string, cur *int, d int) {
		hp := max(*cur+d, 0)
		if hp == *cur {
			return
		}
		if deltas == nil {
			deltas = make(map[string]int)
		}
		deltas[id] += hp - *cur
		*cur = hp
	}
	if len(exp.Members) == 0 {
		apply(exp.CharacterID, &exp.CurrentHP, step.HPDelta)
		return deltas
	}
	for i := range exp.Members {
		m := &exp.Members[i]
		apply(m.CharacterID, &m.CurrentHP, step.MemberHPDeltas[m.CharacterID])
		if m.CharacterID == exp.CharacterID {
			exp.CurrentHP = m.CurrentHP
		}
	}
	return deltas
}

func addHPDeltas(step *StepParams, leaderID string, deltas map[string]int) {
	if len(deltas) == 0 {
		return
	}
	if step.MemberHPDeltas == nil {
		step.MemberHPDeltas = make(map[string]int, len(deltas))
	}
	for id, d := range deltas {
		step.MemberHPDeltas[id] += d
	}
	step.HPDelta += deltas[leaderID]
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

func negate(deltas map[string]int) map[string]int {
	if len(deltas) == 0 {
		return nil
	}
	out := make(map[string]int, len(deltas))
	for id, v := range deltas {
		out[id] = -v
	}
	return out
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
	out := make([]DungeonMonster, int(rng.Float64()*(2.5+0.6*float64(party)))+1)
	for i := range out {
		var no int
		if len(p.Appears) > 0 {
			if no = p.Appears[rng.Intn(len(p.Appears))]; no < 0 || no >= len(p.Monsters) {
				no = 0
			}
		} else {
			no = rng.Intn(len(p.Monsters))
		}
		out[i] = p.Monsters[no].spawn(party, rng)
		if i < maxEncounterEnemies {
			out[i].Name += string(rune('A' + i))
		}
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
