package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/notification"
	"github.com/witchcraze/party2re/internal/pagination"
	"github.com/witchcraze/party2re/internal/validation"
)

type mockNotificationService struct {
	publishNewsFn func(ctx context.Context, category, title, content, author string, publishedAt time.Time) (notification.NewsArticle, error)
	getNewsFn     func(ctx context.Context, id string) (notification.NewsArticle, error)
	listNewsFn    func(ctx context.Context, limit, offset int) (notification.NewsListResult, error)
}

func (m *mockNotificationService) PublishNews(ctx context.Context, category, title, content, author string, publishedAt time.Time) (notification.NewsArticle, error) {
	if m.publishNewsFn != nil {
		return m.publishNewsFn(ctx, category, title, content, author, publishedAt)
	}
	return notification.NewsArticle{
		ID:          "news-1",
		Category:    category,
		Title:       title,
		Content:     content,
		Author:      author,
		PublishedAt: time.Now().UTC(),
		CreatedAt:   time.Now().UTC(),
	}, nil
}

func (m *mockNotificationService) GetNews(ctx context.Context, id string) (notification.NewsArticle, error) {
	if m.getNewsFn != nil {
		return m.getNewsFn(ctx, id)
	}
	if id == "news-1" {
		return notification.NewsArticle{
			ID:          "news-1",
			Category:    "announcement",
			Title:       "Server Update",
			Content:     "Update notes",
			Author:      "Admin",
			PublishedAt: time.Now().UTC(),
			CreatedAt:   time.Now().UTC(),
		}, nil
	}
	return notification.NewsArticle{}, notification.ErrNewsNotFound
}

func (m *mockNotificationService) ListNews(ctx context.Context, limit, offset int) (notification.NewsListResult, error) {
	if m.listNewsFn != nil {
		return m.listNewsFn(ctx, limit, offset)
	}
	return pagination.NewPage([]notification.NewsArticle{
		{
			ID:          "news-1",
			Category:    "announcement",
			Title:       "Server Update",
			Content:     "Update notes",
			Author:      "Admin",
			PublishedAt: time.Now().UTC(),
			CreatedAt:   time.Now().UTC(),
		},
	}, 1, limit, offset), nil
}

func TestNotificationEndpoints(t *testing.T) {
	players := &stubPlayerService{}
	chars := &stubCharacterService{}
	advs := &stubAdventureService{}
	shops := &stubShopService{}
	notifSvc := &mockNotificationService{}

	const adminKey = "test-admin-key"
	handler, err := apihttp.NewHandler(
		players,
		chars,
		advs,
		shops,
		apihttp.WithNotification(notifSvc),
		apihttp.WithAdminAPIKey(adminKey),
	)
	if err != nil {
		t.Fatalf("failed to create handler: %v", err)
	}
	router := handler.Router()

	t.Run("GET /news - success", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/news?limit=10&offset=0", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
		var res notification.NewsListResult
		if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if res.Total != 1 || len(res.Items) != 1 {
			t.Errorf("unexpected news list result: %+v", res)
		}
	})

	t.Run("GET /news/{id} - success", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/news/news-1", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("GET /news/{id} - not found", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/news/nonexistent", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 Not Found, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("POST /news - missing credentials returns 401", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{
			"category": "update",
			"title":    "New Feature",
			"content":  "News and Notifications implemented",
			"author":   "Admin",
		})
		req := httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("POST /news - invalid admin key returns 403", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{
			"category": "update",
			"title":    "New Feature",
			"content":  "News and Notifications implemented",
			"author":   "Admin",
		})
		req := httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Admin-Key", "invalid-key")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("POST /news - success with X-Admin-Key", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{
			"category": "update",
			"title":    "New Feature",
			"content":  "News and Notifications implemented",
			"author":   "Admin",
		})
		req := httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Admin-Key", adminKey)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("POST /news - success with Bearer authorization", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{
			"category": "update",
			"title":    "New Feature",
			"content":  "News and Notifications implemented",
			"author":   "Admin",
		})
		req := httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+adminKey)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("POST /news - validation errors return 422", func(t *testing.T) {
		cases := []struct {
			name string
			err  error
		}{
			{name: "category too long", err: notification.ErrCategoryTooLong},
			{name: "author too long", err: notification.ErrAuthorTooLong},
			{name: "control character", err: validation.ErrControlCharacter},
			{name: "zero-width character", err: validation.ErrZeroWidth},
			{name: "bidi override", err: validation.ErrBidiOverride},
			{name: "zalgo", err: validation.ErrZalgo},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				notifSvc.publishNewsFn = func(ctx context.Context, category, title, content, author string, publishedAt time.Time) (notification.NewsArticle, error) {
					return notification.NewsArticle{}, tc.err
				}
				t.Cleanup(func() { notifSvc.publishNewsFn = nil })

				body, _ := json.Marshal(map[string]string{
					"category": strings.Repeat("c", notification.MaxCategoryLen+1),
					"title":    "New Feature",
					"content":  "Body",
					"author":   "Admin",
				})
				req := httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Admin-Key", adminKey)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)

				if rec.Code != http.StatusUnprocessableEntity {
					t.Fatalf("expected 422 Unprocessable Entity for %s, got %d: %s", tc.name, rec.Code, rec.Body.String())
				}
			})
		}
	})
}
