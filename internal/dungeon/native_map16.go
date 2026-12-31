package dungeon

import (
	"slices"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
)

// nativeMap16ID is the crystal mine (legacy map/16).
const nativeMap16ID = "native-map-16"

// nativeMap16Floors transcribe map/16/1.cgi, _1.cgi, __2.cgi and __1.cgi.
var nativeMap16Floors = [4][]string{
	{"11111111", "111D1111", "111d0011", "1100101C", "1X00100c", "12101100", "111S0000", "111110b1", "111111B1"},
	{"1111R111", "1Gg00001", "11001001", "1101Ee01", "11011101", "10Y1210R", "11010001", "110000f1", "111R11F1"},
	{"11111111", "11111111", "11111111", "11111111", "11113111", "11113111", "11113111", "1111V111", "1z33v111"},
	{"11191111", "111H1111", "111h1111", "11131111", "11131111", "111Z1111", "11131111", "11131111", "1333Q111"},
}

// nm16Kinds are the gem-boss kinds; get_kind_from_wday maps Monday–Saturday
// to them in order (_1.cgi:45–52).
var nm16Kinds = []string{"i", "j", "k", "l", "m", "n"}

// nm16Crystals are the backgrounds that light the crystals of each kind met.
var nm16Crystals = map[string]string{"i": "bg_map16_gibeon", "j": "bg_map16_ruby", "k": "bg_map16_sapphire", "l": "bg_map16_emerald", "m": "bg_map16_topaz", "n": "bg_map16_amethyst"}

// nm16Background shows the crystal the original lays on top: of all the kinds
// met, the first in order (map/16/_1.cgi:4–11, __2.cgi:4–11).
func nm16Background(r *Run) (string, error) {
	st, err := decodeMapState[map16State](r.MapState, "map16")
	if err != nil || len(st.Kinds) == 0 {
		return "", err
	}
	return nm16Crystals[slices.Min(st.Kinds)], nil
}

// map16State is the run's map16 progress; X and Y use per-symbol once-keys.
type map16State struct {
	// Site is the active mining site (B–H): entering it sets it and its
	// approach cell clears it.
	Site string `json:"site,omitempty"`
	// SpringUsed means the three springs (R), which share one flag, are empty.
	SpringUsed bool `json:"spring_used,omitempty"`
	// Kinds are the gem-boss kinds spawned this run, recorded at spawn.
	Kinds []string `json:"kinds,omitempty"`
	// Depleted are the sites mining has exhausted for the run.
	Depleted []string `json:"depleted,omitempty"`
	// Gate means V found all six kinds and opened z to __1.
	Gate bool `json:"gate,omitempty"`
}

func (st map16State) depleted(site string) bool { return slices.Contains(st.Depleted, site) }

// nm16Site is a mining site (B–G): entering it activates the site (1.cgi:25,27,29).
type nm16Site struct{}

func (nm16Site) apply(n *nativeStep) error {
	st, err := decodeMapState[map16State](n.run.MapState, "map16")
	if err != nil {
		return err
	}
	st.Site = string(n.cell)
	n.run.MapState = encodeMapState(st)
	return nil
}

// nm16Leave is __1's h: it clears its own site (__1.cgi:27).
type nm16Leave struct{}

func (nm16Leave) apply(n *nativeStep) error {
	st, err := decodeMapState[map16State](n.run.MapState, "map16")
	if err != nil {
		return err
	}
	if st.Site == strings.ToUpper(string(n.cell)) {
		st.Site = ""
		n.run.MapState = encodeMapState(st)
	}
	return nil
}

// nm16Approach is b–g: nm16Leave, then a spawn like the base event_0
// (1.cgi:24,26,28).
type nm16Approach struct{}

func (nm16Approach) apply(n *nativeStep) error {
	if err := (nm16Leave{}).apply(n); err != nil {
		return err
	}
	return spawnEvent{}.apply(n)
}

// nm16Refill is the check that starts every _1 event but the wall and 2: a
// step landing on a multiple of 20 refills the springs (_1.cgi:34–43).
type nm16Refill struct{ nativeEvent }

func (r nm16Refill) apply(n *nativeStep) error {
	if err := nm16RefillSprings(n); err != nil {
		return err
	}
	return r.nativeEvent.apply(n)
}

func nm16RefillSprings(n *nativeStep) error {
	if n.run.Round%20 != 0 {
		return nil
	}
	return nm16Refilled(n)
}

func nm16Refilled(n *nativeStep) error {
	st, err := decodeMapState[map16State](n.run.MapState, "map16")
	if err != nil || !st.SpringUsed {
		return err
	}
	st.SpringUsed = false
	n.run.MapState = encodeMapState(st)
	return nil
}

// nm16Spring is R: after the refill check, while the springs are full, it
// empties them and heals the party's HP and MP with base 100 (_1.cgi:34). It
// runs the check itself so its dynamic mark stays visible.
type nm16Spring struct{}

func (nm16Spring) mark(r *Run, _ byte) (string, error) {
	st, err := decodeMapState[map16State](r.MapState, "map16")
	if err != nil {
		return "", err
	}
	if st.SpringUsed {
		return "□", nil
	}
	return "○", nil
}

func (nm16Spring) apply(n *nativeStep) error {
	if err := nm16RefillSprings(n); err != nil {
		return err
	}
	st, err := decodeMapState[map16State](n.run.MapState, "map16")
	if err != nil || st.SpringUsed {
		return err
	}
	n.say(NarrateSpring)
	if err := partyHeal(n.run, n.actor, 100, n.rng); err != nil {
		return err
	}
	if err := partyMPHeal(n.run, n.actor, 100, n.rng); err != nil {
		return err
	}
	st.SpringUsed = true
	n.run.MapState = encodeMapState(st)
	return nil
}

// nm16Field is _1's event_0: before Y a spawn at 1/3; after Y, at 1/6 a gem
// boss of an unrecorded kind (an ordinary group once all are recorded), else
// a spawn at 1/3 (_1.cgi:35,63–70).
type nm16Field struct{}

func (nm16Field) apply(n *nativeStep) error {
	if slices.Contains(n.run.ConsumedEvents, "Y") && 6*n.rng.Float64() < 1 {
		st, err := decodeMapState[map16State](n.run.MapState, "map16")
		if err != nil {
			return err
		}
		left := slices.DeleteFunc(slices.Clone(nm16Kinds), func(k string) bool { return slices.Contains(st.Kinds, k) })
		if len(left) == 0 {
			n.fightGroup(n.encounterPool(), "")
			return nil
		}
		kind := left[n.rng.Intn(len(left))]
		st.Kinds = append(st.Kinds, kind)
		n.run.MapState = encodeMapState(st)
		n.say(NarrateBossPresence)
		n.fightRoster([]DungeonMonster{nm16GemBosses[kind]}, "")
		return nil
	}
	if 3*n.rng.Float64() < 1 {
		n.fightGroup(n.encounterPool(), "")
	}
	return nil
}

// nm16Weekday is get_kind_from_wday in JST: Monday–Saturday give i–n; Sunday
// draws int(rand(6)), where 0 gives no kind and 1–5 give i–m (_1.cgi:72–76).
func nm16Weekday(t time.Time, rng RandomSource) string {
	w := int(t.In(timer.JST).Weekday())
	if w == 0 {
		w = rng.Intn(6)
	}
	if w == 0 {
		return ""
	}
	return nm16Kinds[w-1]
}

// nm16Herald is Y: once, the weekday's gem boss, or __data.cgi's knights
// without a kind (_1.cgi:43).
type nm16Herald struct{}

func (nm16Herald) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	roster := nm16Knights
	if kind := nm16Weekday(n.now, n.rng); kind != "" {
		st, err := decodeMapState[map16State](n.run.MapState, "map16")
		if err != nil {
			return err
		}
		st.Kinds = append(st.Kinds, kind)
		n.run.MapState = encodeMapState(st)
		roster = []DungeonMonster{nm16GemBosses[kind]}
	}
	n.fightRoster(roster, n.key)
	return nil
}

// nm16Descent is _1's 2: it always refills the springs, then descends to
// __2 (_1.cgi:36).
type nm16Descent struct{}

func (nm16Descent) apply(n *nativeStep) error {
	if err := nm16Refilled(n); err != nil {
		return err
	}
	return passageEvent{}.apply(n)
}

// nm16Gate is V: once, the final demon with all six kinds recorded, which
// opens z, else the ghost-knight group (__2.cgi:37).
type nm16Gate struct{}

func (nm16Gate) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	st, err := decodeMapState[map16State](n.run.MapState, "map16")
	if err != nil {
		return err
	}
	if len(st.Kinds) < len(nm16Kinds) {
		n.fightRoster(nm16Ghosts, n.key)
		return nil
	}
	st.Gate = true
	n.run.MapState = encodeMapState(st)
	n.fightRoster([]DungeonMonster{nm16Morion}, n.key)
	return nil
}

// nm16Seal is z: once opened, every entry moves the party to __1 at the same
// coordinate with sealed as the run's default field (__2.cgi:39–45).
type nm16Seal struct{}

func (nm16Seal) mark(r *Run, _ byte) (string, error) {
	st, err := decodeMapState[map16State](r.MapState, "map16")
	if err != nil || !st.Gate {
		return "×", err
	}
	return "●", nil
}

func (nm16Seal) apply(n *nativeStep) error {
	st, err := decodeMapState[map16State](n.run.MapState, "map16")
	if err != nil {
		return err
	}
	if !st.Gate {
		n.say(NarrateOddHollow)
		return nil
	}
	n.run.Battle.Fields.Default = "sealed"
	return passageEvent{}.apply(n)
}

// nm16SealBoss is Z: once, sealed as the default field, ___data.cgi's group,
// then the special boss field for the run (__1.cgi:29).
type nm16SealBoss struct{}

func (nm16SealBoss) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	n.run.Battle.Fields.Default = "sealed"
	n.fightRoster(nm16Hydras, n.key)
	n.battle.specialField = true
	return nil
}

// The floors' @treasures tables: _data.cgi, __data.cgi, __2.cgi's
// get_treasure_data and ___data.cgi. None holds weapons or armor.
var (
	nm16MainTreasure   = treasureEvent{pools: nativeTreasures("nm16-main")}
	nm16SpringTreasure = treasureEvent{pools: nativeTreasures("nm16-spring")}
	// __2.cgi loads __data.cgi; only v replaces it for its own draw.
	nm16GateTreasure   = treasureEvent{pools: nativeTreasures("nm16-gate"), loaded: nm16SpringTreasure.pools}
	nm16SealedTreasure = treasureEvent{pools: nativeTreasures("nm16-sealed")}
)

// nm16Mine is saikutu at the active, undepleted site (1.cgi:56–77, the same
// in _1.cgi:97–118). On __1 (sealed) it always uncovers treasure and
// depletes at 1/3 (__1.cgi:51–59). The first true branch wins: rand(6) < 1 finds nothing,
// rand(4) < 1 digs up a crystal-rock group, otherwise a party treasure from
// the floor's table. Each outcome then depletes the site with its own odds:
// 1/4, 1/3 or 1/2.
type nm16Mine struct {
	crystal DungeonMonster
	sealed  bool
	table   treasureEvent
}

// treasure is the floor's table, which job 78's retry at a site also loads.
func (m nm16Mine) treasure() (treasureEvent, bool) { return m.table, true }

func (m nm16Mine) apply(n *nativeStep) error {
	st, err := decodeMapState[map16State](n.run.MapState, "map16")
	if err != nil {
		return err
	}
	odds := 4.0
	switch {
	case m.sealed:
		m.dig(n)
		odds = 3
	case 6*n.rng.Float64() < 1:
		n.say(NarrateMineNothing)
	case 4*n.rng.Float64() < 1:
		n.say(NarrateMineMonster)
		n.fightGroup(EncounterPool{Monsters: []DungeonMonster{m.crystal}}, "")
		odds = 3
	default:
		m.dig(n)
		odds = 2
	}
	if odds*n.rng.Float64() < 1 {
		st.Depleted = append(st.Depleted, st.Site)
		n.run.MapState = encodeMapState(st)
	}
	return nil
}

// dig is _add_treasure, then _reset_event: every member's next opening needs
// no pocket, even at this symbol (1.cgi:79–83; regist_you_data sets the
// actor's own field, lib/system.cgi:861–867).
func (m nm16Mine) dig(n *nativeStep) {
	n.findTreasure(m.table.draw(n.cell, n.rng))
	n.treasure.reset = true
	n.treasure.count = treasureCount(n.run, n.actor.JobID, n.rng)
}

// nativeMap16 starts on the main floor; every floor has limit 150. Variant 2
// is _1, 3 is __2 and 4 is __1. Neither sealed floor has random encounters.
func nativeMap16() Dungeon {
	site := mapEvent{action: nm16Site{}}
	approach := mapEvent{action: nm16Approach{}}
	main := Floor{
		Pools: []EncounterPool{nm16MainPool},
		mine:  nm16Mine{crystal: nm16MainCrystal, table: nm16MainTreasure},
		Exits: map[byte]FloorExit{'2': {Variants: []int{2}, say: NarrateDeeperIn}},
		Marks: map[byte]string{'X': "◎", 'B': "★", 'C': "★", 'D': "★", '2': "凸"},
		events: map[byte]mapEvent{
			'B': site, 'C': site, 'D': site, 'b': approach, 'c': approach, 'd': approach,
			'X': {action: narrated{NarrateBossPresence, fixedMonster(nm16MainCrystal)}, perSymbol: true},
		},
	}
	refill := func(ev nativeEvent) mapEvent { return mapEvent{action: nm16Refill{ev}} }
	spring := Floor{
		FloorNumber: 2,
		Pools:       []EncounterPool{nm16SpringPool},
		SummonPool:  nm16SpringPool,
		background:  nm16Background,
		mine:        nm16Mine{crystal: nm16SpringCrystal, table: nm16SpringTreasure},
		Exits:       map[byte]FloorExit{'2': {Variants: []int{3}, say: NarrateDeeperIn}},
		Marks:       map[byte]string{'Y': "◎", 'E': "★", 'F': "★", 'G': "★", '2': "凸"},
		events: map[byte]mapEvent{
			'2': {action: nm16Descent{}},
			'0': refill(nm16Field{}), 'R': {action: nm16Spring{}},
			'E': refill(nm16Site{}), 'F': refill(nm16Site{}), 'G': refill(nm16Site{}),
			'e': refill(nm16Approach{}), 'f': refill(nm16Approach{}), 'g': refill(nm16Approach{}),
			'Y': {action: nm16Refill{narrated{NarrateBossPresence, nm16Herald{}}}, perSymbol: true},
		},
	}
	gate := Floor{
		FloorNumber: 3,
		Exits:       map[byte]FloorExit{'z': {Variants: []int{4}, say: NarrateFeetGlow}},
		Marks:       map[byte]string{'V': "★", 'v': "宝"},
		background:  nm16Background,
		events: map[byte]mapEvent{
			'V': {action: narrated{NarrateBossPresence, nm16Gate{}}, perSymbol: true}, 'z': {action: nm16Seal{}},
			'v': {action: nm16GateTreasure, perSymbol: true},
		},
	}
	sealed := Floor{
		FloorNumber: 4,
		Name:        "封印結界",
		SummonPool:  nm16SealedPool,
		mine:        nm16Mine{sealed: true, table: nm16SealedTreasure},
		Marks:       map[byte]string{'Z': "◎", 'H': "★", 'Q': "○", '9': "宝"},
		events: map[byte]mapEvent{
			'H': {action: nm16Site{}}, 'h': {action: nm16Leave{}},
			'Z': {action: narrated{NarrateBossPresence, nm16SealBoss{}}, perSymbol: true}, 'Q': {action: narrated{NarrateMagicCircle, recoveryOutcome{base: 300}}, perSymbol: true},
			'9': {action: fixedTreasureEvent{item: "item-266", retry: nm16SealedTreasure}, perSymbol: true}, // @fixed_treasures
		},
	}
	tmpls := [4]Floor{main, spring, gate, sealed}
	variants := make([]Floor, len(tmpls))
	for i, f := range tmpls {
		variants[i] = gridFloor(f, nativeMap16Floors[i])
	}
	return Dungeon{
		ID:         nativeMap16ID,
		Name:       "水晶鉱山",
		RoundLimit: 150,
		Variants:   variants,
		SummonPool: nm16MainPool,
		Initial:    1,
		Once:       true,
	}
}
