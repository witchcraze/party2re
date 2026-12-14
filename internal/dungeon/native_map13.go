package dungeon

import (
	"math/bits"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

// NativeMap13ID is the channel puzzle (legacy map/13).
const NativeMap13ID = "native-map-13"

// nativeMap13Floors transcribe map/13/1.cgi, _1.cgi and _EX.cgi.
var nativeMap13Floors = [3][]string{
	{"111111111", "111101111", "11R000W11", "110000011", "1000C0001", "110000011", "11B0A0Y11", "1111S1111", "111111111"},
	{"1111h1111", "111feg111", "111cdb111", "1111V1111", "1111Q1111", "1111Z1111", "111101111", "111111111", "111111111"},
	{"1111h1111", "111feg111", "111cdb111", "1111V1111", "1111Q1111", "111101111", "111101111", "111111111", "111111111"},
}

const (
	map13Normal = 2
	map13EX     = 3
)

// map13Channels are the channel bits in @color's column order (B, Y, R, W),
// so @color index i is the mask i+1 (1.cgi:21–38).
var map13Channels = [4]struct {
	cell byte
	bit  uint8
	name string
	// color names the legacy star color; the projection has no color.
	color string
}{{'B', 8, "blue", "青"}, {'Y', 4, "yellow", "黄"}, {'R', 2, "red", "赤"}, {'W', 1, "white", "白"}}

func map13Bit(cell byte) uint8 {
	for _, c := range map13Channels {
		if c.cell == cell {
			return c.bit
		}
	}
	return 0
}

// map13State is the main floor's puzzle. The selected route is the run's
// map variant, and nothing changes after the transfer because no path returns.
type map13State struct {
	Channels  uint8 `json:"channels,omitempty"`
	Target    uint8 `json:"target,omitempty"`
	Activated bool  `json:"activated,omitempty"`
	// Disclosed is the target the altar last showed; Rerolled marks a reroll since.
	Disclosed uint8 `json:"disclosed,omitempty"`
	Rerolled  bool  `json:"rerolled,omitempty"`
}

// drawMap13Target is int(rand(15)) over the nonempty combinations.
func drawMap13Target(rng RandomSource) uint8 { return uint8(rng.Intn(15)) + 1 }

// map13Channel toggles its channel with no draw and no once flag (1.cgi:59–62).
type map13Channel struct{}

func (map13Channel) apply(n *nativeStep) error {
	st, err := decodeMapState[map13State](n.run.MapState, "map13")
	if err != nil {
		return err
	}
	bit := map13Bit(n.cell)
	st.Channels ^= bit
	kind := NarrateChannelDimmed
	if st.Channels&bit != 0 {
		kind = NarrateChannelLit
	}
	for _, c := range map13Channels {
		if c.cell == n.cell {
			n.tell(runhost.LoggedNarration{Kind: kind, Name: c.name})
		}
	}
	n.run.MapState = encodeMapState(st)
	return nil
}

// mark shows an active channel by its color (1.cgi:41–44).
func (map13Channel) mark(r *Run, cell byte) (string, error) {
	st, err := decodeMapState[map13State](r.MapState, "map13")
	if err != nil || st.Channels&map13Bit(cell) == 0 {
		return "☆", err
	}
	for _, c := range map13Channels {
		if c.cell == cell {
			return c.color, nil
		}
	}
	return "☆", nil
}

// map13Reroll always redraws the target (1.cgi:63). Before activation the
// altar's first draw supersedes it, because the last digit run wins (1.cgi:48–49).
type map13Reroll struct{}

func (map13Reroll) apply(n *nativeStep) error {
	st, err := decodeMapState[map13State](n.run.MapState, "map13")
	if err != nil {
		return err
	}
	st.Target, st.Rerolled = drawMap13Target(n.rng), st.Disclosed != 0
	n.say(NarrateMagicShifted)
	n.run.MapState = encodeMapState(st)
	return nil
}

// map13Altar activates on its first visit, then compares in the same step: a
// mismatch discloses the target, a match transfers at the same coordinate
// (1.cgi:47–58). Its removal and return branches are unreachable because no
// path leads back.
type map13Altar struct{}

func (map13Altar) apply(n *nativeStep) error {
	st, err := decodeMapState[map13State](n.run.MapState, "map13")
	if err != nil {
		return err
	}
	if !st.Activated {
		st.Activated, st.Target = true, drawMap13Target(n.rng)
		n.say(NarrateMagicReleased)
	}
	if st.Channels != st.Target {
		st.Disclosed, st.Rerolled = st.Target, false
		n.tell(runhost.LoggedNarration{Kind: NarrateFadedCircle, Amount: int(st.Target)})
	} else {
		route := map13Route(bits.OnesCount8(st.Channels), n.partySize(), n.rng)
		n.setFloor(route)
		if route == map13EX {
			n.say(NarrateDarkLightWrapped)
		} else {
			n.say(NarrateLightWrapped)
		}
	}
	n.run.MapState = encodeMapState(st)
	return nil
}

// map13Route is _is_EX for k active channels and an n-member roster, fallen
// members included: EX when n ≥ 5 or k = 4, else with k ≥ rand(5) for n ≥ 2
// (1.cgi:68–83). n ≥ 5 needs allied NPC members.
func map13Route(k, n int, rng RandomSource) int {
	if n >= 5 || k == 4 || n >= 2 && float64(k) >= 5*rng.Float64() {
		return map13EX
	}
	return map13Normal
}

// map13Disclosure projects the disclosed target on the main floor only.
func map13Disclosure(r *Run) (*ChannelTarget, error) {
	if r.MapVariant != 1 {
		return nil, nil
	}
	st, err := decodeMapState[map13State](r.MapState, "map13")
	if err != nil || st.Disclosed == 0 {
		return nil, err
	}
	out := &ChannelTarget{Channels: []string{}, RerolledSince: st.Rerolled}
	for _, c := range map13Channels {
		if st.Disclosed&c.bit != 0 {
			out.Channels = append(out.Channels, c.name)
		}
	}
	return out, nil
}

// nm13Pools are _data.cgi (main floor and _1) and _data_EX.cgi. The normal
// route's boss rosters are map-owned below.
var nm13Pools = [2]EncounterPool{
	{
		Monsters: []DungeonMonster{
			{ID: "nm13-magic-doll", Name: "マジックドール", SpeciesID: "monster-910", HP: 260, Attack: 220, Defense: 140, Agility: 250, ExpReward: 111, GoldReward: 88,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 200, ItemDefinitionIDs: []string{"item-143"}},
					Jobs:        corebattle.BattleJobs{JobID: "job-15", SP: 999, OldJobID: "job-06", OldSP: 999},
				}),
			},
			{ID: "nm13-dark-doll", Name: "ダークドール", SpeciesID: "monster-911", HP: 300, Attack: 250, Defense: 220, Agility: 300, ExpReward: 150, GoldReward: 96,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 250, CMP: 300, ItemDefinitionIDs: []string{"item-143"}},
					Jobs:        corebattle.BattleJobs{JobID: "job-75", SP: 999, OldJobID: "job-15", OldSP: 999},
					NPCLoadout: &corebattle.NPCLoadout{Source: "ff97fc5:map/13/_data.cgi:98", CustomName: "グラッジレイ",
						Gems: [3]string{"gem_magic_atk_sky", "gem_inflict_confusion"}, GemCosts: [3]int{26, 6}},
				}),
			},
			{ID: "nm13-empusa", Name: "エンプーサ", SpeciesID: "monster-913", HP: 230, Attack: 270, Defense: 100, Agility: 320, ExpReward: 103, GoldReward: 77,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 200},
					Jobs:        corebattle.BattleJobs{JobID: "job-08", SP: 24, OldJobID: "job-79", OldSP: 999},
				}),
			},
			{ID: "nm13-gargoyle", Name: "ガーゴイル", SpeciesID: "monster-915", HP: 400, Attack: 300, Defense: 70, Agility: 410, ExpReward: 194, GoldReward: 4,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 300},
					Jobs:        corebattle.BattleJobs{JobID: "job-56", SP: 999, OldJobID: "job-36", OldSP: 999},
				}),
			},
			{ID: "nm13-cursed-book", Name: "呪いの書", SpeciesID: "monster-914", HP: 280, Attack: 230, Defense: 270, Agility: 100, ExpReward: 121, GoldReward: 500,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 400, CMP: 200, ItemDefinitionIDs: []string{"item-143"}},
					Jobs:        corebattle.BattleJobs{JobID: "job-29", SP: 999},
					Temporary:   corebattle.TemporaryReflectAttack,
					NPCLoadout: &corebattle.NPCLoadout{Source: "ff97fc5:map/13/_data.cgi:152", CustomName: "あふれるのろい",
						Gems: [3]string{"gem_inflict_seal_atk", "gem_inflict_seal_magic", "gem_inflict_seal_act"}, GemCosts: [3]int{6, 6, 6}},
				}),
			},
			nm13Envoy,
			{ID: "nm13-skull-crow", Name: "スカルクロウ", SpeciesID: "monster-912", HP: 240, Attack: 180, Defense: 280, Agility: 60, ExpReward: 99, GoldReward: 68,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 370, CMP: 10},
					Jobs:        corebattle.BattleJobs{JobID: "job-40", SP: 999, OldJobID: "job-39", OldSP: 999},
					Temporary:   corebattle.TemporaryNullBreath,
					NPCLoadout: &corebattle.NPCLoadout{Source: "ff97fc5:map/13/_data.cgi:192", CustomName: "とっこうファイアー",
						Gems: [3]string{"gem_kamikaze_sky"}, GemCosts: [3]int{9}},
				}),
			},
			{ID: "nm13-crocter", Name: "クロクター", SpeciesID: "monster-950", HP: 450, Attack: 200, Defense: 350, Agility: 190, ExpReward: 147, GoldReward: 200,
				combat: enemyCombat(corebattle.LifetimeActor{
					Participant: corebattle.Participant{MP: 680, ItemDefinitionIDs: []string{"item-158"}},
					Jobs:        corebattle.BattleJobs{JobID: "job-29", SP: 999, OldJobID: "job-30", OldSP: 999},
					Temporary:   corebattle.TemporaryNullMagic,
				}),
			},
		},
		Appears: []int{0, 0, 0, 0, 1, 1, 2, 2, 2, 3, 3, 3, 4, 4, 5, 6, 6, 6, 6, 7, 7},
	},
	{Monsters: []DungeonMonster{nm13Envoy}},
}

var nm13Envoy = DungeonMonster{ID: "nm13-phantom-envoy", Name: "幻魔のつかい", SpeciesID: "monster-918", HP: 550, Attack: 350, Defense: 380, Agility: 200, ExpReward: 444, GoldReward: 4,
	combat: enemyCombat(corebattle.LifetimeActor{
		Participant: corebattle.Participant{MP: 500, ItemDefinitionIDs: []string{"item-144"}},
		Jobs:        corebattle.BattleJobs{JobID: "job-404", SP: 999, OldJobID: "job-53", OldSP: 120},
		Temporary:   corebattle.TemporaryNullAttack,
	}),
}

// map13Level is L, the non-digit flags at request start (_1.cgi:21–25): 3 + k
// from the main floor plus every destination event consumed, the run's only
// once flags.
func map13Level(r *Run) (int, error) {
	st, err := decodeMapState[map13State](r.MapState, "map13")
	return 3 + bits.OnesCount8(st.Channels) + len(r.ConsumedEvents), err
}

// map13AltBoss is Z: once, the first single boss iff rand(10) > L − 1, else
// the second, with no special field (_1.cgi:89–94).
type map13AltBoss struct{}

func (map13AltBoss) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	l, err := map13Level(n.run)
	if err != nil {
		return err
	}
	boss := nm13Chick
	if 10*n.rng.Float64() > float64(l-1) {
		boss = nm13Angel
	}
	n.fightRoster([]DungeonMonster{boss}, n.key)
	return nil
}

// map13Recovery is Q: once, HP then MP with independent bases (rand(20) + 25) × L
// (_1.cgi:96–102).
type map13Recovery struct{}

func (map13Recovery) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	l, err := map13Level(n.run)
	if err != nil {
		return err
	}
	return n.recoverParty(func() float64 { return (20*n.rng.Float64() + 25) * float64(l) })
}

// map13MainBoss is V: once, the boss group, then the special boss field for
// the rest of the run (_1.cgi:39–45). EX first installs the phantom default
// field, whose redirect protects phantomLord (_EX.cgi:39–46).
type map13MainBoss struct {
	roster      []DungeonMonster
	phantomLord string
}

func (ev map13MainBoss) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	if ev.phantomLord != "" {
		n.run.Battle.Fields.Default = "phantom"
	}
	n.fightRoster(ev.roster, n.key)
	n.battle.specialField, n.battle.phantomLord = true, ev.phantomLord
	return nil
}

// map13Treasure is available only while open holds for the frozen channels.
// An unavailable cell is a passage that sets no flag and shows no treasure
// (_1.cgi:28–34,47–87). Chests draw from _data.cgi (_1.cgi:105).
type map13Treasure struct{ open func(map13State) bool }

var nm13Treasure = treasureEvent{pools: legacyTreasures(
	"30,34,35",
	"35,37,38",
	"87,87,104,104,107,107,126,126,126,183,183,185,185,195,195,204,249,266")}

func (map13Treasure) treasure() (treasureEvent, bool) { return nm13Treasure, true }

func (ev map13Treasure) visible(r *Run, _ byte) (bool, error) {
	st, err := decodeMapState[map13State](r.MapState, "map13")
	return err == nil && ev.open(st), err
}

func (ev map13Treasure) apply(n *nativeStep) error {
	if ok, err := ev.visible(n.run, n.cell); !ok {
		return err
	}
	return nm13Treasure.apply(n)
}

func map13Lit(cell byte) map13Treasure {
	return map13Treasure{func(st map13State) bool { return st.Channels&map13Bit(cell) != 0 }}
}

func map13MoreThan(k int) map13Treasure {
	return map13Treasure{func(st map13State) bool { return bits.OnesCount8(st.Channels) > k }}
}

// nm13Bosses is _data.cgi's @bosses, which V spawns. A repeated ite key keeps
// its last value in the Perl hash.
var nm13Bosses = func() []DungeonMonster {
	phantom := func(letter, oldJob, item string) DungeonMonster {
		return DungeonMonster{ID: "nm13-phantom-" + strings.ToLower(letter), Name: "エクキュイス@ファントム" + letter, SpeciesID: "monster-919_Phantom",
			HP: 5500, Attack: 444, Defense: 280, Agility: 200, ExpReward: 1111, GoldReward: 111,
			combat: enemyCombat(corebattle.LifetimeActor{
				Participant:   corebattle.Participant{MP: 10000, ItemDefinitionIDs: []string{item}},
				Jobs:          corebattle.BattleJobs{JobID: "job-400", OldJobID: oldJob, OldSP: 999},
				Hit:           444,
				CrystalReward: 5,
				Temporary:     corebattle.TemporaryDeflect,
			}),
		}
	}
	lord := DungeonMonster{ID: "nm13-exquis", Name: "エクキュイス", SpeciesID: "monster-919", HP: 18000, Attack: 544, Defense: 344, Agility: 244, ExpReward: 4444, GoldReward: 444,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant:   corebattle.Participant{MP: 44444, MaxMP: 99999, ItemDefinitionIDs: []string{"item-204"}},
			Jobs:          corebattle.BattleJobs{JobID: "job-400", SP: 999},
			Hit:           444,
			CrystalReward: 18,
			Temporary:     corebattle.TemporaryNullAttack,
		}),
	}
	return []DungeonMonster{phantom("A", "job-24", "item-192"), lord, phantom("B", "job-58", "item-206")}
}()

// nm13Angel and nm13Chick are Z's get_monster_data1 and get_monster_data2
// (_1.cgi:116–168). 極悪 has no handler; it stays inert as on stage 25.
var (
	nm13Angel = DungeonMonster{ID: "nm13-phantom-angel", Name: "幻天使", SpeciesID: "monster-917", HP: 4400, Attack: 400, Defense: 400, Agility: 450, ExpReward: 555, GoldReward: 150,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant:   corebattle.Participant{MP: 20000, ItemDefinitionIDs: []string{"item-159"}},
			Jobs:          corebattle.BattleJobs{JobID: "job-55", SP: 999, OldJobID: "job-27", OldSP: 999},
			CrystalReward: 5,
			Temporary:     corebattle.TemporaryNullMagic,
		}),
	}
	nm13Chick = DungeonMonster{ID: "nm13-evil-king-chick", Name: "フルメタルゴクアクキングデスピヨコ", SpeciesID: "monster-916", HP: 1280, Attack: 200, Defense: 1500, Agility: 10, ExpReward: 5000, GoldReward: 1,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant:   corebattle.Participant{MP: 10000, CMP: 100},
			Jobs:          corebattle.BattleJobs{JobID: "job-45", SP: 9999, OldJobID: "job-71", OldSP: 10},
			CrystalReward: 5,
			Temporary:     corebattle.TemporaryEffect("evil"),
			NPCLoadout: &corebattle.NPCLoadout{Source: "ff97fc5:map/13/_1.cgi:144", CustomName: "ごくあくコンビネーション",
				Gems: [3]string{"gem_call_summon", "gem_order_finisher", "gem_order_finisher"}, GemCosts: [3]int{15, 20, 20}},
		}),
	}
)

// nativeMap13 has round limit 80 on every floor and the leader job level 80
// of @ex_dungeon. The main floor overrides base B, so it has no boss or
// treasure; its passages spawn from _data.cgi.
func nativeMap13() Dungeon {
	main := Floor{Pools: nm13Pools[:1], Marks: map[byte]string{'A': "★", 'C': "灰"},
		events: map[byte]mapEvent{'A': {action: map13Altar{}}, 'C': {action: map13Reroll{}}}}
	for _, c := range map13Channels {
		main.events[c.cell] = mapEvent{action: map13Channel{}}
	}
	normal := Floor{FloorNumber: 2, Pools: nm13Pools[:1], Marks: map13Marks(),
		events: map[byte]mapEvent{
			'Z': {action: map13AltBoss{}, perSymbol: true}, 'Q': {action: narrated{NarrateMagicCircle, map13Recovery{}}, perSymbol: true},
			'V': {action: narrated{NarrateBossPresence, map13MainBoss{roster: nm13Bosses}}, perSymbol: true},
			'b': {action: map13Lit('B'), perSymbol: true}, 'c': {action: map13Lit('R'), perSymbol: true},
			'd': {action: map13Lit('W'), perSymbol: true}, 'e': {action: map13Lit('Y'), perSymbol: true},
			'f': {action: map13MoreThan(1), perSymbol: true}, 'g': {action: map13MoreThan(2), perSymbol: true},
			'h': {action: map13MoreThan(3), perSymbol: true},
		}}
	normal.Marks['Z'] = "◎"
	floors := [3]Floor{main, normal, map13EXFloor()}
	variants := make([]Floor, len(floors))
	for i, f := range floors {
		variants[i] = gridFloor(f, nativeMap13Floors[i])
	}
	return Dungeon{
		ID:             NativeMap13ID,
		Name:           "幻魔の広間",
		RoundLimit:     80,
		LeaderJobLevel: 80,
		Variants:       variants,
		NoSummons:      true,
		Initial:        1,
		disclosure:     map13Disclosure,
	}
}
