package dungeon

import (
	"context"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/runhost"
)

const enemyTeamID = "enemies"

// Combat binds the vs_dungeon branches of the shared battle routines. Dungeon
// never sets $win, so defeats keep their monster-kill branches; NPCs answer
// with こうげき (vs_dungeon.cgi:13–16), the host default.
func (room mapRoom) Combat(ctx context.Context, r *Run, actor string, _ *corebattle.EquipmentResetContext, _ bool) (runhost.RoomCombat, error) {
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
		JobRoom:     room.s.treasureRetry(ctx, r, actor),
		ToolEffects: map[string]corebattle.CallbackDefinition{itemDwarfBread: dwarfBread},
		Summons: func() runhost.Summons {
			return runhost.Summons{EnemyPool: enemies, AppearancePositions: pool.Appears, Blocked: blocked, EnemyTeamID: enemyTeamID}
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
// An empty non-blocked pool gates the summon.
func summonPool(d Dungeon, variant int) (pool EncounterPool, blocked bool) {
	if d.NoSummons {
		return EncounterPool{}, true
	}
	if variant >= 1 && variant <= len(d.Variants) {
		if p := d.Variants[variant-1].SummonPool; len(p.Monsters) > 0 {
			return p, false
		}
	}
	return d.SummonPool, false
}
