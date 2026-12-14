package dungeon

import (
	"encoding/json"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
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

// Distinctive names are replaced (rule 00 §3), reusing the shared catalog's.
var (
	nm14Helmfish = DungeonMonster{ID: "nm14-helmfish", Name: "ヘルムフィッシュ", SpeciesID: "monster-1102", HP: 138, Attack: 98, Defense: 132, Agility: 95, ExpReward: 41, GoldReward: 8,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant: corebattle.Participant{MP: 84},
			Jobs:        corebattle.BattleJobs{JobID: "job-07", SP: 2, OldJobID: "job-21", OldSP: 20},
		}),
	}
	nm14Turtle = DungeonMonster{ID: "nm14-turtle-warrior", Name: "亀戦士", SpeciesID: "monster-217", HP: 118, Attack: 101, Defense: 111, Agility: 42, ExpReward: 37, GoldReward: 22,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant: corebattle.Participant{MP: 72},
			Jobs:        corebattle.BattleJobs{JobID: "job-01", SP: 50, OldJobID: "job-07", OldSP: 2},
		}),
	}
	nm14Marine = DungeonMonster{ID: "nm14-sea-slime", Name: "海原スライム", SpeciesID: "monster-1101", HP: 142, Attack: 88, Defense: 138, Agility: 53, ExpReward: 38, GoldReward: 25,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant: corebattle.Participant{MP: 76},
			Jobs:        corebattle.BattleJobs{JobID: "job-03", SP: 17, OldJobID: "job-41", OldSP: 100},
		}),
	}
	nm14Mimic = DungeonMonster{ID: "nm14-ship-mimic", Name: "ミミック", SpeciesID: "monster-091", HP: 300, Attack: 280, Defense: 65, Agility: 600, ExpReward: 40, GoldReward: 100,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant: corebattle.Participant{MP: 68},
			Jobs:        corebattle.BattleJobs{JobID: "job-93", SP: 10},
			Temporary:   corebattle.TemporaryDouble,
		}),
	}
	// nm14ChestGroup is _T.cgi's get_monster_data_tre2; its mimic is slower than the single one.
	nm14ChestGroup = []DungeonMonster{
		{ID: "nm14-man-eater", Name: "人食い箱", SpeciesID: "monster-090", HP: 100, Attack: 250, Defense: 35, Agility: 100, ExpReward: 20, GoldReward: 70,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant: corebattle.Participant{MP: 42},
				Jobs:        corebattle.BattleJobs{JobID: "job-92", SP: 30},
				Temporary:   corebattle.TemporaryDouble,
			}),
		},
		{ID: "nm14-group-mimic", Name: "ミミック", SpeciesID: "monster-091", HP: 300, Attack: 280, Defense: 65, Agility: 200, ExpReward: 40, GoldReward: 100,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant: corebattle.Participant{MP: 68},
				Jobs:        corebattle.BattleJobs{JobID: "job-93", SP: 10},
				Temporary:   corebattle.TemporaryDouble,
			}),
		},
		{ID: "nm14-armored-chest", Name: "魔装の宝箱", SpeciesID: "monster-092", HP: 500, Attack: 300, Defense: 95, Agility: 400, ExpReward: 70, GoldReward: 200,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant: corebattle.Participant{MP: 69},
				Jobs:        corebattle.BattleJobs{JobID: "job-93", SP: 20},
				Temporary:   corebattle.TemporaryDouble,
			}),
		},
	}
)

// nm14Skeleton and nm14Kraken flank the P and K bosses (_dataP.cgi, _dataK.cgi).
func nm14Skeleton(suffix string) DungeonMonster {
	return DungeonMonster{ID: "nm14-pirate-skeleton-" + strings.ToLower(suffix), Name: "カイゾクガイコツ" + suffix, SpeciesID: "monster-1103", HP: 330, Attack: 148, Defense: 47, Agility: 86, ExpReward: 70, GoldReward: 43,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant:   corebattle.Participant{MP: 102},
			Jobs:          corebattle.BattleJobs{JobID: "job-81", SP: 55},
			CrystalReward: 1,
		}),
	}
}

func nm14Kraken(suffix string) DungeonMonster {
	return DungeonMonster{ID: "nm14-emerald-kraken-" + strings.ToLower(suffix), Name: "エメラルドクラーケン" + suffix, SpeciesID: "monster-1109", HP: 1500, Attack: 230, Defense: 160, Agility: 80, ExpReward: 480, GoldReward: 300,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant:   corebattle.Participant{MP: 250},
			Jobs:          corebattle.BattleJobs{JobID: "job-76", SP: 190, OldJobID: "job-20", OldSP: 10},
			Hit:           444,
			CrystalReward: 3,
		}),
	}
}

// Map14 loads a different custom skill for the diver at each destination.
func map14Diver(loadout corebattle.NPCLoadout) DungeonMonster {
	return DungeonMonster{ID: "nm14-diver-chick", Name: "ダイバーピヨコ", SpeciesID: "monster-1107", HP: 250, Attack: 150, Defense: 101, Agility: 108, ExpReward: 54, GoldReward: 54,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant: corebattle.Participant{MP: 97, CMP: 80},
			Jobs:        corebattle.BattleJobs{JobID: "job-44", SP: 120, OldJobID: "job-10", OldSP: 1},
			NPCLoadout:  &loadout,
		}),
	}
}

// nm14Pools are _data.cgi (main floor and _T), _dataP.cgi and _dataK.cgi with
// their appearance weights and boss rosters.
var nm14Pools = [3]EncounterPool{
	{
		Monsters: []DungeonMonster{
			{ID: "nm14-numb-jelly", Name: "麻痺クラゲ", SpeciesID: "monster-012", HP: 106, Attack: 97, Defense: 43, Agility: 67, ExpReward: 32, GoldReward: 23,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 43},
					Jobs:        corebattle.BattleJobs{JobID: "job-91", SP: 20},
				}),
			},
			nm14Marine,
			{ID: "nm14-shell-slime", Name: "シェルスライム", SpeciesID: "monster-015", HP: 85, Attack: 90, Defense: 130, Agility: 40, ExpReward: 34, GoldReward: 29,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 89},
					Jobs:        corebattle.BattleJobs{JobID: "job-39", SP: 16},
				}),
			},
			nm14Helmfish,
			map14Diver(corebattle.NPCLoadout{
				Source: "ff97fc5:map/14/_data.cgi:74", CustomName: "ダイビングクロスチョップ",
				Gems: [3]string{"gem_sky_atk_1"}, GemCosts: [3]int{29},
			}),
			nm14Turtle,
		},
		Appears: []int{0, 0, 0, 1, 1, 2, 2, 2, 3, 3, 3, 4, 5, 5, 5},
	},
	{
		Monsters: []DungeonMonster{
			{ID: "nm14-pirate-skeleton", Name: "カイゾクガイコツ", SpeciesID: "monster-1103", HP: 154, Attack: 108, Defense: 20, Agility: 76, ExpReward: 41, GoldReward: 36,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 42},
					Jobs:        corebattle.BattleJobs{JobID: "job-81", SP: 55},
				}),
			},
			nm14Helmfish,
			map14Diver(corebattle.NPCLoadout{
				Source: "ff97fc5:map/14/_dataP.cgi:98", CustomName: "スーパーダイビングクロスチョップ",
				Gems: [3]string{"gem_sky_atk_1", "gem_regen_1"}, GemCosts: [3]int{29, 16},
			}),
			nm14Turtle,
		},
		Appears: []int{0, 0, 0, 0, 0, 1, 1, 2, 3},
		Bosses: []DungeonMonster{nm14Skeleton("A"), {ID: "nm14-captain-skeleton", Name: "キャプテンガイコツ", SpeciesID: "monster-1104", HP: 1500, Attack: 248, Defense: 82, Agility: 140, ExpReward: 500, GoldReward: 320,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant:   corebattle.Participant{MP: 548},
				Jobs:          corebattle.BattleJobs{JobID: "job-81", SP: 130, OldJobID: "job-02", OldSP: 20},
				CrystalReward: 3,
				Temporary:     corebattle.TemporaryNullMagic,
			}),
		}, nm14Skeleton("B")},
	},
	{
		Monsters: []DungeonMonster{
			nm14Marine,
			{ID: "nm14-cleio", Name: "クレイオー", SpeciesID: "monster-1105", HP: 15, Attack: 35, Defense: 1200, Agility: 600, ExpReward: 200, GoldReward: 500,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 89, ItemDefinitionIDs: []string{"item-148"}},
					Jobs:        corebattle.BattleJobs{JobID: "job-13", SP: 100, OldJobID: "job-14", OldSP: 45},
					Temporary:   corebattle.TemporaryNullMagic,
				}),
			},
			nm14Helmfish,
			{ID: "nm14-luminous-tentacles", Name: "ルミナステンタクルス", SpeciesID: "monster-1106", HP: 147, Attack: 118, Defense: 72, Agility: 15, ExpReward: 45, GoldReward: 20,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 93},
					Jobs:        corebattle.BattleJobs{JobID: "job-34", SP: 30, OldJobID: "job-76", OldSP: 10},
				}),
			},
			map14Diver(corebattle.NPCLoadout{
				Source: "ff97fc5:map/14/_dataK.cgi:141", CustomName: "ウルトラダイビングクロスチョップ",
				Gems: [3]string{"gem_sky_atk_1", "gem_crisis_strike"}, GemCosts: [3]int{29, 22},
			}),
			{ID: "nm14-light-jaws-shell", Name: "ライトジョーズシェル", SpeciesID: "monster-1108", HP: 320, Attack: 170, Defense: 200, Agility: 10, ExpReward: 62, GoldReward: 90,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 208},
					Jobs:        corebattle.BattleJobs{JobID: "job-403", SP: 40, OldJobID: "job-51", OldSP: 110},
					Temporary:   corebattle.TemporaryNullMagic,
				}),
			},
		},
		Appears: []int{0, 0, 0, 1, 2, 2, 2, 3, 3, 4, 5},
		Bosses: []DungeonMonster{nm14Kraken("A"), {ID: "nm14-leviakel", Name: "リヴァイケル", SpeciesID: "monster-1110", HP: 5800, Attack: 300, Defense: 200, Agility: 160, ExpReward: 800, GoldReward: 1000,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant:   corebattle.Participant{MP: 1500},
				Jobs:          corebattle.BattleJobs{JobID: "job-403", SP: 190, OldJobID: "job-83", OldSP: 35},
				Hit:           444,
				CrystalReward: 8,
				Temporary:     corebattle.TemporaryDeflect,
			}),
		}, nm14Kraken("B")},
	},
}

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
