package dungeon

import (
	"encoding/json"
	"strings"
)

// NativeMap14ID is the sunken routes (legacy map/14).
const NativeMap14ID = "native-map-14"

// nativeMap14Floors transcribe map/14/1.cgi, _P.cgi, _K.cgi and _T.cgi; the
// variant number is the legacy destination type + 1.
var nativeMap14Floors = [4][]string{
	{"11010001101", "0B01D000000", "10011100001", "01000000001", "011010100E0", "00010S00110", "00110000100", "00000101100", "0C010000A00", "00000110000"},
	{"11111101111", "0010000P9R1", "10100101ab1", "10110001111", "10000101001", "11110111011", "00000000010", "00111911010", "00100001010", "00100R01010"},
	{"111111R1111", "0000019t111", "11011110u11", "0001010v110", "001R0001100", "00091K10101", "11000000000", "11111011110", "00111011000", "00000011000"},
	{"11f011011R1", "001000100j0", "1010010k011", "i000h0000R0", "10100101000", "1R00010o011", "01n10e0000d", "0001l010110", "00000010000", "c01110R101g"},
}

// map14Points are the main floor's points 4–8 in _allot_point's list order.
const map14Points = "ABCDE"

const (
	map14SeaVariant  = 3
	map14ShipVariant = 4
	// _allot_tre omits k, which is always eligible (_T.cgi:33,46,54).
	map14DisablableSites = "cdefghijlno"
)

// routeState holds the active points, their assigned destinations and the
// treasure sites disabled when the ship is first entered.
type routeState struct {
	Active           string         `json:"active"`
	Dest             map[string]int `json:"dest,omitempty"`
	DisabledTreasure string         `json:"disabled_treasure,omitempty"`
}

// allotPoints is _allot_point: three of the five points without replacement.
func allotPoints(rng RandomSource) json.RawMessage {
	return encodeMapState(routeState{Active: drawMap14Sites(map14Points, 3, rng)})
}

func drawMap14Sites(candidates string, count int, rng RandomSource) string {
	left := []byte(candidates)
	drawn := make([]byte, 0, count)
	for range count {
		i := rng.Intn(len(left))
		drawn = append(drawn, left[i])
		left = append(left[:i], left[i+1:]...)
	}
	return string(drawn)
}

type routeEvent struct{}

func (routeEvent) visible(r *Run, cell byte) (bool, error) {
	st, err := decodeMapState[routeState](r.MapState, "map14 route")
	return strings.IndexByte(st.Active, cell) >= 0, err
}

func (ev routeEvent) apply(n *nativeStep) error {
	active, err := ev.visible(n.run, n.cell)
	if err != nil {
		return err
	}
	if !active {
		return baseEvents['0'].action.apply(n)
	}
	v, state, err := routeDestination(n.run, n.cell, n.rng)
	if err != nil {
		return err
	}
	// The coordinate is kept; every point is a passage on every destination.
	n.setFloor(v)
	if v == map14SeaVariant {
		n.say(NarrateDeeperSea)
	} else {
		n.say(NarrateShipFound)
	}
	if state != nil {
		n.run.MapState = state
	}
	return nil
}

// shipSiteEvent is a _T treasure site: half the time a chest from _data.cgi,
// otherwise a mimic fight (_T.cgi:38–51).
type shipSiteEvent struct{}

// Each destination loads its own @treasures (_P.cgi:33, _K.cgi:35, _T.cgi:51).
var (
	nm14PirateTreasure = treasureEvent{pools: legacyTreasures( // _dataP.cgi
		"18..23",
		"24..26",
		"83,160,161,164,165,187,191,191,191,192,192,193,193,193,193,197,197,199,215,263")}
	nm14CanyonTreasure = treasureEvent{pools: legacyTreasures( // _dataK.cgi
		"22..23",
		"25..26",
		"160,161,164,165,187,191,192,192,193,197,199,199,199,215,264")}
	nm14ShipTreasure = treasureEvent{pools: legacyTreasures( // _data.cgi
		"16..21",
		"21..24",
		"83,83,160,161,164,165,187,191,192,193,193,197,199,199,199,215,263")}
)

func (shipSiteEvent) treasure() (treasureEvent, bool) { return nm14ShipTreasure, true }

func (shipSiteEvent) visible(r *Run, cell byte) (bool, error) {
	st, err := decodeMapState[routeState](r.MapState, "map14 route")
	return strings.IndexByte(st.DisabledTreasure, cell) < 0, err
}

func (ev shipSiteEvent) apply(n *nativeStep) error {
	active, err := ev.visible(n.run, n.cell)
	if err != nil || n.consumed || !active {
		return err
	}
	if n.rng.Float64() < 0.5 {
		return nm14ShipTreasure.apply(n)
	}
	roster := []DungeonMonster{nm14Mimic}
	if n.rng.Float64() >= 0.5 {
		roster = nm14ChestGroup
	}
	n.fightRoster(roster, n.key)
	return nil
}

// routeDestination returns the point's destination variant, drawing it on the
// first visit uniformly from the types no point holds yet (get_sub_stage_num).
// The first ship transfer also allocates its disabled sites.
func routeDestination(r *Run, cell byte, rng RandomSource) (int, json.RawMessage, error) {
	st, err := decodeMapState[routeState](r.MapState, "map14 route")
	if err != nil {
		return 0, nil, err
	}
	v, assigned := st.Dest[string(cell)]
	if !assigned {
		var free []int
		for candidate := 2; candidate <= map14ShipVariant; candidate++ {
			held := false
			for _, d := range st.Dest {
				held = held || d == candidate
			}
			if !held {
				free = append(free, candidate)
			}
		}
		v = free[rng.Intn(len(free))]
		if st.Dest == nil {
			st.Dest = map[string]int{}
		}
		st.Dest[string(cell)] = v
	}
	if v == map14ShipVariant && st.DisabledTreasure == "" {
		st.DisabledTreasure = drawMap14Sites(map14DisablableSites, 5, rng)
	} else if assigned {
		return v, nil, nil
	}
	return v, encodeMapState(st), nil
}

// nm14Pools are _data.cgi (main floor and _T), _dataP.cgi and _dataK.cgi with
// their appearance weights and boss rosters; each gives the diver a different
// custom skill. Distinctive names are replaced (rule 00 §3), reusing the shared
// catalog's.
var nm14Pools = [3]EncounterPool{nativePool("nm14-main"), nativePool("nm14-pirate"), nativePool("nm14-canyon")}

var (
	nm14Mimic = nativeMonster("nm14-ship-mimic")
	// nm14ChestGroup is _T.cgi's get_monster_data_tre2; its mimic is slower than the single one.
	nm14ChestGroup = nativePool("nm14-chest-group").Bosses
)

// nativeMap14 has round limit 200 on every floor and the leader job level 30
// of @ex_dungeon. Points route to a destination; R returns to the main floor
// at the same coordinate, which for _P (5,9) and _T (6,9) is a wall the party
// walks out of; 9 only speaks. Legacy's one flag string never collides
// across floors or with S, so separate keys match it (1.cgi:55–75).
func nativeMap14() Dungeon {
	back := map[byte]FloorExit{'R': {Variants: []int{1}, say: NarrateFloorLeft}}
	ship := Floor{FloorNumber: 2, Name: "宝船", Pools: nm14Pools[:1], Exits: back, Marks: map[byte]string{'R': "★"}, events: map[byte]mapEvent{}}
	sites := map14DisablableSites + "k"
	for i := range len(sites) {
		ship.Marks[sites[i]] = "宝"
		ship.events[sites[i]] = mapEvent{action: shipSiteEvent{}, perSymbol: true}
	}
	floors := [4]Floor{
		{Pools: nm14Pools[:1], Marks: map[byte]string{'A': "★", 'B': "★", 'C': "★", 'D': "★", 'E': "★"},
			events: map[byte]mapEvent{'A': {action: routeEvent{}}, 'B': {action: routeEvent{}}, 'C': {action: routeEvent{}}, 'D': {action: routeEvent{}}, 'E': {action: routeEvent{}}}},
		{FloorNumber: 2, Name: "海賊船", Pools: nm14Pools[1:2], Exits: back, Marks: map[byte]string{'P': "◎", 'R': "★", 'a': "宝", 'b': "宝"},
			events: map[byte]mapEvent{'P': {action: announcedBoss, perSymbol: true}, '9': {action: narrated{line: NarrateExitNear}}, 'a': {action: nm14PirateTreasure, perSymbol: true}, 'b': {action: nm14PirateTreasure, perSymbol: true}}},
		{FloorNumber: 2, Name: "深海峡谷最深部", Pools: nm14Pools[2:3], Exits: back, Marks: map[byte]string{'K': "◎", 'R': "★", 't': "宝", 'u': "宝", 'v': "宝"},
			events: map[byte]mapEvent{'K': {action: announcedBoss, perSymbol: true}, '9': {action: narrated{line: NarrateExitNear}}, 't': {action: nm14CanyonTreasure, perSymbol: true}, 'u': {action: nm14CanyonTreasure, perSymbol: true}, 'v': {action: nm14CanyonTreasure, perSymbol: true}}},
		ship,
	}
	variants := make([]Floor, len(floors))
	for i, f := range floors {
		variants[i] = gridFloor(f, nativeMap14Floors[i])
	}
	return Dungeon{
		ID:             NativeMap14ID,
		Name:           "沈没の海峡",
		RoundLimit:     200,
		LeaderJobLevel: 30,
		Variants:       variants,
		SummonPool:     nm14Pools[0],
		Initial:        1,
		newState:       allotPoints,
	}
}
