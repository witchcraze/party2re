package challenge

import (
	"fmt"
	"sync"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
)

const enemyTeamID = "enemies"

// _add_enemy loads the matching Adventure stage file (_skill.cgi:9861).
var challengeSummonPools = sync.OnceValues(func() (map[string]runhost.Summons, error) {
	stages, err := stagedata.Stages()
	if err != nil {
		return nil, err
	}
	monsters, err := stagedata.Monsters()
	if err != nil {
		return nil, err
	}
	byID := make(map[string]stagedata.Monster, len(monsters))
	for _, monster := range monsters {
		byID[monster.ID] = monster
	}
	pools := make(map[string]runhost.Summons, len(stageOrder))
	for _, id := range stageOrder {
		stage := stages["stage-0"+id]
		if len(stage.MonsterIDs) == 0 {
			return nil, fmt.Errorf("challenge stage %s has no Adventure summon pool", id)
		}
		enemies := make([]corebattle.LifetimeActor, 0, len(stage.MonsterIDs))
		for _, monsterID := range stage.MonsterIDs {
			monster, ok := byID[monsterID]
			if !ok {
				return nil, fmt.Errorf("challenge stage %s summons unknown monster %q", id, monsterID)
			}
			enemies = append(enemies, monster.NPCPayload())
		}
		pools[id] = runhost.Summons{EnemyPool: enemies, AppearancePositions: stage.Appears, EnemyTeamID: enemyTeamID}
	}
	return pools, nil
})
