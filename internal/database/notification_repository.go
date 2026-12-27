package database

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/notification"
)

type NotificationRepository struct {
	db *sql.DB
}

func NewNotificationRepository(db *sql.DB) (*NotificationRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &NotificationRepository{db: db}, nil
}

// CreateNews inserts a new news article.
func (r *NotificationRepository) CreateNews(ctx context.Context, article notification.NewsArticle) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO news_articles (
			id, category, title, content, published_at
		) VALUES (?, ?, ?, ?, ?)
	`, article.ID, article.Category, article.Title, article.Content, article.PublishedAt.UTC())
	return err
}

// GetNewsByID fetches a single news article by ID.
func (r *NotificationRepository) GetNewsByID(ctx context.Context, id string) (notification.NewsArticle, error) {
	var a notification.NewsArticle
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT id, category, title, content, published_at
		FROM news_articles
		WHERE id = ?
	`, id).Scan(&a.ID, &a.Category, &a.Title, &a.Content, &a.PublishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return notification.NewsArticle{}, notification.ErrNewsNotFound
	}
	if err != nil {
		return notification.NewsArticle{}, err
	}
	return a, nil
}

// ListNews returns a paginated list of news articles ordered by publication date descending.
func (r *NotificationRepository) ListNews(ctx context.Context, limit, offset int) ([]notification.NewsArticle, int, error) {
	var total int
	executor := ExecutorFromContext(ctx, r.db)
	err := executor.QueryRowContext(ctx, `SELECT COUNT(*) FROM news_articles`).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	// The inner query skips rows within the index; skipping full rows makes late pages several times slower.
	rows, err := executor.QueryContext(ctx, `
		SELECT n.id, n.category, n.title, n.content, n.published_at
		FROM (
			SELECT id FROM news_articles ORDER BY published_at DESC, id LIMIT ? OFFSET ?
		) page
		JOIN news_articles n ON n.id = page.id
		ORDER BY n.published_at DESC, n.id
	`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	articles := make([]notification.NewsArticle, 0)
	for rows.Next() {
		var a notification.NewsArticle
		if err := rows.Scan(&a.ID, &a.Category, &a.Title, &a.Content, &a.PublishedAt); err != nil {
			return nil, 0, err
		}
		articles = append(articles, a)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	return articles, total, nil
}

func (r *NotificationRepository) DeleteNewsBefore(ctx context.Context, cutoff time.Time, limit int) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		DELETE FROM news_articles
		WHERE published_at < ?
		ORDER BY published_at
		LIMIT ?
	`, cutoff.UTC(), limit)
	return err
}
