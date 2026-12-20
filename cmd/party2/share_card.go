package main

import (
	"context"
	"errors"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/home"
)

// homeShareCardSource adapts Home's share-card data to character.ShareCardService.
type homeShareCardSource struct {
	homes interface {
		GetShareCardData(ctx context.Context, characterID string) (home.ShareCardData, error)
	}
}

func (a homeShareCardSource) HomeCardData(ctx context.Context, characterID string) ([]string, string, error) {
	data, err := a.homes.GetShareCardData(ctx, characterID)
	switch {
	case errors.Is(err, home.ErrCharacterNotFound):
		return nil, "", corecharacter.ErrNotFound
	case errors.Is(err, home.ErrUnsafePhrase):
		return nil, "", character.ErrUnsafePresenceData
	case err != nil:
		return nil, "", err
	}
	return data.ResidentNames, data.Phrase, nil
}
