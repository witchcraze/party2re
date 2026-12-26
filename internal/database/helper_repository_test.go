package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/helperquest"
)

func TestHelperRepository_Integration(t *testing.T) {
	db := database.OpenTestDB(t)

	repo, err := database.NewHelperRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	q := helperquest.Quest{
		ID:            "test-q-" + now.Format("150405"),
		Title:         "テスト依頼その1",
		Kind:          helperquest.KindWeapon,
		TargetID:      "weapon-01",
		TargetName:    "ヒノキの棒",
		RequiredCount: 3,
		RewardItemID:  "item-128",
		IsRare:        false,
		IsGuild:       false,
		ExpiresAt:     now.Add(6 * 24 * time.Hour),
		CreatedAt:     now,
	}

	// 1. Save
	if err := repo.Save(ctx, q); err != nil {
		t.Fatalf("Save quest failed: %v", err)
	}

	// 2. FindByID
	found, err := repo.FindByID(ctx, q.ID)
	if err != nil {
		t.Fatalf("FindByID failed: %v", err)
	}
	if found.Title != q.Title || found.RequiredCount != 3 {
		t.Errorf("unexpected found quest: %+v", found)
	}

	// 3. List
	active, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	hasQuest := false
	for _, a := range active {
		if a.ID == q.ID {
			hasQuest = true
			break
		}
	}
	if !hasQuest {
		t.Errorf("expected quest %s to be in active list", q.ID)
	}

	// 4. A request ends once.
	if err := repo.Delete(ctx, q.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if err := repo.Delete(ctx, q.ID); !errors.Is(err, helperquest.ErrQuestNotFound) {
		t.Errorf("second Delete = %v, want ErrQuestNotFound", err)
	}
}
