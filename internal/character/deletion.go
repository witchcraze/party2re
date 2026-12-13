package character

import (
	"context"
	"errors"
	"strings"
)

// Delete validates character ownership (if playerID is provided) and deletes the character,
// its hook-owned associations and its records in one transaction.
func (s *Service) Delete(ctx context.Context, playerID, characterID string) error {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return ErrNotFound
	}
	playerID = strings.TrimSpace(playerID)
	return s.runInTx(ctx, func(txCtx context.Context) error {
		char, err := s.repository.FindByID(txCtx, characterID)
		if err != nil {
			return err
		}
		if playerID != "" && char.PlayerID != playerID {
			return ErrForbidden
		}
		return s.deleteCharacter(txCtx, characterID, s.repository.Delete)
	})
}

// DeleteByPlayerID deletes the player's character in one transaction; a failure
// leaves it intact.
func (s *Service) DeleteByPlayerID(ctx context.Context, playerID string) error {
	playerID = strings.TrimSpace(playerID)
	if playerID == "" {
		return ErrInvalidPlayer
	}
	return s.runInTx(ctx, func(txCtx context.Context) error {
		char, err := s.GetForPlayer(txCtx, playerID)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return s.deleteCharacter(txCtx, char.ID, s.repository.Delete)
	})
}

// deleteCharacter runs inside the caller's transaction in lock-rank order: shared rows
// (Rank 0), cleanup hooks (character, then feature rows), then the mailbox set, then
// remove for the character's records.
func (s *Service) deleteCharacter(ctx context.Context, id string, remove func(context.Context, string) error) error {
	if err := s.repository.DeleteSharedRows(ctx, id); err != nil {
		return err
	}
	for _, hook := range s.cleanupHooks {
		if err := hook.CleanupCharacters(ctx, id); err != nil {
			return err
		}
	}
	if err := s.repository.LockDeletionLetters(ctx, id); err != nil {
		return err
	}
	return remove(ctx, id)
}
