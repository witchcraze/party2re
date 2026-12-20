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
		expectErr error
	}{
		{
			name:      "valid article",
			category:  CategoryAnnouncement,
			title:     "Version 1.0 Released",
			content:   "The game has officially entered version 1.0.",
			expectErr: nil,
		},
		{
			name:      "empty title",
			category:  CategoryAnnouncement,
			title:     "   ",
			content:   "Some content",
			expectErr: ErrEmptyTitle,
		},
		{
			name:      "title too long",
			category:  CategoryAnnouncement,
			title:     strings.Repeat("a", MaxTitleLength+1),
			content:   "Some content",
			expectErr: ErrTitleTooLong,
		},
		{
			name:      "empty content",
			category:  CategoryAnnouncement,
			title:     "Title",
			content:   "   ",
			expectErr: ErrEmptyContent,
		},
		{
			name:      "content too long",
			category:  CategoryAnnouncement,
			title:     "Title",
			content:   strings.Repeat("a", MaxContentLength+1),
			expectErr: ErrContentTooLong,
		},
		{
			name:      "empty category defaults or handles gracefully",
			category:  "",
			title:     "Title",
			content:   "Some content",
			expectErr: nil,
		},
		{
			name:      "valid multiline content",
			category:  CategoryUpdate,
			title:     "Patch Notes",
			content:   "Line 1\r\nLine 2\nLine 3",
			expectErr: nil,
		},
		{
			name:      "category too long",
			category:  strings.Repeat("c", MaxCategoryLen+1),
			title:     "Title",
			content:   "Content",
			expectErr: ErrCategoryTooLong,
		},
		{
			name:      "control character in title",
			category:  CategoryAnnouncement,
			title:     "Bad\x00Title",
			content:   "Content",
			expectErr: validation.ErrControlCharacter,
		},
		{
			name:      "zero-width character in content",
			category:  CategoryAnnouncement,
			title:     "Title",
			content:   "Line 1\nBad\u200BContent",
			expectErr: validation.ErrZeroWidth,
		},
		{
			name:      "bidi override in category",
			category:  "ann\u202Eouncement",
			title:     "Title",
			content:   "Content",
			expectErr: validation.ErrBidiOverride,
		},
		{
			name:      "zalgo in title",
			category:  CategoryAnnouncement,
			content:   "Content",
			title:     "Z\u20D0\u20D1\u20D2algo",
			expectErr: validation.ErrZalgo,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, _, err := ValidateNewsArticle(tt.category, tt.title, tt.content)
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
