package notification

import (
	"context"
)

type NewsRepository interface {
	CreateNews(ctx context.Context, article NewsArticle) error
	GetNewsByID(ctx context.Context, id string) (NewsArticle, error)
	ListNews(ctx context.Context, limit, offset int) ([]NewsArticle, int, error)
}
