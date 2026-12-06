package adventure

import (
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func TestSummonPoolUsesCurrentSeasonAndCompleteOrderedPayload(t *testing.T) {
	stage := Stage{Ordinary: &OrdinaryStage{MonsterIDs: []string{"ordinary", "boss"}}, Seasons: []SeasonalStageData{{Season: "winter", Ordinary: &OrdinaryStage{MonsterIDs: []string{"winter", "boss"}}}}}
	var monsters []Monster
	for _, id := range []string{"ordinary", "boss", "winter"} {
		monsters = append(monsters, Monster{ID: id, Name: id, HP: 1, Combat: &corebattle.LifetimeActor{
			Participant: corebattle.Participant{CustomSkills: []corebattle.ActionCustomSkill{{CMPCost: 47}}},
			Jobs:        corebattle.BattleJobs{JobID: "job-2", OldJobID: "job-3", SP: 12, OldSP: 34},
		}})
	}
	catalog, err := NewMonsterCatalog(monsters)
	if err != nil {
		t.Fatal(err)
	}
	pool := stage.ForSeason("winter").SummonPool(catalog)
	if len(pool) != 2 || pool[0].ID != "winter" || pool[1].ID != "boss" || len(pool[0].CustomSkills) != 1 || pool[0].CustomSkills[0].CMPCost != 47 || pool[0].Jobs.OldSP != 34 {
		t.Fatal(pool)
	}
	delete(catalog.monsters, "boss")
	if pool := stage.SummonPool(catalog); len(pool) != 0 {
		t.Fatalf("incomplete table returned a pool: %v", pool)
	}
	if pool := (Stage{ID: "no-ordinary", Name: "No Ordinary"}).SummonPool(catalog); len(pool) != 0 {
		t.Fatalf("missing ordinary table returned a pool: %v", pool)
	}
}
