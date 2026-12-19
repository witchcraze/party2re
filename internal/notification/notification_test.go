package notification

import (
	"errors"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/validation"
)

func TestValidateNewsArticle(t *testing.T) {
	tests := []struct {
		name      string
		category  string
		title     string
		content   string
		author    string
		expectErr error
	}{
		{
			name:      "valid article",
			category:  CategoryAnnouncement,
			title:     "Version 1.0 Released",
			content:   "The game has officially entered version 1.0.",
			author:    "System",
			expectErr: nil,
		},
		{
			name:      "empty title",
			category:  CategoryAnnouncement,
			title:     "   ",
			content:   "Some content",
			author:    "System",
			expectErr: ErrEmptyTitle,
		},
		{
			name:      "title too long",
			category:  CategoryAnnouncement,
			title:     strings.Repeat("a", MaxTitleLength+1),
			content:   "Some content",
			author:    "System",
			expectErr: ErrTitleTooLong,
		},
		{
			name:      "empty content",
			category:  CategoryAnnouncement,
			title:     "Title",
			content:   "   ",
			author:    "System",
			expectErr: ErrEmptyContent,
		},
		{
			name:      "content too long",
			category:  CategoryAnnouncement,
			title:     "Title",
			content:   strings.Repeat("a", MaxContentLength+1),
			author:    "System",
			expectErr: ErrContentTooLong,
		},
		{
			name:      "empty category defaults or handles gracefully",
			category:  "",
			title:     "Title",
			content:   "Some content",
			author:    "System",
			expectErr: nil,
		},
		{
			name:      "valid multiline content",
			category:  CategoryUpdate,
			title:     "Patch Notes",
			content:   "Line 1\r\nLine 2\nLine 3",
			author:    "Admin",
			expectErr: nil,
		},
		{
			name:      "category too long",
			category:  strings.Repeat("c", MaxCategoryLen+1),
			title:     "Title",
			content:   "Content",
			author:    "System",
			expectErr: ErrCategoryTooLong,
		},
		{
			name:      "author too long",
			category:  CategoryAnnouncement,
			title:     "Title",
			content:   "Content",
			author:    strings.Repeat("a", MaxAuthorLen+1),
			expectErr: ErrAuthorTooLong,
		},
		{
			name:      "control character in title",
			category:  CategoryAnnouncement,
			title:     "Bad\x00Title",
			content:   "Content",
			author:    "System",
			expectErr: validation.ErrControlCharacter,
		},
		{
			name:      "zero-width character in content",
			category:  CategoryAnnouncement,
			title:     "Title",
			content:   "Line 1\nBad\u200BContent",
			author:    "System",
			expectErr: validation.ErrZeroWidth,
		},
		{
			name:      "bidi override in category",
			category:  "ann\u202Eouncement",
			title:     "Title",
			content:   "Content",
			author:    "System",
			expectErr: validation.ErrBidiOverride,
		},
		{
			name:      "zalgo in author",
			category:  CategoryAnnouncement,
			title:     "Title",
			content:   "Content",
			author:    "Z\u20D0\u20D1\u20D2algo",
			expectErr: validation.ErrZalgo,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, _, _, err := ValidateNewsArticle(tt.category, tt.title, tt.content, tt.author)
			if tt.expectErr != nil {
				if !errors.Is(err, tt.expectErr) {
					t.Fatalf("expected error %v, got %v", tt.expectErr, err)
				}
			} else {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
			}
		})
	}
}

func TestValidateNotification(t *testing.T) {
	tests := []struct {
		name      string
		playerID  string
		category  string
		title     string
		body      string
		expectErr error
	}{
		{
			name:      "valid notification",
			playerID:  "p123",
			category:  NotificationCategorySystem,
			title:     "Reward received",
			body:      "You received 100 gold from adventure.",
			expectErr: nil,
		},
		{
			name:      "empty player ID",
			playerID:  "   ",
			category:  NotificationCategorySystem,
			title:     "Title",
			body:      "Body",
			expectErr: ErrInvalidPlayerID,
		},
		{
			name:      "empty title",
			playerID:  "p123",
			category:  NotificationCategorySystem,
			title:     "",
			body:      "Body",
			expectErr: ErrEmptyTitle,
		},
		{
			name:      "title too long",
			playerID:  "p123",
			category:  NotificationCategorySystem,
			title:     strings.Repeat("a", MaxTitleLength+1),
			body:      "Body",
			expectErr: ErrTitleTooLong,
		},
		{
			name:      "empty body",
			playerID:  "p123",
			category:  NotificationCategorySystem,
			title:     "Title",
			body:      "   ",
			expectErr: ErrEmptyBody,
		},
		{
			name:      "body too long",
			playerID:  "p123",
			category:  NotificationCategorySystem,
			title:     "Title",
			body:      strings.Repeat("a", MaxBodyLength+1),
			expectErr: ErrBodyTooLong,
		},
		{
			name:      "valid multiline body",
			playerID:  "p123",
			category:  NotificationCategorySystem,
			title:     "Reward",
			body:      "Line 1\r\nLine 2",
			expectErr: nil,
		},
		{
			name:      "category too long",
			playerID:  "p123",
			category:  strings.Repeat("c", MaxCategoryLen+1),
			title:     "Title",
			body:      "Body",
			expectErr: ErrCategoryTooLong,
		},
		{
			name:      "control character in body",
			playerID:  "p123",
			category:  NotificationCategorySystem,
			title:     "Title",
			body:      "Line 1\nBad\x00Body",
			expectErr: validation.ErrControlCharacter,
		},
		{
			name:      "zero-width in title",
			playerID:  "p123",
			category:  NotificationCategorySystem,
			title:     "Bad\u200BTitle",
			body:      "Body",
			expectErr: validation.ErrZeroWidth,
		},
		{
			name:      "bidi override in body",
			playerID:  "p123",
			category:  NotificationCategorySystem,
			title:     "Title",
			body:      "Bad\u202EBody",
			expectErr: validation.ErrBidiOverride,
		},
		{
			name:      "zalgo in category",
			playerID:  "p123",
			category:  "Z\u20D0\u20D1\u20D2algo",
			title:     "Title",
			body:      "Body",
			expectErr: validation.ErrZalgo,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, _, _, _, err := ValidateNotification(tt.playerID, tt.category, tt.title, tt.body, "")
			if tt.expectErr != nil {
				if !errors.Is(err, tt.expectErr) {
					t.Fatalf("expected error %v, got %v", tt.expectErr, err)
				}
			} else {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
			}
		})
	}
}

func TestValidateNotificationLink(t *testing.T) {
	tests := []struct {
		name      string
		link      string
		want      string
		expectErr error
	}{
		{name: "empty link stays optional", link: "  ", want: ""},
		{name: "root-relative path", link: "/home", want: "/home"},
		{name: "https URL", link: "https://example.com", want: "https://example.com"},
		{name: "too long", link: "/" + strings.Repeat("x", MaxLinkLen), expectErr: ErrLinkTooLong},
		{name: "javascript scheme", link: "javascript:alert(1)", expectErr: validation.ErrInvalidLink},
		{name: "protocol-relative", link: "//evil.example", expectErr: validation.ErrInvalidLink},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, _, _, got, err := ValidateNotification("p123", NotificationCategorySystem, "Title", "Body", tt.link)
			if !errors.Is(err, tt.expectErr) {
				t.Fatalf("expected error %v, got %v", tt.expectErr, err)
			}
			if got != tt.want {
				t.Errorf("link = %q, want %q", got, tt.want)
			}
		})
	}
}
