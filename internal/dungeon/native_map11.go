package dungeon

import "github.com/witchcraze/party2re/internal/runhost"

// NativeMap11ID is the boss corridor (legacy map/11, one layout).
const NativeMap11ID = "native-map-11"

// nativeMap11Grid transcribes map/11/1.cgi: six bosses guard the corridor,
// each flanked by H tables.
var nativeMap11Grid = []string{
	"234", "101", "101", "0A0", "101", "101", "HBH", "101", "101", "HCH", "101",
	"101", "HDH", "101", "101", "HEH", "101", "101", "HFH", "101", "101", "1S1",
}

// nm11Pool is the map file's regular enemies, drawn uniformly by the base
// passage event. トンベリ is replaced (rule 00 §3).
var nm11Pool = nativePool("nm11-corridor")

// nativeMap11Events are map11's events; each treasure loads one of stages
// from..to itself. H is map5's remedy table: only an acting job 43 spends the
// flag. a and b are the two bosses whose lines differ between the maps.
func nativeMap11Events(from, to int, a, b nativeEvent) map[byte]mapEvent {
	treasure := treasureEvent{pools: stageTreasures(from, to), loaded: []runhost.TreasurePools{{}}}
	return map[byte]mapEvent{
		'A': {action: a, perSymbol: true},
		'B': {action: b, perSymbol: true},
		'C': {action: bossEvent{}, perSymbol: true},
		'D': {action: bossEvent{}, perSymbol: true},
		'E': {action: bossEvent{}, perSymbol: true},
		'F': {action: bossEvent{}, perSymbol: true},
		'H': {action: remedyEvent{}, perSymbol: true},
		'2': {action: treasure, perSymbol: true},
		'3': {action: treasure, perSymbol: true},
		'4': {action: treasure, perSymbol: true},
	}
}

// nativeMap11 has round limit 30 and the menu threshold for dungeon 11 (job
// level 23). B–F load the boss of stages 20, 17, 11, 9 and 8.
func nativeMap11() Dungeon {
	bosses := map[byte][]DungeonMonster{'A': nativePool("nm11-boss-a").Bosses} // get_boss_data
	for sym, stage := range map[byte]int{'B': 20, 'C': 17, 'D': 11, 'E': 9, 'F': 8} {
		bosses[sym] = stagePool(stage).Bosses
	}
	marks := map[byte]string{'2': "宝", '3': "宝", '4': "宝", 'A': "◎", 'B': "◎", 'C': "◎", 'D': "◎", 'E': "◎", 'F': "◎"}
	floor := gridFloor(Floor{Pools: []EncounterPool{nm11Pool}, Bosses: bosses, Marks: marks, events: nativeMap11Events(13, 21, announcedBoss, bossEvent{})}, nativeMap11Grid)
	return Dungeon{
		ID:             NativeMap11ID,
		Name:           "試練の回廊",
		RoundLimit:     30,
		LeaderJobLevel: 23,
		Variants:       []Floor{floor},
		SummonPool:     stagePool(11),
	}
}
