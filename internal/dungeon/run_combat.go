package dungeon

import (
	"context"
	"strconv"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Combat binds the vs_dungeon branches of the shared battle routines. Dungeon
// never sets $win, so defeats keep their monster-kill branches; NPCs answer
// with こうげき (vs_dungeon.cgi:13–16), the host default.
func (room mapRoom) Combat(_ context.Context, r *Run, _ string, _ *corebattle.EquipmentResetContext, _ bool) (runhost.RoomCombat, error) {
	d, _, err := room.s.floor(r)
	if err != nil {
		return runhost.RoomCombat{}, err
	}
	pool, blocked := summonPool(d, r.MapVariant)
	enemies := make([]corebattle.LifetimeActor, len(pool.Monsters))
	for i, m := range pool.Monsters {
		enemies[i] = m.payload()
	}
	return runhost.RoomCombat{
		ToolEffects: map[string]corebattle.CallbackDefinition{itemDwarfBread: dwarfBread},
		Summons: func() runhost.Summons {
			return runhost.Summons{EnemyPool: enemies, AppearancePositions: pool.Appears, Blocked: blocked}
		},
		Habitat: func() string { return d.Name },
	}, nil
}

// itemDwarfBread (item 101) shows the map instead of restoring MP in a
// Dungeon (_data.cgi:1301–1309), held or stored (exe_alacarte). The display
// is narration (#948), so its use only consumes the item.
const itemDwarfBread = "item-101"

var dwarfBread = corebattle.CallbackDefinition{
	Validate: func(*corebattle.LifetimeState, *corebattle.CallbackContext) error { return nil },
	Execute:  func(*corebattle.LifetimeState, *corebattle.CallbackContext, random.Generator) error { return nil },
}

// summonPool is _add_enemy's vs_dungeon pool for the floor (_skill.cgi:9832–9861).
// Stages 13 and 17 summon nothing; 14–16 read their map's data file, 16 by
// floor (__2 falls through to _data.cgi); every other stage reads the stage
// file of its own number. An empty pool gates the summon.
func summonPool(d Dungeon, variant int) (pool EncounterPool, blocked bool) {
	switch d.ID {
	case nativeMap13ID, NativeMap17ID:
		return EncounterPool{}, true
	case NativeMap14ID:
		return nm14Pools[0], false
	case nativeMap16ID:
		switch variant {
		case 2:
			return nm16SpringPool, false
		case 4:
			// shortcut: ___data.cgi's @monsters are untranscribed; transcribe them with #2943.
			return EncounterPool{}, false
		}
		return nm16MainPool, false
	case NativeMap15ID:
		// shortcut: _data.cgi's @monsters are untranscribed, so summons stay gated until #3157.
		return EncounterPool{}, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(d.ID, "native-map-"))
	if err != nil || n < 0 || n > 12 {
		return EncounterPool{}, false
	}
	return stagePool(n), false
}
