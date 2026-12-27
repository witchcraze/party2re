package database_test

import (
	"context"
	"fmt"
	"os"
	"slices"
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
			PublishedAt: now,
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

func TestNewsRetention(t *testing.T) {
	db := database.CreateTestDatabase(t, "news_articles")
	ctx := t.Context()
	repo, err := database.NewNotificationRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	cutoff := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	add := func(ctx context.Context, id string, at time.Time) error {
		return repo.CreateNews(ctx, notification.NewsArticle{ID: id, Category: "c", Title: "t", Content: "t", PublishedAt: at})
	}
	ids := func() []string {
		t.Helper()
		var out []string
		for offset := 0; ; offset++ { // one row per page: ties must not move between pages
			page, total, err := repo.ListNews(ctx, 1, offset)
			if err != nil {
				t.Fatal(err)
			}
			if len(page) == 0 {
				if total != len(out) {
					t.Fatalf("total = %d, listed %v", total, out)
				}
				whole, _, err := repo.ListNews(ctx, total+1, 0)
				if err != nil || !slices.EqualFunc(whole, out, func(n notification.NewsArticle, id string) bool { return n.ID == id }) {
					t.Fatalf("one page lists %+v, %v; single rows list %v", whole, err, out)
				}
				return out
			}
			out = append(out, page[0].ID)
		}
	}
	for id, at := range map[string]time.Time{
		"new-b": cutoff.Add(time.Hour), "new-a": cutoff.Add(time.Hour), "exact": cutoff,
		"old-1": cutoff.Add(-3 * time.Hour), "old-2": cutoff.Add(-2 * time.Hour), "old-3": cutoff.Add(-time.Microsecond),
	} {
		if err := add(ctx, id, at); err != nil {
			t.Fatal(err)
		}
	}

	// A full batch removes the oldest first and leaves the rest for the next sweep.
	if err := repo.DeleteNewsBefore(ctx, cutoff, 2); err != nil {
		t.Fatal(err)
	}
	if got, want := ids(), []string{"new-a", "new-b", "exact", "old-3"}; !slices.Equal(got, want) {
		t.Fatalf("after one batch = %v, want %v", got, want)
	}

	// Actions still holding uncommitted news neither block the sweep nor lose their line.
	if err := database.RunInTx(ctx, db, func(txCtx context.Context) error {
		if err := add(txCtx, "pending", cutoff.Add(2*time.Hour)); err != nil {
			return err
		}
		sweepCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return repo.DeleteNewsBefore(sweepCtx, cutoff, 500)
	}); err != nil {
		t.Fatal(err)
	}
	if got, want := ids(), []string{"pending", "new-a", "new-b", "exact"}; !slices.Equal(got, want) {
		t.Fatalf("after the sweep = %v, want %v", got, want)
	}
}
