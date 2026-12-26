package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/rescue"
)

func TestRescueRepository_Integration(t *testing.T) {
	db := database.OpenTestDB(t)

	repo, err := database.NewRescueRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	rec := rescue.RescueRecord{
		ID:             id.New(),
		CharacterID:    id.New(),
		Reason:         "Client freeze rescue",
		PenaltySeconds: 600,
		CreatedAt:      now,
	}

	// 1. Save
	if err := repo.Save(ctx, rec); err != nil {
		t.Fatalf("Save rescue record failed: %v", err)
	}

	// 2. FindOwed
	latest, err := repo.FindOwed(ctx, rec.CharacterID)
	if err != nil {
		t.Fatalf("FindOwed failed: %v", err)
	}
	if latest.ID != rec.ID {
		t.Errorf("expected ID %s, got %s", rec.ID, latest.ID)
	}
	if latest.Reason != "Client freeze rescue" {
		t.Errorf("unexpected reason: %s", latest.Reason)
	}
	if latest.PenaltySeconds != 600 {
		t.Errorf("expected penalty 600, got %d", latest.PenaltySeconds)
	}

	// 3. A settled penalty is gone.
	if err := repo.Settle(ctx, rec.ID); err != nil {
		t.Fatal(err)
	}
	if owed, err := repo.FindOwed(ctx, rec.CharacterID); !errors.Is(err, rescue.ErrNoRescueRecord) {
		t.Fatalf("owed after settling = %+v, %v", owed, err)
	}
}
