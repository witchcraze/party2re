package notification

import (
	"errors"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/validation"
)

var (
	ErrEmptyTitle           = errors.New("title cannot be empty")
	ErrTitleTooLong         = errors.New("title exceeds maximum length of 200 characters")
	ErrEmptyContent         = errors.New("content cannot be empty")
	ErrContentTooLong       = errors.New("content exceeds maximum length of 10000 characters")
	ErrCategoryTooLong      = errors.New("category exceeds maximum length of 50 characters")
	ErrAuthorTooLong        = errors.New("author exceeds maximum length of 100 characters")
	ErrInvalidPlayerID      = errors.New("player ID cannot be empty")
	ErrEmptyBody            = errors.New("notification body cannot be empty")
	ErrBodyTooLong          = errors.New("notification body exceeds maximum length of 2000 characters")
	ErrLinkTooLong          = errors.New("link exceeds maximum length of 255 characters")
	ErrNewsNotFound         = errors.New("news article not found")
	ErrNotificationNotFound = errors.New("notification not found")
	ErrForbidden            = errors.New("forbidden: notification belongs to another player")
)

const (
	MaxTitleLength   = 200
	MaxContentLength = 10000
	MaxBodyLength    = 2000
	MaxCategoryLen   = 50
	MaxAuthorLen     = 100
	MaxLinkLen       = 255
)

// Standard news categories
const (
	CategoryAnnouncement = "announcement"
	CategoryUpdate       = "update"
	CategoryMaintenance  = "maintenance"
	CategoryEvent        = "event"
	CategoryMilestone    = "milestone"
)

// Standard notification categories
const (
	NotificationCategorySystem    = "system"
	NotificationCategoryGuild     = "guild"
	NotificationCategoryAdventure = "adventure"
	NotificationCategoryGift      = "gift"
	NotificationCategoryReward    = "reward"
	NotificationCategoryEvent     = "event"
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

// PlayerNotification represents an individual player notification inbox item.
type PlayerNotification struct {
	ID        string     `json:"id"`
	PlayerID  string     `json:"player_id"`
	Category  string     `json:"category"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Link      string     `json:"link,omitempty"`
	IsRead    bool       `json:"is_read"`
	ReadAt    *time.Time `json:"read_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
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

func validateNotificationContent(category, title, body, link string) (cleanCategory, cleanTitle, cleanBody, cleanLink string, err error) {
	cleanCategory, err = validateOptionalSingleLine(category, MaxCategoryLen, NotificationCategorySystem, ErrCategoryTooLong)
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

	cleanBody, err = validation.ValidateMultiLine(body, MaxBodyLength)
	if err != nil {
		if errors.Is(err, validation.ErrEmpty) {
			return "", "", "", "", ErrEmptyBody
		}
		if errors.Is(err, validation.ErrTooLong) {
			return "", "", "", "", ErrBodyTooLong
		}
		return "", "", "", "", err
	}

	cleanLink, err = validation.ValidateSafeLink(link, MaxLinkLen)
	switch {
	case errors.Is(err, validation.ErrEmpty):
		cleanLink = ""
	case errors.Is(err, validation.ErrTooLong):
		return "", "", "", "", ErrLinkTooLong
	case err != nil:
		return "", "", "", "", err
	}

	return cleanCategory, cleanTitle, cleanBody, cleanLink, nil
}

// ValidateNotification validates and sanitizes input parameters for a player notification.
func ValidateNotification(playerID, category, title, body, link string) (cleanPlayerID, cleanCategory, cleanTitle, cleanBody, cleanLink string, err error) {
	cleanPlayerID = strings.TrimSpace(playerID)
	if cleanPlayerID == "" {
		return "", "", "", "", "", ErrInvalidPlayerID
	}
	cleanCategory, cleanTitle, cleanBody, cleanLink, err = validateNotificationContent(category, title, body, link)
	if err != nil {
		return "", "", "", "", "", err
	}
	return cleanPlayerID, cleanCategory, cleanTitle, cleanBody, cleanLink, nil
}
