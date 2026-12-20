package notification

import (
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/validation"
)

var (
	ErrEmptyTitle      = errors.New("title cannot be empty")
	ErrTitleTooLong    = errors.New("title exceeds maximum length of 200 characters")
	ErrEmptyContent    = errors.New("content cannot be empty")
	ErrContentTooLong  = errors.New("content exceeds maximum length of 10000 characters")
	ErrCategoryTooLong = errors.New("category exceeds maximum length of 50 characters")
	ErrAuthorTooLong   = errors.New("author exceeds maximum length of 100 characters")
	ErrNewsNotFound    = errors.New("news article not found")
)

const (
	MaxTitleLength   = 200
	MaxContentLength = 10000
	MaxCategoryLen   = 50
	MaxAuthorLen     = 100
)

// Standard news categories
const (
	CategoryAnnouncement = "announcement"
	CategoryUpdate       = "update"
	CategoryMaintenance  = "maintenance"
	CategoryEvent        = "event"
	CategoryMilestone    = "milestone"
)

// NewsArticle represents a system-wide news or announcement entry.
type NewsArticle struct {
	ID          string    `json:"id"`
	Category    string    `json:"category"`
	Title       string    `json:"title"`
	Content     string    `json:"content"`
	Author      string    `json:"author"`
	PublishedAt time.Time `json:"published_at"`
	CreatedAt   time.Time `json:"created_at"`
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
func ValidateNewsArticle(category, title, content, author string) (cleanCategory, cleanTitle, cleanContent, cleanAuthor string, err error) {
	cleanCategory, err = validateOptionalSingleLine(category, MaxCategoryLen, CategoryAnnouncement, ErrCategoryTooLong)
	if err != nil {
		return "", "", "", "", err
	}

	cleanTitle, err = validation.ValidateSingleLine(title, MaxTitleLength)
	if err != nil {
		if errors.Is(err, validation.ErrEmpty) {
			return "", "", "", "", ErrEmptyTitle
		}
		if errors.Is(err, validation.ErrTooLong) {
			return "", "", "", "", ErrTitleTooLong
		}
		return "", "", "", "", err
	}

	cleanContent, err = validation.ValidateMultiLine(content, MaxContentLength)
	if err != nil {
		if errors.Is(err, validation.ErrEmpty) {
			return "", "", "", "", ErrEmptyContent
		}
		if errors.Is(err, validation.ErrTooLong) {
			return "", "", "", "", ErrContentTooLong
		}
		return "", "", "", "", err
	}

	cleanAuthor, err = validateOptionalSingleLine(author, MaxAuthorLen, "System", ErrAuthorTooLong)
	if err != nil {
		return "", "", "", "", err
	}

	return cleanCategory, cleanTitle, cleanContent, cleanAuthor, nil
}
