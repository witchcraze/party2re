package dungeon

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// NativeMap5ID is the lever temple (legacy map/5, four initial variants).
const NativeMap5ID = "native-map-5"

// jobRemedy (legacy job 43) deciphers the H table for the acting character
// only; another entry spends nothing.
const jobRemedy = "job-43"

// nativeMap5Grids transcribe map/5/1.cgi–4.cgi with their legacy symbols.
var nativeMap5Grids = [][]string{
	{"S0000IT140t", "0111t111110", "01000000010", "01011101010", "0I01L101000", "01010001101", "0T01I111100", "0101I12100I", "0001IIB1H13"},
	{"S0000ItI40T", "011T1111110", "01000000010", "0T011101010", "0101L101000", "00010001010", "010111I1010", "01t121I10II", "0001BII1H13"},
	{"3000L000000", "01111111110", "01S000010T0", "01011100010", "0101000I000", "t101011T141", "0I0T0H11111", "01010110II1", "000000001B2"},
	{"30000t00000", "01111111110", "01S00001000", "L101110001T", "0101000I000", "0t0101141T1", "01010H11111", "0101t110II1", "0T0000001B2"},
}

// The lever is a once-only boss whose flag also shows every I as a passage;
// I is never impassable (1.cgi:18–20).
var nativeMap5Events = map[byte]mapEvent{
	'I': {action: hiddenEvent{key: 'L'}},
	'L': {action: leverEvent{}, perSymbol: true, keepMark: true},
	'T': {action: partyStatus{corebattle.StatusDeadlyPoison, narrated{NarratePoisonGas, mistEvent{}}}},
	't': {action: narrated{NarrateArrowRain, trapEvent{base: 80}}},
	'H': {action: remedyEvent{}, perSymbol: true},
	'2': {action: treasureEvent{pools: stageTreasures(5, 8)}, perSymbol: true},
	'3': {action: treasureEvent{pools: stageTreasures(5, 8)}, perSymbol: true},
	'4': {action: treasureEvent{pools: stageTreasures(5, 8)}, perSymbol: true},
}

// leverEvent is event_L: the first pull springs its boss; a pulled lever only
// draws one of three lines (1.cgi:41–52).
type leverEvent struct{}

func (leverEvent) apply(n *nativeStep) error {
	if !n.consumed {
		return narrated{NarrateLeverPulled, bossEvent{}}.apply(n)
	}
	switch {
	case 4*n.rng.Float64() > 1:
		n.say(NarrateLeverUsed)
	case 2*n.rng.Float64() > 1:
		n.say(NarrateLeverDisliked)
	default:
		n.say(NarrateLeverLoved)
	}
	return nil
}

// nativeMap5 has round limit 60 and the menu threshold for dungeon 5 (job level 11).
// Each event loads one of stages 5–8 (int(rand(4) + 5)), as map3 does.
func nativeMap5() Dungeon {
	pools := stagePools(5, 8)
	marks := map[byte]string{'L': "★"}
	variants := variantFloors(Floor{Pools: pools, Marks: marks, events: nativeMap5Events}, nativeMap5Grids)
	return Dungeon{
		ID:             NativeMap5ID,
		Name:           "仕掛けの神殿",
		RoundLimit:     60,
		LeaderJobLevel: 11,
		Variants:       variants,
		SummonPool:     stagePool(5),
	}
}

// fullRestore is map5 event_H: every roster member, fallen included, returns
// to full HP and MP.
func fullRestore(r *Run) {
	r.eachAlly(func(a *corebattle.LifetimeActor) {
		if a.MaxHP > a.HP {
			a.HP = a.MaxHP
		}
		if a.MaxMP > a.MP {
			a.MP = a.MaxMP
		}
	})
}
