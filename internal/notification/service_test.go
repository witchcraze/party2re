package notification

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type mockNewsRepo struct {
	articles map[string]NewsArticle
	listErr  error
	getErr   error
	saveErr  error
}

func newMockNewsRepo() *mockNewsRepo {
	return &mockNewsRepo{
		articles: make(map[string]NewsArticle),
	}
}

func (m *mockNewsRepo) CreateNews(ctx context.Context, article NewsArticle) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.articles[article.ID] = article
	return nil
}

func (m *mockNewsRepo) GetNewsByID(ctx context.Context, id string) (NewsArticle, error) {
	if m.getErr != nil {
		return NewsArticle{}, m.getErr
	}
	a, ok := m.articles[id]
	if !ok {
		return NewsArticle{}, ErrNewsNotFound
	}
	return a, nil
}

func (m *mockNewsRepo) ListNews(ctx context.Context, limit, offset int) ([]NewsArticle, int, error) {
	if m.listErr != nil {
		return nil, 0, m.listErr
	}
	res := make([]NewsArticle, 0, len(m.articles))
	for _, a := range m.articles {
		res = append(res, a)
	}
	return res, len(res), nil
}

func (m *mockNewsRepo) DeleteNewsBefore(_ context.Context, cutoff time.Time, _ int) error {
	for id, a := range m.articles {
		if a.PublishedAt.Before(cutoff) {
			delete(m.articles, id)
		}
	}
	return nil
}

func TestNewsService(t *testing.T) {
	ctx := context.Background()
	newsRepo := newMockNewsRepo()
	fixedTime := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)

	service, err := NewService(newsRepo, WithNowFunc(func() time.Time { return fixedTime }))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	t.Run("publish and get news", func(t *testing.T) {
		article, err := service.PublishNews(ctx, CategoryAnnouncement, "Maintenance Notice", "Server will undergo scheduled maintenance.")
		if err != nil {
			t.Fatalf("unexpected error publishing news: %v", err)
		}
		if article.ID == "" {
			t.Errorf("expected non-empty ID")
		}
		if article.Title != "Maintenance Notice" {
			t.Errorf("expected title 'Maintenance Notice', got %s", article.Title)
		}

		fetched, err := service.GetNews(ctx, article.ID)
		if err != nil {
			t.Fatalf("unexpected error fetching news: %v", err)
		}
		if fetched.ID != article.ID {
			t.Errorf("expected ID %s, got %s", article.ID, fetched.ID)
		}
	})

	t.Run("a line quoting the longest exile reason fits", func(t *testing.T) {
		line := strings.Repeat("あ", 500) + "の追放を申請しました"
		if err := service.PublishLine(ctx, "exile", line); err != nil {
			t.Fatal(err)
		}
		for _, a := range newsRepo.articles {
			if a.Category == "exile" && a.Title == line && a.Content == line {
				return
			}
		}
		t.Fatalf("line not stored: %+v", newsRepo.articles)
	})

	t.Run("get non-existent news", func(t *testing.T) {
		_, err := service.GetNews(ctx, "nonexistent")
		if !errors.Is(err, ErrNewsNotFound) {
			t.Errorf("expected ErrNewsNotFound, got %v", err)
		}
	})

	t.Run("list news with pagination", func(t *testing.T) {
		list, err := service.ListNews(ctx, 10, 0)
		if err != nil {
			t.Fatalf("unexpected error listing news: %v", err)
		}
		if list.Total == 0 {
			t.Errorf("expected non-zero total")
		}
	})

	t.Run("publish news preserves normalized multiline content and strips single-line fields", func(t *testing.T) {
		article, err := service.PublishNews(ctx, " update\n ", "Patch\r\n1.2", "First line\r\nSecond line\rThird line")
		if err != nil {
			t.Fatalf("unexpected error publishing news: %v", err)
		}
		if article.Category != "update" {
			t.Errorf("category = %q, want %q", article.Category, "update")
		}
		if article.Title != "Patch1.2" {
			t.Errorf("title = %q, want %q", article.Title, "Patch1.2")
		}
		if article.Content != "First line\nSecond line\nThird line" {
			t.Errorf("content = %q, want normalized multiline", article.Content)
		}
	})
}

func TestDeleteExpiredNewsKeepsExactlyNinetyDays(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	repo := newMockNewsRepo()
	service, err := NewService(repo, WithNowFunc(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	limit := now.AddDate(0, 0, -90)
	for id, at := range map[string]time.Time{"newer": limit.Add(time.Microsecond), "exact": limit, "older": limit.Add(-time.Microsecond)} {
		repo.articles[id] = NewsArticle{ID: id, PublishedAt: at}
	}
	if err := service.DeleteExpiredNews(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, gone := repo.articles["older"]; gone || len(repo.articles) != 2 {
		t.Fatalf("kept %v, want newer and exact", repo.articles)
	}
}
