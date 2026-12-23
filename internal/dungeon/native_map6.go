package dungeon

import "github.com/witchcraze/party2re/internal/runhost"

// nativeMap6ID is the choice corridor (legacy map/6, five initial variants).
const nativeMap6ID = "native-map-6"

// nativeMap6Grids transcribe map/6/1.cgi–5.cgi with their legacy symbols.
var nativeMap6Grids = [5][]string{
	{"020", "1X1", "101", "000", "A1B", "050", "101", "101", "000", "C1D", "060", "101", "101", "000", "E1F", "070", "101", "1S1"},
	{"203", "1X1", "101", "000", "A1B", "050", "101", "101", "000", "C1D", "060", "101", "101", "000", "E1F", "070", "101", "1S1"},
	{"203", "1X1", "101", "000", "A1B", "050", "101", "101", "000", "11D", "060", "101", "101", "000", "E1F", "070", "101", "1S1"},
	{"203", "1X1", "101", "000", "A1B", "050", "101", "101", "000", "C11", "060", "101", "101", "000", "E1F", "070", "101", "1S1"},
	{"203", "1X1", "101", "000", "A1B", "050", "101", "101", "000", "C1D", "060", "101", "101", "000", "E1F", "070", "101", "1S1"},
}

// Map-local enemies (map/6/*.cgi get_monster_data*, get_boss_data*, _data.cgi
// event_X), with franchise names replaced as in internal/stagedata.
var (
	nm6SilverDrop = nativeMonster("nm6-silver-drop")
	nm6Slime      = nativeMonster("nm6-slime")
	nm6SilverKing = nativeMonster("nm6-silver-king")
	nm6KingSlime  = nativeMonster("nm6-king-slime")
	nm6Chests     = nativePool("nm6-chests").Bosses
	nm6Hounds     = nativePool("nm6-hounds").Bosses
	nm6Panthers   = nativePool("nm6-panthers").Bosses
	// _data.cgi redefines every variant's event_X after it is compiled.
	nm6Sages = nativePool("nm6-sages").Bosses
)

func fixedMonster(monsters ...DungeonMonster) monsterOutcome { return monsterOutcome{monsters} }

func fixedBoss(roster ...DungeonMonster) bossOutcome { return bossOutcome{roster} }

var (
	stageBoss    = bossOutcome{}
	stageMonster = monsterOutcome{}
	nm6Treasure  = treasureEvent{pools: stageTreasures(7, 11)}
	rock         = narrated{NarrateRockfall, trapEvent{base: 120}}
	rockForeseen = narrated{NarrateRockfall, narrated{line: NarrateRockfallForeseen}}
	rockDodged   = narrated{line: NarrateRockfallDodged}
	trap200      = trapEvent{base: 200, random: true}
	heal100      = healOutcome{base: 100}
)

const (
	goldGain = goldOutcome(1)
	goldLoss = goldOutcome(-1)
)

// signEvent is a once-read question or signboard, by its wording index.
type signEvent int

func (ev signEvent) apply(n *nativeStep) error {
	if !n.consumed {
		n.consume(n.key)
		n.tell(runhost.LoggedNarration{Kind: NarrateSign, Amount: int(ev)})
	}
	return nil
}

// pair binds one side of an exclusive pair; odds 0 always takes first.
func pair(flag string, odds int, first, second nativeEvent) mapEvent {
	return mapEvent{flag: flag, action: choiceEvent{odds: odds, outcomes: [2]nativeEvent{first, second}}}
}

// nativeMap6Choices are each variant's A–F events (map/6/<n>.cgi:35–45).
var nativeMap6Choices = [5]map[byte]mapEvent{
	{
		'A': pair("AB", 3, fixedMonster(nm6SilverDrop), fixedMonster(nm6Slime)),
		'B': pair("AB", 7, fixedMonster(nm6SilverKing), fixedMonster(nm6KingSlime)),
		'C': pair("CD", 2, trap200, goldGain),
		'D': pair("CD", 2, heal100, goldLoss),
		'E': pair("EF", 3, stageBoss, stageMonster),
		'F': pair("EF", 3, rock, rockForeseen),
	},
	{
		'A': pair("AB", 5, nm6Treasure, fixedBoss(nm6Chests...)),
		'B': pair("AB", 3, stageBoss, stageMonster),
		'C': pair("CD", 0, stageBoss, nil),
		'D': pair("CD", 3, stageMonster, rock),
		'E': pair("EF", 0, fixedBoss(nm6Hounds...), nil),
		'F': pair("EF", 0, fixedBoss(nm6Panthers...), nil),
	},
	{
		'A': pair("AB", 0, stageBoss, nil),
		'B': pair("AB", 6, nm6Treasure, fixedBoss(nm6Chests...)),
		'D': pair("CD", 0, narrated{line: NarrateDeadEndPassage}, nil),
		'E': pair("EF", 2, stageBoss, stageMonster),
		'F': pair("EF", 2, rock, rockDodged),
	},
	{
		'A': pair("AB", 0, stageBoss, nil),
		'B': pair("AB", 6, nm6Treasure, fixedBoss(nm6Chests...)),
		'C': pair("CD", 0, narrated{line: NarrateHiddenPassage}, nil),
		'E': pair("EF", 2, stageBoss, stageMonster),
		'F': pair("EF", 2, rock, rockDodged),
	},
	{
		'A': pair("AB", 3, fixedMonster(nm6SilverDrop), fixedMonster(nm6Slime)),
		'B': pair("AB", 7, fixedMonster(nm6SilverKing), fixedMonster(nm6KingSlime)),
		'C': pair("CD", 3, narrated{NarrateCircleReacted, heal100}, rock),
		'D': pair("CD", 3, trap200, heal100),
		'E': pair("EF", 5, nm6Treasure, fixedBoss(nm6Chests...)),
		'F': pair("EF", 3, goldGain, goldLoss),
	},
}

// nativeMap6 has round limit 30 and the menu threshold for dungeon 6 (job
// level 13). Each event loads one of stages 7–11 (_data.cgi: int(rand(5) + 7)).
func nativeMap6() Dungeon {
	pools := stagePools(7, 11)
	variants := make([]Floor, len(nativeMap6Grids))
	for i, rows := range nativeMap6Grids {
		signs := [5]int{0, 3, 6, 6, 9}[i] // 3.cgi and 4.cgi share their signs
		events := map[byte]mapEvent{
			'X': {action: announcedBoss, perSymbol: true},
			'2': {action: nm6Treasure, perSymbol: true},
			'3': {action: nm6Treasure, perSymbol: true},
			'5': {action: signEvent(signs), perSymbol: true},
			'6': {action: signEvent(signs + 1), perSymbol: true},
			'7': {action: signEvent(signs + 2), perSymbol: true},
		}
		for sym, ev := range nativeMap6Choices[i] {
			events[sym] = ev
		}
		marks := map[byte]string{'X': "◎", '2': "宝", '3': "宝"}
		switch i {
		case 2:
			marks['D'] = "■" // the only route, shown as a wall until entered
		case 3:
			marks['C'] = "■"
		}
		variants[i] = gridFloor(Floor{Pools: pools, Marks: marks, Bosses: map[byte][]DungeonMonster{'X': nm6Sages}, events: events}, rows)
	}
	return Dungeon{
		ID:             nativeMap6ID,
		Name:           "選択の回廊",
		RoundLimit:     30,
		LeaderJobLevel: 13,
		Variants:       variants,
		SummonPool:     stagePool(6),
	}
}
