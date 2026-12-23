package dungeon

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// NativeMap10ID is the three-floor sealed tower (legacy map/10).
const NativeMap10ID = "native-map-10"

// nativeMap10Floors transcribe map/10/1.cgi, _1.cgi and __1.cgi; F climbs to
// the next floor at the same coordinate.
var nativeMap10Floors = [][]string{
	{"0F0", "000", "0A0", "101", "101", "101", "1S1"},
	{"101", "101", "101", "101", "0B0", "000", "0F0"},
	{"234", "000", "0C0", "101", "101", "101", "101"},
}

// nm10Pool is _data.cgi's enemies with its appearance weights. Distinctive
// names are replaced (rule 00 §3), reusing the shared catalog's replacements.
var nm10Pool = nativePool("nm10-tower")

// Each floor file defines its own boss group.
var nm10Bosses = [3][]DungeonMonster{
	nativePool("nm10-boss-1").Bosses, nativePool("nm10-boss-2").Bosses, nativePool("nm10-boss-3").Bosses,
}

// Every event, the stairs F included, seals the party's attacks before its
// once guard.
func nativeMap10Events() map[byte]mapEvent {
	seal := func(ev nativeEvent) nativeEvent { return partyStatus{corebattle.StatusPhysicalSeal, ev} }
	treasure := treasureEvent{pools: legacyTreasures( // _data.cgi
		"20..28,32..37,39",
		"20..39",
		"4..6,13,28,29,37,38,40,40,57,60..65,87,104..107,109,109,109")}
	return map[byte]mapEvent{
		'0': {action: seal(spawnEvent{})},
		'F': {action: seal(passageEvent{})},
		'A': {action: seal(bossEvent{}), perSymbol: true},
		'B': {action: seal(bossEvent{}), perSymbol: true},
		'C': {action: seal(announcedBoss), perSymbol: true},
		'2': {action: seal(treasure), perSymbol: true},
		'3': {action: seal(treasure), perSymbol: true},
		'4': {action: seal(treasure), perSymbol: true},
	}
}

// nativeMap10 has round limit 30 on every floor and the menu threshold for
// dungeon 10 (job level 21). Only the first floor is an initial variant.
func nativeMap10() Dungeon {
	const name = "封刃の魔塔"
	events := nativeMap10Events()
	pools := []EncounterPool{nm10Pool}
	floors := [3]Floor{
		{FloorNumber: 1, Name: name + "１階", Marks: map[byte]string{'F': "凸", 'A': "◎"},
			Exits: map[byte]FloorExit{'F': {Variants: []int{2}, say: NarrateNextFloor}}, Bosses: map[byte][]DungeonMonster{'A': nm10Bosses[0]}},
		{FloorNumber: 2, Name: name + "２階", Marks: map[byte]string{'F': "凸", 'B': "◎"},
			Exits: map[byte]FloorExit{'F': {Variants: []int{3}, say: NarrateNextFloor}}, Bosses: map[byte][]DungeonMonster{'B': nm10Bosses[1]}},
		{FloorNumber: 3, Name: name + "３階", Marks: map[byte]string{'2': "宝", '3': "宝", '4': "宝", 'C': "◎"},
			Bosses: map[byte][]DungeonMonster{'C': nm10Bosses[2]}},
	}
	variants := make([]Floor, len(floors))
	for i, f := range floors {
		f.Pools, f.events = pools, events
		variants[i] = gridFloor(f, nativeMap10Floors[i])
	}
	return Dungeon{
		ID:             NativeMap10ID,
		Name:           name,
		RoundLimit:     30,
		LeaderJobLevel: 21,
		Variants:       variants,
		SummonPool:     stagePool(10),
		Initial:        1,
	}
}
