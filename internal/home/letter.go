package home

import (
	"context"
	"errors"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
)

// WithCharacterNames supplies the lookup of characters addressed by letters.
func WithCharacterNames(names placelog.CharacterNameLookup) ServiceOption {
	return func(s *Service) { s.names = names }
}

// SendLetterTo sends a letter to the character the player named.
func (s *Service) SendLetterTo(ctx context.Context, senderID, recipientName, content string) (Letter, error) {
	recipient, err := placelog.ResolveRecipient(ctx, s.names, recipientName)
	if err != nil {
		return Letter{}, err
	}
	return s.sendLetter(ctx, senderID, recipient.ID, content, placelog.RecipientNotFoundError{Name: recipient.Name})
}

// SendLetter sends a player-to-player letter in the sender's own color, as
// legacy writes $m{color} (lib/system.cgi send_letter).
func (s *Service) SendLetter(ctx context.Context, senderID, recipientID, content string) (Letter, error) {
	return s.sendLetter(ctx, senderID, recipientID, content, ErrCharacterNotFound)
}

func (s *Service) sendLetter(ctx context.Context, senderID, recipientID, content string, recipientMissingErr error) (Letter, error) {
	validContent, err := ValidateLetter(senderID, recipientID, content, s.letterMaxLength)
	if err != nil {
		return Letter{}, err
	}

	sender, err := s.charReader.FindByID(ctx, senderID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return Letter{}, ErrCharacterNotFound
		}
		return Letter{}, err
	}

	recipient, err := s.charReader.FindByID(ctx, recipientID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return Letter{}, recipientMissingErr
		}
		return Letter{}, err
	}
	if err := s.requireActiveOwner(ctx, recipient.PlayerID); err != nil {
		if errors.Is(err, ErrCharacterNotFound) {
			return Letter{}, recipientMissingErr
		}
		return Letter{}, err
	}

	now := s.nowFunc().UTC()
	letter := Letter{
		ID:                   id.New(),
		SenderCharacterID:    sender.ID,
		SenderName:           sender.Name,
		RecipientCharacterID: recipient.ID,
		RecipientName:        recipient.Name,
		Content:              validContent,
		Color:                sender.Color,
		IsRead:               false,
		ReadAt:               nil,
		CreatedAt:            now,
	}

	if err := s.repo.CreateLetter(ctx, letter, s.letterLogLimit, s.letterWait); err != nil {
		return Letter{}, err
	}

	return letter, nil
}
