package battle

import (
	"context"
	"fmt"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// UnsealClockWriter persists the demon king unseal clock timestamp within the settlement transaction.
type UnsealClockWriter interface {
	SaveUnsealedAt(ctx context.Context, unsealedAt time.Time) error
}

// applyMaoCount increments MaoCount on an explicit demon king unseal event.
func (s *Service) applyMaoCount(char *corecharacter.Character, req ApplyPostBattleRequest) {
	if req.UnsealDemonKing {
		char.MaoCount++
	}
}

func (s *Service) recordUnsealClock(ctx context.Context, req ApplyPostBattleRequest) error {
	if !req.UnsealDemonKing || s.unsealClock == nil {
		return nil
	}
	if err := s.unsealClock.SaveUnsealedAt(ctx, s.now()); err != nil {
		return fmt.Errorf("failed to save unseal clock: %w", err)
	}
	return nil
}
