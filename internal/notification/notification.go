package notification

import (
	"context"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/validation"
)

var (
	ErrEmptyTitle      = errors.New("title cannot be empty")
	ErrTitleTooLong    = errors.New("title exceeds maximum length of 600 characters")
	ErrEmptyContent    = errors.New("content cannot be empty")
	ErrContentTooLong  = errors.New("content exceeds maximum length of 10000 characters")
	ErrCategoryTooLong = errors.New("category exceeds maximum length of 50 characters")
	ErrNewsNotFound    = errors.New("news article not found")
)

const (
	MaxTitleLength   = 600 // fits an exile petition quoting its whole reason
	MaxContentLength = 10000
	MaxCategoryLen   = 50

	// NewsRetention is how long an article stays readable.
	NewsRetention = 90 * 24 * time.Hour
	// expiryBatch bounds one sweep; the worker's next tick continues a backlog.
	expiryBatch = 500
)

// Standard news categories
const (
	CategoryAnnouncement = "announcement"
	CategoryUpdate       = "update"
)

// NewsArticle represents a system-wide news or announcement entry.
type NewsArticle struct {
	ID          string    `json:"id"`
	Category    string    `json:"category"`
	Title       string    `json:"title"`
	Content     string    `json:"content"`
	PublishedAt time.Time `json:"published_at"`
}

// Publisher adds one finished plain-text line to the news in the caller's
// transaction, so a failed write fails the action it reports.
type Publisher func(ctx context.Context, category, line string) error

// PublishNews calls the publisher; a nil publisher publishes nothing.
func (p Publisher) PublishNews(ctx context.Context, category, line string) error {
	if p == nil {
		return nil
	}
	return p(ctx, category, line)
}

func validateOptionalSingleLine(input string, maxRunes int, fallback string, tooLongErr error) (string, error) {
	cleaned, err := validation.ValidateSingleLine(input, maxRunes)
	if err != nil {
		if errors.Is(err, validation.ErrEmpty) {
			return fallback, nil
		}
		if errors.Is(err, validation.ErrTooLong) {
			return "", tooLongErr
		}
		return "", err
	}
	return cleaned, nil
}

// ValidateNewsArticle validates and sanitizes input parameters for a news article.
func ValidateNewsArticle(category, title, content string) (cleanCategory, cleanTitle, cleanContent string, err error) {
	cleanCategory, err = validateOptionalSingleLine(category, MaxCategoryLen, CategoryAnnouncement, ErrCategoryTooLong)
	if err != nil {
		return "", "", "", err
	}

	cleanTitle, err = validation.ValidateSingleLine(title, MaxTitleLength)
	if err != nil {
		if errors.Is(err, validation.ErrEmpty) {
			return "", "", "", ErrEmptyTitle
		}
		if errors.Is(err, validation.ErrTooLong) {
			return "", "", "", ErrTitleTooLong
		}
		return "", "", "", err
	}

	cleanContent, err = validation.ValidateMultiLine(content, MaxContentLength)
	if err != nil {
		if errors.Is(err, validation.ErrEmpty) {
			return "", "", "", ErrEmptyContent
		}
		if errors.Is(err, validation.ErrTooLong) {
			return "", "", "", ErrContentTooLong
		}
		return "", "", "", err
	}

	return cleanCategory, cleanTitle, cleanContent, nil
}
