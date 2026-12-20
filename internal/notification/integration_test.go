package notification_test

import (
	"context"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/notification"
)

func TestNotificationServiceIntegration(t *testing.T) {
	db := database.OpenTestDB(t)

	ctx := context.Background()

	repo, err := database.NewNotificationRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	svc, err := notification.NewService(repo)
	if err != nil {
		t.Fatal(err)
	}

	article, err := svc.PublishNews(ctx, notification.CategoryUpdate, "Grand Opening", "Welcome to Party2 Reconstructed!", "Admin", time.Now().UTC())
	if err != nil {
		t.Fatalf("PublishNews failed: %v", err)
	}

	fetchedArticle, err := svc.GetNews(ctx, article.ID)
	if err != nil {
		t.Fatalf("GetNews failed: %v", err)
	}
	if fetchedArticle.Title != "Grand Opening" {
		t.Errorf("expected Grand Opening, got %s", fetchedArticle.Title)
	}

	newsList, err := svc.ListNews(ctx, 10, 0)
	if err != nil {
		t.Fatalf("ListNews failed: %v", err)
	}
	if newsList.Total < 1 {
		t.Errorf("expected at least 1 news article")
	}
}
