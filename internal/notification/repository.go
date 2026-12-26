package notification

import (
	"context"
	"time"
)

type NewsRepository interface {
	CreateNews(ctx context.Context, article NewsArticle) error
	GetNewsByID(ctx context.Context, id string) (NewsArticle, error)
	ListNews(ctx context.Context, limit, offset int) ([]NewsArticle, int, error)
	// DeleteNewsBefore removes up to limit articles published before cutoff.
	DeleteNewsBefore(ctx context.Context, cutoff time.Time, limit int) error
}
