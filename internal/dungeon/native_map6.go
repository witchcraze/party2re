package dungeon

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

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
	nm6SilverDrop = DungeonMonster{ID: "nm6-silver-drop", Name: "銀滴スライム", SpeciesID: "monster-004", HP: 8, Attack: 70, Defense: 2500, Agility: 1500, ExpReward: 250, GoldReward: 10,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant: corebattle.Participant{MP: 31},
			Jobs:        corebattle.BattleJobs{JobID: "job-39", SP: 3, OldJobID: "job-99"},
			Temporary:   corebattle.TemporaryNullMagic,
		}),
	}
	nm6Slime = DungeonMonster{ID: "nm6-slime", Name: "スライム", SpeciesID: "monster-002", HP: 500, Attack: 200, Defense: 100, Agility: 500, ExpReward: 50, GoldReward: 30,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant: corebattle.Participant{MP: 149},
			Jobs:        corebattle.BattleJobs{JobID: "job-40", SP: 999, OldSP: 20},
		}),
	}
	nm6SilverKing = DungeonMonster{ID: "nm6-silver-king", Name: "王様流銀スライム", SpeciesID: "monster-517", HP: 25, Attack: 200, Defense: 6000, Agility: 2000, ExpReward: 4000, GoldReward: 100,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant: corebattle.Participant{MP: 299},
			Jobs:        corebattle.BattleJobs{JobID: "job-40", SP: 999, OldJobID: "job-99"},
			Temporary:   corebattle.TemporaryNullMagic,
		}),
	}
	nm6KingSlime = DungeonMonster{ID: "nm6-king-slime", Name: "キングスライム", SpeciesID: "monster-516", HP: 2000, Attack: 250, Defense: 150, Agility: 120, ExpReward: 200, GoldReward: 200,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant: corebattle.Participant{MP: 400},
			Jobs:        corebattle.BattleJobs{JobID: "job-21", SP: 5, OldSP: 20},
			Hit:         150,
			Temporary:   corebattle.TemporaryNullAttack,
		}),
	}
	nm6Chests = []DungeonMonster{
		{ID: "nm6-man-eater", Name: "人食い箱", SpeciesID: "monster-090", HP: 500, Attack: 250, Defense: 35, Agility: 400, ExpReward: 50, GoldReward: 100,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant: corebattle.Participant{MP: 42},
				Jobs:        corebattle.BattleJobs{JobID: "job-92", SP: 30},
				Temporary:   corebattle.TemporaryDouble,
			}),
		},
		{ID: "nm6-mimic", Name: "ミミック", SpeciesID: "monster-091", HP: 700, Attack: 280, Defense: 65, Agility: 600, ExpReward: 60, GoldReward: 150,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant: corebattle.Participant{MP: 68},
				Jobs:        corebattle.BattleJobs{JobID: "job-93", SP: 10},
				Temporary:   corebattle.TemporaryDouble,
			}),
		},
		{ID: "nm6-pandora", Name: "パンドラの魔箱", SpeciesID: "monster-092", HP: 900, Attack: 300, Defense: 95, Agility: 800, ExpReward: 100, GoldReward: 500,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant: corebattle.Participant{MP: 69},
				Jobs:        corebattle.BattleJobs{JobID: "job-93", SP: 20},
				Temporary:   corebattle.TemporaryDouble,
			}),
		},
	}
	nm6Hounds = []DungeonMonster{
		{ID: "nm6-pup-a", Name: "チビベロスA", SpeciesID: "monster-203", HP: 160, Attack: 160, Defense: 90, Agility: 260, ExpReward: 32, GoldReward: 15,
			combat: enemyCombat(corebattle.LifetimeActor{
				Jobs: corebattle.BattleJobs{OldSP: 20},
			}),
		},
		{ID: "nm6-cerberus", Name: "ケルベロス", SpeciesID: "monster-204", HP: 300, Attack: 300, Defense: 100, Agility: 100, ExpReward: 48, GoldReward: 22,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant: corebattle.Participant{MP: 53},
				Jobs:        corebattle.BattleJobs{JobID: "job-29", SP: 20, OldSP: 20},
			}),
		},
		{ID: "nm6-pup-b", Name: "チビベロスB", SpeciesID: "monster-203", HP: 160, Attack: 160, Defense: 90, Agility: 260, ExpReward: 32, GoldReward: 15,
			combat: enemyCombat(corebattle.LifetimeActor{
				Jobs: corebattle.BattleJobs{OldSP: 20},
			}),
		},
	}
	nm6Panthers = []DungeonMonster{
		{ID: "nm6-cub-a", Name: "ベビーレオA", SpeciesID: "monster-206", HP: 150, Attack: 180, Defense: 50, Agility: 300, ExpReward: 30, GoldReward: 18,
			combat: enemyCombat(corebattle.LifetimeActor{
				Jobs: corebattle.BattleJobs{OldSP: 20},
			}),
		},
		{ID: "nm6-shadow-panther", Name: "シャドウパンサー", SpeciesID: "monster-207", HP: 340, Attack: 300, Defense: 30, Agility: 120, ExpReward: 50, GoldReward: 20,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant: corebattle.Participant{MP: 79},
				Jobs:        corebattle.BattleJobs{JobID: "job-21", SP: 20, OldSP: 20},
			}),
		},
		{ID: "nm6-cub-b", Name: "ベビーレオB", SpeciesID: "monster-206", HP: 150, Attack: 180, Defense: 50, Agility: 300, ExpReward: 30, GoldReward: 18,
			combat: enemyCombat(corebattle.LifetimeActor{
				Jobs: corebattle.BattleJobs{OldSP: 20},
			}),
		},
	}
	// _data.cgi redefines every variant's event_X after it is compiled.
	nm6Sages = []DungeonMonster{
		{ID: "nm6-sage-1", Name: "一賢者", SpeciesID: "monster-508", HP: 2000, Attack: 200, Defense: 60, Agility: 200, ExpReward: 600, GoldReward: 200,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant:   corebattle.Participant{MP: 999},
				Jobs:          corebattle.BattleJobs{JobID: "job-51", SP: 80, OldJobID: "job-16", OldSP: 999},
				CrystalReward: 3,
				Temporary:     corebattle.TemporaryNullMagic,
			}),
		},
		{ID: "nm6-sage-2", Name: "二賢者", SpeciesID: "monster-507", HP: 2000, Attack: 200, Defense: 60, Agility: 200, ExpReward: 600, GoldReward: 200,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant:   corebattle.Participant{MP: 999},
				Jobs:          corebattle.BattleJobs{JobID: "job-15", SP: 80, OldJobID: "job-40", OldSP: 50},
				CrystalReward: 3,
				Temporary:     corebattle.TemporaryAbsorbMagic,
			}),
		},
		{ID: "nm6-sage-3", Name: "三賢者", SpeciesID: "monster-509", HP: 2000, Attack: 200, Defense: 60, Agility: 200, ExpReward: 600, GoldReward: 200,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant:   corebattle.Participant{MP: 999},
				Jobs:          corebattle.BattleJobs{JobID: "job-06", SP: 999, OldJobID: "job-19", OldSP: 70},
				CrystalReward: 3,
				Temporary:     corebattle.TemporaryReflectMagic,
			}),
		},
	}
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
