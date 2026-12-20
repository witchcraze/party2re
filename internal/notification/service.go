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

// PublishNews creates and publishes a new system-wide news article.
func (s *Service) PublishNews(ctx context.Context, category, title, content, author string, publishedAt time.Time) (NewsArticle, error) {
	cleanCategory, cleanTitle, cleanContent, cleanAuthor, err := ValidateNewsArticle(category, title, content, author)
	if err != nil {
		return NewsArticle{}, err
	}

	now := s.nowFunc().UTC()
	if publishedAt.IsZero() {
		publishedAt = now
	} else {
		publishedAt = publishedAt.UTC()
	}

	article := NewsArticle{
		ID:          id.New(),
		Category:    cleanCategory,
		Title:       cleanTitle,
		Content:     cleanContent,
		Author:      cleanAuthor,
		PublishedAt: publishedAt,
		CreatedAt:   now,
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
