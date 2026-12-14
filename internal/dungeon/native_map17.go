package dungeon

import (
	"slices"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// NativeMap17ID is the pharaoh's tomb (legacy map/17).
const NativeMap17ID = "native-map-17"

// nativeMap17Floors transcribe map/17/1.cgi, _1.cgi, _2.cgi, _3.cgi and __1.cgi.
var nativeMap17Floors = [5][]string{
	{"U000000000009000900U", "01111111111111111110", "01111111111111111110", "011U000000009000U110", "01100090079000900110", "01190111111111109110", "01100100000000100110", "01109100000000190110", "01100100111100100110", "011081001w0100160110", "011001001Z0100100110", "01109100100100190110", "011001001z1100100110", "0119010b10000U109110", "0110011B121111100110", "01100000011000900110", "011U0090011S0000U110", "91111111111111111119", "01111111111111111110", "U000000011000000000U"},
	{"u011111111111111iI0u", "00111111111111111000", "H0111111111111111111", "h11u001111111110u111", "11100Kk1111111100111", "11111111111111100111", "1111111111111111V111", "1111111111111111v111", "1111111111111111v111", "1111111110011111v111", "111111111Y011111V111", "111111111n0111110111", "11111111101111110111", "111j11111Xxxxu110111", "111J0111111111100111", "11100111111111100110", "111u011111111110u111", "11111111111111111111", "0000000Vvvvv00000000", "u000000111110000000u"},
	{"u011111111111111iI0u", "00111111111111111000", "H0111111111111111111", "h11u001111111100u111", "111000VvvvV000000111", "11111111111111111111", "11111111111111111111", "11111111111111111111", "11111111111111111111", "11111111100111111111", "111111111Y0111111111", "111111111n0111110111", "11111111101111111111", "111j11111Xxxxu11k111", "111J011111111110K111", "11100111111111100110", "111u011111111110u111", "11111111111111111111", "0000000Vvvvv00000000", "u000000111110000000u"},
	{"u011111111111111iI0u", "00111111111111111000", "H0111111111111111111", "h11u011111111100u111", "1110011111111jJ00111", "11100111111111111111", "11101111111111111111", "11101111111111111111", "11101111111111111111", "111V1111100111111111", "111v11111Y0111111111", "111v11111n0111111111", "111v1111101111111111", "111V11111Xxxxu11k111", "1110011111111110K111", "11100111111111100110", "111u011111111110u111", "11111111111111111111", "0000000Vvvvv00000000", "u000000111110000000u"},
	{"11111111111111111111", "11111111111111111111", "11111111111111111111", "11111111111111111111", "11111111111111111111", "11111111111111111111", "11111111111111111111", "11111111111111111111", "11111111D0OE11111111", "11111111L00011111111", "11111111000M11111111", "11111111GQ0F11111111", "11111111111111111111", "11111111111111111111", "111111111U1111111111", "11111111100111111111", "111111111N0111111111", "11111111111111111111", "11111111111111111111", "11111111111111111111"},
}

// map17State is the run's map17 progress; once-events use per-symbol keys.
type map17State struct {
	// Under is the underground floor (1–3) the first stair drew.
	Under int `json:"under,omitempty"`
	// Raised records that the switch walls (9) stand.
	Raised bool `json:"raised,omitempty"`
}

// nm17Spawn is the main floor's event_0: an encounter when 5r ≤ t, where t is
// 1 plus the j/k treasures visited, or 0 once the key is held (1.cgi:51–53,62).
// Passing b switches the pool to ___data.cgi (1.cgi:172–177).
type nm17Spawn struct{}

func (nm17Spawn) apply(n *nativeStep) error {
	t := 1 + nm17Visits(n.run)
	if slices.Contains(n.run.ConsumedEvents, "Y") {
		t = 0
	}
	if 5*n.rng.Float64() > float64(t) {
		return nil
	}
	pool := nm17Outer
	if slices.Contains(n.run.ConsumedEvents, "b") {
		pool = nm17Inner
	}
	n.fightGroup(pool, "")
	return nil
}

// nm17Visits counts the j/k treasures visited, whatever they held.
func nm17Visits(r *Run) int {
	t := 0
	for _, k := range r.ConsumedEvents {
		if k == "j" || k == "k" {
			t++
		}
	}
	return t
}

// nm17Raisable is a 9 cell: a passage without encounters, or a wall while
// the switch walls stand (1.cgi:4,63–68).
type nm17Raisable struct{}

func (nm17Raisable) apply(*nativeStep) error { return nil }

func (nm17Raisable) closed(r *Run) (bool, error) {
	st, err := decodeMapState[map17State](r.MapState, "map17")
	return st.Raised, err
}

func (ev nm17Raisable) wallShown(r *Run) (bool, error) { return ev.closed(r) }

// nm17Gate is B: its boss once, then after b a wall whose bump puts the party
// one row north (--$py) with the round spent (1.cgi:117–131).
type nm17Gate struct{ roster []DungeonMonster }

func (ev nm17Gate) apply(n *nativeStep) error {
	if slices.Contains(n.run.ConsumedEvents, "b") {
		n.run.PosY--
		n.bump()
		return nil
	}
	return narrated{NarrateBossPresence, fixedBoss(ev.roster...)}.apply(n)
}

func (nm17Gate) wallShown(r *Run) (bool, error) {
	return slices.Contains(r.ConsumedEvents, "b"), nil
}

// nm17Seal is b: once, it installs den as the run's default field (1.cgi:133).
type nm17Seal struct{}

func (nm17Seal) apply(n *nativeStep) error {
	if !n.consumed {
		n.run.Battle.Fields.Default = "den"
		n.consume(n.key)
	}
	return nil
}

// nm17Stairs is U: the first use draws _1–_3 for the run and every stair
// reuses it, keeping the coordinate (1.cgi:162–170).
type nm17Stairs struct{}

func (nm17Stairs) apply(n *nativeStep) error {
	st, err := decodeMapState[map17State](n.run.MapState, "map17")
	if err != nil {
		return err
	}
	if st.Under == 0 {
		st.Under = 1 + n.rng.Intn(3)
		n.run.MapState = encodeMapState(st)
	}
	n.setFloor(1 + st.Under)
	n.say(NarrateDownstairs)
	return nil
}

// nm17Switch is switch(num, x, y) (1.cgi:77–98): once, the first true branch
// of lower walls, nothing, raise walls, warp, or falling treasure.
type nm17Switch struct{ x, y int }

func (ev nm17Switch) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	st, err := decodeMapState[map17State](n.run.MapState, "map17")
	if err != nil {
		return err
	}
	n.consume(n.key)
	n.say(NarrateHollowPushed)
	switch {
	case st.Raised && 2*n.rng.Float64() < 1:
		st.Raised = false
		n.say(NarrateWallsLowered)
	case 3*n.rng.Float64() < 1:
		n.say(NarrateHollowNothing)
	case !st.Raised && 4*n.rng.Float64() < 1:
		st.Raised = true
		n.say(NarrateWallsRaised)
	case 2*n.rng.Float64() < 1:
		n.run.PosX, n.run.PosY = ev.x, ev.y
		n.say(NarrateHollowWarp)
	default:
		n.say(NarrateChestFell)
		n.findTreasure(nm17OuterTreasure.draw(n.cell, n.rng))
		n.treasure.count = treasureCount(n.run, n.actor.JobID, n.rng)
	}
	n.run.MapState = encodeMapState(st)
	return nil
}

func (nm17Switch) treasure() (treasureEvent, bool) { return nm17OuterTreasure, true }

var (
	// nm17OuterTreasure is __data.cgi's @treasures. The main and underground
	// floors load it until b is passed, ___data.cgi's after (1.cgi:172–177,
	// _1.cgi:102–106), but none of their treasures is reachable after b.
	nm17OuterTreasure = treasureEvent{pools: legacyTreasures("13,18,23,24,30,33,35", "16,19,22,25,26,35,37,38", "260,261,16..32,37..40,72..75,105,106,150,168,199,251,252")}
	// nm17RoomTreasure is ___data.cgi's @treasures, which __1 loads; it
	// repeats 258–261.
	nm17RoomTreasure = treasureEvent{pools: legacyTreasures("30,33,35", "35,37,38", "260,261,260,261,258,259,258,259,258,259,258,259,249,216,206,199,194,168,118,119,116,103..107,87,28,29,40,23,265")}
)

// nm17Door is z: with the key every entry opens it, else the party returns to
// its only approach with the round spent (1.cgi:134–144). It keeps no flag, so
// its mark stays.
type nm17Door struct{}

func (nm17Door) apply(n *nativeStep) error {
	if slices.Contains(n.run.ConsumedEvents, "Y") {
		n.sayActor(NarrateTombDoorOpened)
		return nil
	}
	n.run.PosX, n.run.PosY = n.prevX, n.prevY
	n.sayActor(NarrateTombDoorLocked)
	return nil
}

// nm17Omen is X: it warns on every entry while the key is held (_1.cgi:51).
type nm17Omen struct{}

func (nm17Omen) apply(n *nativeStep) error {
	if slices.Contains(n.run.ConsumedEvents, "Y") {
		n.say(NarrateEerieAhead)
	}
	return nil
}

// nm17Pair is h/i or j/k: the visit is recorded either way, then a treasure
// if rand(2) < 1 or the partner was visited, else the boss (_1.cgi:57–99).
type nm17Pair struct {
	partner string
	boss    DungeonMonster
}

func (ev nm17Pair) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	if 2*n.rng.Float64() < 1 || slices.Contains(n.run.ConsumedEvents, ev.partner) {
		return nm17OuterTreasure.apply(n)
	}
	return fixedBoss(ev.boss).apply(n)
}

func (nm17Pair) treasure() (treasureEvent, bool) { return nm17OuterTreasure, true }

// nm17Ambush is v (every entry) or, once the key is held, x: _trap_d(100)
// when rand(odds) < 1, then the boss (_1.cgi:52,54).
type nm17Ambush struct {
	odds    float64
	needKey bool
	boss    DungeonMonster
}

func (ev nm17Ambush) apply(n *nativeStep) error {
	if ev.needKey && !slices.Contains(n.run.ConsumedEvents, "Y") {
		return nil
	}
	n.say(NarrateAmbush)
	if ev.odds*n.rng.Float64() < 1 {
		n.trap(100)
	} else {
		n.say(NarrateAmbushDodged)
	}
	n.fightRoster([]DungeonMonster{ev.boss}, "")
	return nil
}

// nm17Rest is n and N: once, _heals(base, '無') then _item_mp_heals(base).
type nm17Rest struct {
	base float64
	line corebattle.NarrationKind
}

func (ev nm17Rest) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	n.sayActor(ev.line)
	if err := partyHeal(n.run, n.actor, ev.base, n.rng); err != nil {
		return err
	}
	itemMPHeal(n.run, ev.base, n.rng)
	n.consume(n.key)
	return nil
}

// itemMPHeal is _item_mp_heals(base) without an element: each living member
// regains int(base × (0.9 + rand(0.3))) MP up to max, with no field or status
// processing, unlike _mp_hs (lib/_skill.cgi:10570–10586).
func itemMPHeal(r *Run, base float64, rng RandomSource) {
	r.eachAlly(func(a *corebattle.LifetimeActor) {
		if a.HP <= 0 {
			return
		}
		v := int(base * (0.9 + 0.3*rng.Float64()))
		if m := min(a.MP+v, a.MaxMP); m > a.MP {
			a.MP = m
		}
		r.Battle.Narrate(corebattle.Narration{Kind: corebattle.NarrateHealed, Target: a.ID, Stat: corebattle.StatMP, Amount: v})
	})
}

// nm17Ascent is w: after Z, its boss and the move to the secret room at the
// same coordinate, saved together (1.cgi:153–160).
type nm17Ascent struct{}

func (nm17Ascent) visible(r *Run, _ byte) (bool, error) {
	return slices.Contains(r.ConsumedEvents, "Z"), nil
}

func (nm17Ascent) apply(n *nativeStep) error {
	if !slices.Contains(n.run.ConsumedEvents, "Z") {
		return nil
	}
	n.setFloor(5)
	n.say(NarrateDreadAscent)
	n.fightRoster([]DungeonMonster{nm17Necro}, "")
	return nil
}

// nm17Vault is a secret-room treasure shown from `show` visited j/k and
// opened only from `open`; a closed one stays shown and unspent (__1.cgi:32–55).
type nm17Vault struct{ open, show int }

func (ev nm17Vault) visible(r *Run, _ byte) (bool, error) {
	return nm17Visits(r) >= ev.show, nil
}

func (ev nm17Vault) apply(n *nativeStep) error {
	if n.consumed || nm17Visits(n.run) < ev.open {
		return nil
	}
	return nm17RoomTreasure.apply(n)
}

func (nm17Vault) treasure() (treasureEvent, bool) { return nm17RoomTreasure, true }

// nm17Underground binds the three underground floors' shared events.
var nm17Underground = map[byte]mapEvent{
	'0': {action: passageEvent{}},
	'H': {action: narrated{NarrateGraveRobber, fixedMonster(nm17Robber)}, perSymbol: true},
	'I': {action: narrated{NarrateGraveRobber, fixedMonster(nm17Robber)}, perSymbol: true},
	'J': {action: narrated{NarrateGraveRobber, fixedMonster(nm17RobberChief)}, perSymbol: true},
	'K': {action: narrated{NarrateGraveRobber, fixedMonster(nm17RobberChief)}, perSymbol: true},
	'h': {action: nm17Pair{partner: "i", boss: nm17Outer.Monsters[4]}, perSymbol: true},
	'i': {action: nm17Pair{partner: "h", boss: nm17Outer.Monsters[4]}, perSymbol: true},
	'j': {action: nm17Pair{partner: "k", boss: nm17Inner.Monsters[3]}, perSymbol: true},
	'k': {action: nm17Pair{partner: "j", boss: nm17Inner.Monsters[3]}, perSymbol: true},
	'V': {action: narrated{NarrateEerieAhead, keyEvent{}}, perSymbol: true},
	'v': {action: nm17Ambush{odds: 2, boss: nm17Mask}},
	'x': {action: nm17Ambush{odds: 4, needKey: true, boss: nm17GreatMask}},
	'X': {action: nm17Omen{}},
	'Y': {action: narrated{NarrateTombKey, keyEvent{}}, perSymbol: true},
	'n': {action: nm17Rest{base: 200, line: NarrateRested}, perSymbol: true},
}

// nativeMap17 has the leader job level 40 of @ex_dungeon and limit 200 on
// every floor. Variants 2–4 are the underground floors, 5 the secret room.
// Passing b is the only way inward and nothing leads back, so j/k count for
// the secret room only if visited first. The outer stairs reach only pockets
// without a band stair: h, i, H, I, the bottom v corridor and the outer 9
// cells are never entered, and switches 3–5, A/a/C and P have no cell.
func nativeMap17() Dungeon {
	passage := mapEvent{action: passageEvent{}}
	main := Floor{
		Exits: map[byte]FloorExit{'2': {Variants: []int{5}, say: NarrateHiddenStairs}},
		Marks: map[byte]string{'6': "◇", '7': "◇", '8': "◇", 'B': "◎", 'U': "凹", 'z': "扉", '2': "■", 'Z': "◎", 'w': "凸"},
		events: map[byte]mapEvent{
			'0': {action: nm17Spawn{}}, '9': {action: nm17Raisable{}},
			'B': {action: nm17Gate{roster: nm17Guardians}, perSymbol: true}, 'b': {action: narrated{NarrateWallAppeared, nm17Seal{}}, perSymbol: true},
			'U': {action: nm17Stairs{}}, 'z': {action: nm17Door{}},
			'6': {action: nm17Switch{x: 6, y: 3}, perSymbol: true},
			'7': {action: nm17Switch{x: 4, y: 10}, perSymbol: true},
			'8': {action: nm17Switch{x: 8, y: 16}, perSymbol: true},
			'Z': {action: narrated{NarrateBossPresence, fixedBoss(nm17Pharaohs...)}, perSymbol: true}, 'w': {action: nm17Ascent{}},
		},
	}
	// The three underground floors share their events, and their passages
	// spawn nothing (event_0 is empty), as in the secret room.
	under := Floor{
		FloorNumber: 2,
		Exits:       map[byte]FloorExit{'u': {Variants: []int{1}, say: NarrateUpstairs}},
		Marks:       map[byte]string{'u': "凸", 'V': "◇", 'Y': "○", 'h': "宝", 'i': "宝", 'j': "宝", 'k': "宝", 'n': "☆"},
		events:      nm17Underground,
	}
	room := Floor{
		FloorNumber: 2,
		Name:        "王墓の秘室",
		Exits:       map[byte]FloorExit{'U': {Variants: []int{1}, say: NarrateDownstairs}},
		Marks:       map[byte]string{'D': "宝", 'E': "宝", 'F': "宝", 'G': "宝", 'L': "宝", 'M': "宝", 'Q': "宝", 'O': "宝", 'N': "☆", 'U': "凹"},
		events: map[byte]mapEvent{
			'0': passage, 'D': {action: fixedTreasureEvent{item: "item-265", retry: nm17RoomTreasure}, perSymbol: true}, // @fixed_treasures
			'E': {action: nm17RoomTreasure, perSymbol: true}, 'F': {action: nm17RoomTreasure, perSymbol: true}, 'G': {action: nm17RoomTreasure, perSymbol: true},
			'L': {action: nm17Vault{open: 1, show: 1}, perSymbol: true}, 'M': {action: nm17Vault{open: 2, show: 1}, perSymbol: true},
			'Q': {action: nm17Vault{open: 3, show: 2}, perSymbol: true}, 'O': {action: nm17Vault{open: 4, show: 2}, perSymbol: true},
			'N': {action: nm17Rest{base: 300, line: NarrateRestedWell}, perSymbol: true},
		},
	}
	tmpls := [5]Floor{main, under, under, under, room}
	variants := make([]Floor, len(tmpls))
	for i, f := range tmpls {
		variants[i] = gridFloor(f, nativeMap17Floors[i])
	}
	return Dungeon{
		ID:             NativeMap17ID,
		Name:           "王墓",
		RoundLimit:     200,
		LeaderJobLevel: 40,
		Variants:       variants,
		NoSummons:      true,
		Initial:        1,
	}
}
