package dungeon

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// map13Marks are the destination floors' marks; normal adds Z.
func map13Marks() map[byte]string {
	return map[byte]string{'Q': "○", 'V': "◎", 'b': "宝", 'c': "宝", 'd': "宝", 'e': "宝", 'f': "宝", 'g': "宝", 'h': "宝"}
}

// map13EXFloor is _EX.cgi: Q is the first event, so its L is 3 + k; the
// treasures are ungated and h holds @fixed_treasures' item 268.
func map13EXFloor() Floor {
	events := map[byte]mapEvent{
		'Q': {action: narrated{NarrateMagicCircle, map13Recovery{}}, perSymbol: true},
		'V': {action: narrated{NarrateBossPresence, map13MainBoss{roster: nm13EXBosses, phantomLord: nm13EXLordID}}, perSymbol: true},
		'h': {action: fixedTreasureEvent{item: "item-268", retry: nm13EXTreasure}, perSymbol: true},
	}
	for _, c := range "bcdefg" {
		events[byte(c)] = mapEvent{action: nm13EXTreasure, perSymbol: true}
	}
	return Floor{FloorNumber: 2, Pools: nm13Pools[1:], Marks: map13Marks(), events: events}
}

// nm13EXTreasure is _data_EX.cgi's @treasures (_EX.cgi:64).
var nm13EXTreasure = treasureEvent{pools: legacyTreasures(
	"30,34,35",
	"35,37,38",
	"87,104,104,107,107,126,183,185,195,204,204,204,211,268")}

const nm13EXLordID = "nm13-discuis"

// nm13EXBosses is _data_EX.cgi's @bosses: the lord between its phantoms.
var nm13EXBosses = func() []DungeonMonster {
	phantom := func(letter, id, item string) DungeonMonster {
		return nativeEnemy(id, "ディスキュイス@ファントム"+letter, 12000, 550, 380, 300, 2000, 300, corebattle.LifetimeActor{
			SpeciesID:     "monster-919_EX_Phantom",
			Participant:   corebattle.Participant{MP: 10000, ItemDefinitionIDs: []string{item}},
			Jobs:          npcJobs("job-444", 0, "job-400", 0),
			Hit:           444,
			CrystalReward: 10,
			Temporary:     corebattle.TemporaryDeflect,
		})
	}
	lord := nativeEnemy(nm13EXLordID, "ディスキュイス", 44000, 640, 444, 444, 10000, 10000, corebattle.LifetimeActor{
		SpeciesID:     "monster-919_EX",
		Participant:   corebattle.Participant{MP: 44444, MaxMP: 99999, ItemDefinitionIDs: []string{"item-204"}},
		Jobs:          npcJobs("job-444", 999, "", 0),
		Hit:           444,
		CrystalReward: 999,
	})
	return []DungeonMonster{phantom("A", "nm13-discuis-phantom-a", "item-192"), lord, phantom("B", "nm13-discuis-phantom-b", "item-206")}
}()
