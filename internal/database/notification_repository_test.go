package database_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/notification"
)

func TestNotificationRepository_Database(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" {
		t.Skip("PARTY2_DB_DSN is not set")
	}

	db := database.OpenTestDB(t)

	ctx := context.Background()
	repo, err := database.NewNotificationRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("news articles CRUD", func(t *testing.T) {
		articleID := fmt.Sprintf("news_%d", time.Now().UnixNano())
		if len(articleID) > 32 {
			articleID = articleID[:32]
		}
		now := time.Now().UTC().Truncate(time.Microsecond)

		article := notification.NewsArticle{
			ID:          articleID,
			Category:    notification.CategoryUpdate,
			Title:       "Big Update Released",
			Content:     "New dungeons and items available!",
			Author:      "Admin",
			PublishedAt: now,
			CreatedAt:   now,
		}

		err = repo.CreateNews(ctx, article)
		if err != nil {
			t.Fatalf("CreateNews failed: %v", err)
		}

		fetched, err := repo.GetNewsByID(ctx, articleID)
		if err != nil {
			t.Fatalf("GetNewsByID failed: %v", err)
		}
		if fetched.Title != article.Title || fetched.Category != article.Category {
			t.Errorf("mismatched news article: %+v", fetched)
		}

		list, total, err := repo.ListNews(ctx, 10, 0)
		if err != nil {
			t.Fatalf("ListNews failed: %v", err)
		}
		if total < 1 {
			t.Fatalf("expected total >= 1, got %d", total)
		}
		found := false
		for _, a := range list {
			if a.ID == articleID {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("created article not found in list")
		}
	})
}
