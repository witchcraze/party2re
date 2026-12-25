package character

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"
)

// GetProfile retrieves a character's stats and public profile. It propagates
// repository storage and context cancellation errors; genuinely missing profiles
// remain supported by returning a default profile.
func (s *Service) GetProfile(ctx context.Context, characterID string) (ProfileView, error) {
	char, err := s.repository.FindByID(ctx, characterID)
	if err != nil {
		return ProfileView{}, err
	}
	if err := requireActivePlayer(ctx, s.players, char.PlayerID); err != nil {
		return ProfileView{}, err
	}

	profile := Profile{
		CharacterID: characterID,
		BioData:     make(map[string]string),
		UpdatedAt:   time.Now().UTC(),
	}

	if s.profileRepo != nil {
		stored, err := s.profileRepo.GetProfile(ctx, characterID)
		if err != nil {
			if !errors.Is(err, ErrNotFound) {
				return ProfileView{}, err
			}
		} else if stored.CharacterID != "" {
			profile = stored
		}
	}

	return ProfileView{
		Character: char,
		Profile:   profile,
	}, nil
}

type presentationReader interface {
	FindPresentationsByIDs(ctx context.Context, ids []string) (map[string]Presentation, error)
}

// GetPresentations retrieves room display attributes for all requested characters
// in a single batch query when supported by the repository. Missing profiles fall
// back to default presentation values; missing characters return ErrNotFound.
func (s *Service) GetPresentations(ctx context.Context, characterIDs []string) (map[string]Presentation, error) {
	if len(characterIDs) == 0 {
		return map[string]Presentation{}, nil
	}
	unique := make([]string, 0, len(characterIDs))
	seen := make(map[string]struct{}, len(characterIDs))
	for _, id := range characterIDs {
		if id == "" {
			return nil, ErrNotFound
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}

	if reader, ok := s.repository.(presentationReader); ok && !s.customProfileRepo {
		rows, err := reader.FindPresentationsByIDs(ctx, unique)
		if err != nil {
			return nil, err
		}
		for _, id := range unique {
			if _, ok := rows[id]; !ok {
				return nil, ErrNotFound
			}
		}
		return rows, nil
	}

	result := make(map[string]Presentation, len(unique))
	for _, id := range unique {
		view, err := s.GetProfile(ctx, id)
		if err != nil {
			return nil, err
		}
		result[id] = Presentation{
			CharacterID: view.Character.ID,
			Color:       view.Character.Color,
			AvatarURL:   view.Profile.AvatarURL,
			AuraEffect:  view.Profile.AuraEffect,
		}
	}
	return result, nil
}

// UpdateProfile replaces the character's legacy profile fields, as the legacy
// form submits every field (lib/profile.cgi:112-136). The row lock serializes it
// with other profile writers, which keep their own columns.
func (s *Service) UpdateProfile(ctx context.Context, characterID string, bio map[string]string) (Profile, error) {
	if err := ValidateBioData(bio); err != nil {
		return Profile{}, err
	}

	var result Profile
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		if _, err := s.findForUpdate(txCtx, characterID); err != nil {
			return err
		}

		currentProfile, err := s.storedProfile(txCtx, characterID)
		if err != nil {
			return err
		}
		currentProfile.BioData = maps.Clone(bio)
		if currentProfile.BioData == nil {
			currentProfile.BioData = make(map[string]string)
		}
		currentProfile.UpdatedAt = time.Now().UTC()
		if err := s.profileRepo.SaveProfile(txCtx, currentProfile); err != nil {
			return err
		}

		result = currentProfile
		return nil
	})
	if err != nil {
		return Profile{}, err
	}

	return result, nil
}

// SetPersonality sets the profile's personality field (legacy profile key
// "character") while preserving other fields, creating the profile when absent,
// and announces it publicly in the same transaction.
// Transaction: RunInTx (joins an ambient transaction)
// Lock Order: characters(2) -> character_profiles
func (s *Service) SetPersonality(ctx context.Context, characterID, personality string) error {
	return s.txProvider.RunInTx(ctx, func(ctx context.Context) error {
		char, err := s.findForUpdate(ctx, characterID)
		if err != nil {
			return err
		}
		profile, err := s.storedProfile(ctx, characterID)
		if err != nil {
			return err
		}
		profile.BioData[PersonalityBioKey] = personality
		profile.UpdatedAt = time.Now().UTC()
		if err := s.profileRepo.SaveProfile(ctx, profile); err != nil {
			return err
		}
		return s.news.PublishNews(ctx, "character", fmt.Sprintf("%sの性格が「%s」に変わりました。", char.Name, personality))
	})
}

// storedProfile is the stored profile, or an empty one with a non-nil BioData.
func (s *Service) storedProfile(ctx context.Context, characterID string) (Profile, error) {
	if s.profileRepo == nil {
		return Profile{}, errors.New("profile repository is not configured")
	}
	profile, err := s.profileRepo.GetProfile(ctx, characterID)
	if errors.Is(err, ErrNotFound) || (err == nil && profile.CharacterID == "") {
		profile, err = Profile{CharacterID: characterID}, nil
	}
	if err != nil {
		return Profile{}, err
	}
	if profile.BioData == nil {
		profile.BioData = make(map[string]string)
	}
	return profile, nil
}
