package dungeon

import (
	"maps"
	"slices"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// NativeMap6 exposes the unlisted map6 definition to tests until #2417 lists it.
var NativeMap6 = nativeMap6

const NativeMap6ID = nativeMap6ID

// NativeMap13 exposes the unlisted map13 definition to tests until its destination units list it.
var NativeMap13 = nativeMap13

const NativeMap13ID = nativeMap13ID

var Map13Route = map13Route

func (m DungeonMonster) EnemyCombatForTest() *corebattle.LifetimeActor { return m.combat }

// NativeMap16 exposes the unlisted map16 definition to tests until #2943 lists it.
var NativeMap16 = nativeMap16

const NativeMap16ID = nativeMap16ID

// WithCombatForTest gives m a combat payload with the legacy enemy defaults.
func (m DungeonMonster) WithCombatForTest(a corebattle.LifetimeActor) DungeonMonster {
	m.combat = enemyCombat(a)
	return m
}

var SummonPool = summonPool

// specialBossForTest is a once boss event that applies the special boss field
// after its roster spawns, as map13's main boss will (#1960).
type specialBossForTest struct{}

func (specialBossForTest) apply(n *nativeStep) error {
	if !n.consumed {
		n.fightRoster(n.encounterPool().Bosses, n.key)
		n.battle.specialField = true
	}
	return nil
}

// WithSpecialBossForTest binds cell on every floor of d to specialBossForTest.
func WithSpecialBossForTest(d Dungeon, cell byte) Dungeon {
	variants := slices.Clone(d.Variants)
	for i, f := range variants {
		events := maps.Clone(f.events)
		if events == nil {
			events = map[byte]mapEvent{}
		}
		events[cell] = mapEvent{action: specialBossForTest{}}
		variants[i].events = events
	}
	d.Variants = variants
	return d
}
