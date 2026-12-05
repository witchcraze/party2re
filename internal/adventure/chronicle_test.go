package adventure

import (
	"context"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

type chronicleRepositoryStub struct {
	aggregatedStats AggregatedStats
}

func (r *chronicleRepositoryStub) Save(_ context.Context, _ Adventure) error {
	return nil
}

func (r *chronicleRepositoryStub) GetAggregatedStats(_ context.Context, _ string) (AggregatedStats, error) {
	return r.aggregatedStats, nil
}

func TestGetChronicle(t *testing.T) {
	stages, err := NewStageCatalog([]Stage{
		{ID: "stage-01", Name: "平原", MonsterIDs: []string{"mon-01"}},
		{ID: "stage-02", Name: "森林", MonsterIDs: []string{"mon-02"}},
	})
	if err != nil {
		t.Fatalf("create stage catalog: %v", err)
	}

	charStub := &characterRepositoryStub{
		value: corecharacter.Character{ID: "char-1", PlayerID: "p1", Name: "Hero", Level: 5},
	}

	stats := AggregatedStats{
		StageStats: []StageStatData{
			{StageID: "stage-01", TotalAttempts: 60, ClearCount: 50},
			{StageID: "stage-02", TotalAttempts: 40, ClearCount: 30},
			{StageID: "stage-retired", TotalAttempts: 1, ClearCount: 1},
		},
	}

	repo := &chronicleRepositoryStub{aggregatedStats: stats}
	service, err := NewServiceWithCatalogs(repo, charStub, stages)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}

	ctx := context.Background()

	t.Run("empty character ID fails", func(t *testing.T) {
		if _, err := service.GetChronicle(ctx, ""); err == nil {
			t.Fatal("expected error for empty character ID")
		}
	})

	t.Run("per-stage clear counts carry catalog names", func(t *testing.T) {
		chronicle, err := service.GetChronicle(ctx, "char-1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []StageClearStat{
			{StageID: "stage-01", StageName: "平原", ClearCount: 50},
			{StageID: "stage-02", StageName: "森林", ClearCount: 30},
			{StageID: "stage-retired", StageName: "stage-retired", ClearCount: 1},
		}
		if len(chronicle.Stages) != len(want) {
			t.Fatalf("stages = %+v, want %+v", chronicle.Stages, want)
		}
		for i := range want {
			if chronicle.Stages[i] != want[i] {
				t.Fatalf("stage %d = %+v, want %+v", i, chronicle.Stages[i], want[i])
			}
		}
	})
}
