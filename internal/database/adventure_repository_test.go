package database

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
)

func TestAdventureRepositoryStageClearCounts(t *testing.T) {
	db := OpenTestDB(t)
	ctx := context.Background()

	character, err := CreateTestCharacter(ctx, db, "ClearCount")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, character)

	repo, err := NewAdventureRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	// A rolled-back command counts nothing.
	rollback := errors.New("rollback")
	if err := RunInTx(ctx, db, func(ctx context.Context) error {
		return errors.Join(repo.AddStageClear(ctx, character.ID, "stage-01", ""), rollback)
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	for _, clear := range [][2]string{{"stage-26", "winter"}, {"stage-26", "spring"}, {"stage-01", ""}, {"stage-26", "winter"}, {"stage-01", ""}, {"stage-01", ""}} {
		if err := repo.AddStageClear(ctx, character.ID, clear[0], clear[1]); err != nil {
			t.Fatal(err)
		}
	}
	counts, err := repo.GetStageClearCounts(ctx, character.ID)
	if err != nil {
		t.Fatalf("GetStageClearCounts() error = %v", err)
	}
	want := []adventure.StageClearCount{
		{StageID: "stage-01", ClearCount: 3},
		{StageID: "stage-26", SeasonalSubID: 1, Season: "spring", ClearCount: 1},
		{StageID: "stage-26", SeasonalSubID: 4, Season: "winter", ClearCount: 2},
	}
	if !reflect.DeepEqual(counts, want) {
		t.Fatalf("GetStageClearCounts() = %+v, want %+v", counts, want)
	}
}
