package dungeon

import "maps"

// NativeMap12ID is the second boss corridor (legacy map/12, one layout).
const NativeMap12ID = "native-map-12"

// map/12/1.cgi repeats map11's layout, regular enemies and H tables; only the
// bosses and treasure stages differ. 片翼の天使 is replaced (rule 00 §3).
var nm12Bosses = map[byte][]DungeonMonster{
	'A': nativePool("nm12-boss-a").Bosses, // get_boss_data2
	'B': nativePool("nm12-boss-b").Bosses, // get_boss_data
}

// nativeMap12 has round limit 30 and the menu threshold for dungeon 12 (job
// level 25). C–F load the boss of stages 13, 18, 12 and 10.
func nativeMap12() Dungeon {
	bosses := maps.Clone(nm12Bosses)
	for sym, stage := range map[byte]int{'C': 13, 'D': 18, 'E': 12, 'F': 10} {
		bosses[sym] = stagePool(stage).Bosses
	}
	marks := map[byte]string{'2': "宝", '3': "宝", '4': "宝", 'A': "◎", 'B': "◎", 'C': "◎", 'D': "◎", 'E': "◎", 'F': "◎"}
	floor := gridFloor(Floor{Pools: []EncounterPool{nm11Pool}, Bosses: bosses, Marks: marks, events: nativeMap11Events(14, 21, narrated{NarrateStrongerPresence, bossEvent{}}, announcedBoss)}, nativeMap11Grid)
	return Dungeon{
		ID:             NativeMap12ID,
		Name:           "深淵の回廊",
		RoundLimit:     30,
		LeaderJobLevel: 25,
		Variants:       []Floor{floor},
		SummonPool:     stagePool(12),
	}
}
