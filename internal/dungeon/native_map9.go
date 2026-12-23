package dungeon

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// NativeMap9ID is the sealed cave (legacy map/9, four initial variants).
const NativeMap9ID = "native-map-9"

// nativeMap9Grids transcribe map/9/1.cgi–4.cgi with their legacy symbols.
var nativeMap9Grids = [][]string{
	{"0100014", "0102010", "0100010", "011A110", "0000000", "1111101", "0301000", "0001000", "0B010C0", "1011101", "000S000"},
	{"0100014", "0102010", "0100010", "011A110", "0000000", "1011111", "0001030", "0001000", "0B010C0", "1011101", "000S000"},
	{"4100010", "0102010", "0100010", "011A110", "0000000", "1011111", "0001030", "0001000", "0B010C0", "1011101", "000S000"},
	{"4100010", "0102010", "0100010", "011A110", "0000000", "1111101", "0301000", "0001000", "0B010C0", "1011101", "000S000"},
}

// nm9Pool is _data.cgi's regular enemies, drawn uniformly, and boss group.
var nm9Pool = nativePool("nm9-cave")

// Every event seals the party's magic before its once guard. B and C load
// one of stages 8–12 (int(rand(5) + 8)) for their boss; A uses _data.cgi's.
func nativeMap9Events() map[byte]mapEvent {
	seal := func(ev nativeEvent) nativeEvent { return partyStatus{corebattle.StatusMagicSeal, ev} }
	stageBosses := stagePools(8, 12)
	treasure := treasureEvent{pools: legacyTreasures( // _data.cgi
		"18..28,33..37",
		"18..31,36..38",
		"4..6,13,28,29,37,38,40,40,57,60..65,87,104..107")}
	return map[byte]mapEvent{
		'0': {action: seal(spawnEvent{})},
		'A': {action: seal(announcedBoss), perSymbol: true},
		'B': {action: seal(bossEvent{pools: stageBosses}), perSymbol: true},
		'C': {action: seal(bossEvent{pools: stageBosses}), perSymbol: true},
		'2': {action: seal(treasure), perSymbol: true},
		'3': {action: seal(treasure), perSymbol: true},
		'4': {action: seal(treasure), perSymbol: true},
	}
}

// nativeMap9 has round limit 60 and the menu threshold for dungeon 9 (job level 19).
func nativeMap9() Dungeon {
	pools := []EncounterPool{nm9Pool}
	marks := map[byte]string{'2': "宝", '3': "宝", '4': "宝", 'A': "◎", 'B': "◎", 'C': "◎"}
	variants := variantFloors(Floor{Pools: pools, Marks: marks, events: nativeMap9Events()}, nativeMap9Grids)
	return Dungeon{
		ID:             NativeMap9ID,
		Name:           "封魔の石窟",
		RoundLimit:     60,
		LeaderJobLevel: 19,
		Variants:       variants,
		SummonPool:     stagePool(9),
	}
}
