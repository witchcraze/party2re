package contest

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/pagination"
	"github.com/witchcraze/party2re/internal/validation"
)

const ngScreenshotThreshold = 5

var ngScreenshotPattern = regexp.MustCompile(`死|殺|呪|しね|シネ|コロス|ころす`)

// IsNGScreenshot reports whether the captured log texts reach the legacy
// public-feed NG threshold (lib/system.cgi:1572-1596). Title, member names, and
// speaker names are excluded, matching legacy markup stripping.
func IsNGScreenshot(capture ScreenshotCapture) bool {
	count := 0
	for _, entry := range capture.Logs {
		matches := ngScreenshotPattern.FindAllStringIndex(entry.Text, ngScreenshotThreshold-count)
		count += len(matches)
		if count >= ngScreenshotThreshold {
			return true
		}
	}
	return false
}

func normalizeCapture(capture ScreenshotCapture) ScreenshotCapture {
	members := slices.Clone(capture.Members)
	if members == nil {
		members = []ScreenshotMember{}
	}
	logs := slices.Clone(capture.Logs)
	if len(logs) > MaxScreenshotLogLines {
		logs = logs[:MaxScreenshotLogLines]
	}
	if logs == nil {
		logs = []ScreenshotLogEntry{}
	}
	return ScreenshotCapture{
		Title:   strings.TrimSpace(validation.StripLegacyText(capture.Title)),
		Members: members,
		Logs:    logs,
	}
}

// CaptureScreenshot stores a server-captured screenshot in the character's
// album (enforcing MaxPhotosPerCharacter) and appends it to the public feed
// unless the legacy NG threshold is reached. Reusable by place, casino, and
// combat/run screenshot callers.
func (s *Service) CaptureScreenshot(
	ctx context.Context,
	characterID string,
	capture ScreenshotCapture,
) (Photo, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return Photo{}, ErrCharacterNotFound
	}
	if !capture.ReadyAt.IsZero() && s.nowFunc().Before(capture.ReadyAt) {
		return Photo{}, ErrScreenshotCooldown
	}
	normalized := normalizeCapture(capture)
	willPublish := !IsNGScreenshot(normalized)

	var saved Photo
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		// Rank 0 shared feed lock precedes Rank 2 character lock per lock hierarchy rules.
		if willPublish {
			if err := s.contests.LockScreenshotFeedForUpdate(txCtx); err != nil {
				return err
			}
		}

		if _, err := s.characters.FindByIDForUpdate(txCtx, characterID); err != nil {
			if errors.Is(err, corecharacter.ErrNotFound) {
				return ErrCharacterNotFound
			}
			return err
		}

		count, err := s.contests.CountPhotosByCharacterID(txCtx, characterID)
		if err != nil {
			return err
		}
		if count >= MaxPhotosPerCharacter {
			return ErrMaxPhotosReached
		}

		now := s.nowFunc()
		saved = Photo{
			ID:          id.New(),
			CharacterID: characterID,
			Capture:     normalized,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := s.contests.SavePhoto(txCtx, saved); err != nil {
			return err
		}

		if willPublish {
			feedEntry := ScreenshotFeedEntry{
				ID:        id.New(),
				Capture:   normalized,
				CreatedAt: now,
			}
			if err := s.contests.AppendScreenshotFeed(txCtx, feedEntry, MaxScreenshotFeedEntries); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Photo{}, err
	}
	return saved, nil
}

// ListScreenshotFeed retrieves the public recent-screenshot feed without character IDs.
func (s *Service) ListScreenshotFeed(ctx context.Context, limit, offset int) (pagination.Page[ScreenshotFeedEntry], error) {
	limit, offset = pagination.Normalize(limit, offset)
	items, total, err := s.contests.ListScreenshotFeed(ctx, limit, offset)
	if err != nil {
		return pagination.Page[ScreenshotFeedEntry]{}, err
	}
	if items == nil {
		items = []ScreenshotFeedEntry{}
	}
	return pagination.NewPage(items, total, limit, offset), nil
}

// ListPhotos retrieves all photos owned by a character.
func (s *Service) ListPhotos(ctx context.Context, characterID string) ([]Photo, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return nil, ErrCharacterNotFound
	}
	_, err := s.characters.FindByID(ctx, characterID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return nil, ErrCharacterNotFound
		}
		return nil, err
	}
	return s.contests.ListPhotosByCharacterID(ctx, characterID)
}

// DeletePhoto removes a specific photo owned by a character.
func (s *Service) DeletePhoto(ctx context.Context, characterID, photoID string) error {
	characterID = strings.TrimSpace(characterID)
	photoID = strings.TrimSpace(photoID)
	if characterID == "" {
		return ErrCharacterNotFound
	}
	if photoID == "" {
		return ErrPhotoNotFound
	}

	return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		photo, err := s.contests.FindPhotoByID(txCtx, photoID)
		if err != nil {
			return err
		}
		if photo.CharacterID != characterID {
			return ErrForbidden
		}
		return s.contests.DeletePhoto(txCtx, photoID)
	})
}
