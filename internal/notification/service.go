package notification

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/pagination"
)

// NewsListResult is a type alias for standardized generic paginated news articles.
type NewsListResult = pagination.Page[NewsArticle]

type Service struct {
	newsRepo NewsRepository
	nowFunc  func() time.Time
}

type ServiceOption func(*Service)

func NewService(newsRepo NewsRepository, opts ...ServiceOption) (*Service, error) {
	if newsRepo == nil {
		return nil, errors.New("news repository is required")
	}
	s := &Service{
		newsRepo: newsRepo,
		nowFunc:  func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

// PublishLine is the Publisher of the game's own news.
func (s *Service) PublishLine(ctx context.Context, category, line string) error {
	_, err := s.PublishNews(ctx, category, line, line)
	return err
}

// PublishNews creates and publishes a new system-wide news article.
func (s *Service) PublishNews(ctx context.Context, category, title, content string) (NewsArticle, error) {
	category, title, content, err := ValidateNewsArticle(category, title, content)
	if err != nil {
		return NewsArticle{}, err
	}
	now := s.nowFunc().UTC()
	article := NewsArticle{
		ID:          id.New(),
		Category:    category,
		Title:       title,
		Content:     content,
		PublishedAt: now,
	}
	if err := s.newsRepo.CreateNews(ctx, article); err != nil {
		return NewsArticle{}, err
	}
	return article, nil
}

// GetNews retrieves a news article by ID.
func (s *Service) GetNews(ctx context.Context, id string) (NewsArticle, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return NewsArticle{}, ErrNewsNotFound
	}
	return s.newsRepo.GetNewsByID(ctx, id)
}

// ListNews retrieves a paginated list of news articles ordered by publication date descending.
func (s *Service) ListNews(ctx context.Context, limit, offset int) (NewsListResult, error) {
	limit, offset = pagination.Normalize(limit, offset)

	articles, total, err := s.newsRepo.ListNews(ctx, limit, offset)
	if err != nil {
		return NewsListResult{}, err
	}

	return pagination.NewPage(articles, total, limit, offset), nil
}

// DeleteExpiredNews removes articles older than NewsRetention. It runs on the
// worker, because deleting inside the reported action's transaction would make
// unrelated actions wait for each other on the oldest rows.
func (s *Service) DeleteExpiredNews(ctx context.Context) error {
	return s.newsRepo.DeleteNewsBefore(ctx, s.nowFunc().UTC().Add(-NewsRetention), expiryBatch)
}
