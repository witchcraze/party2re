package character

import (
	"context"
	"errors"
)

// DeleteByPlayerID returns the removed character ID, or "" if absent. Expiry requires a live character
// and a final eligibility check after all rows a concurrent save may hold.
func (s *Service) DeleteByPlayerID(ctx context.Context, playerID string, confirm func(context.Context, string) error) (string, error) {
	var id string
	err := s.txProvider.RunInTx(ctx, func(ctx context.Context) error {
		char, err := s.GetForPlayer(ctx, playerID)
		if confirm == nil && errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		id = char.ID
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
		var check func(context.Context) error
		if confirm != nil {
			check = func(ctx context.Context) error { return confirm(ctx, id) }
		}
		return s.repository.DeleteIf(ctx, id, check)
	})
	if err != nil {
		return "", err
	}
	return id, nil
}
