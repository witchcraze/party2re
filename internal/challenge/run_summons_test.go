package challenge

import (
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func TestChallengeSummonPoolsAdmitCatalogPayloads(t *testing.T) {
	pools, err := challengeSummonPools()
	if err != nil {
		t.Fatal(err)
	}
	state := corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{{
		Participant: corebattle.Participant{ID: "hero", TeamID: "allies", HP: 1},
	}}}
	for _, stage := range stageOrder {
		pool := pools[stage]
		roster := corebattle.RosterContext{
			DamageContext: corebattle.DamageContext{EffectContext: corebattle.EffectContext{TargetContext: corebattle.TargetContext{
				ActorID: "hero", PartyIDs: []string{"hero"},
			}}},
			EnemyPool: pool.EnemyPool, AppearancePositions: pool.AppearancePositions, EnemyTeamID: pool.EnemyTeamID,
		}
		if err := state.ValidateRoster(&roster, "tool-78", "", &scriptRNG{t: t}); err != nil {
			t.Errorf("stage %s: %v", stage, err)
		}
	}
}
