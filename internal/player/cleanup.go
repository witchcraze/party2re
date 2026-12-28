package player

import (
	"context"
	"log/slog"
	"time"
)

// WithPlaceLeave sets how a removed character leaves its place. Apply it and
// WithCharacterStateCleaner before serving requests; the services they use are built later.
func WithPlaceLeave(leave func(context.Context, string) error) Option {
	return func(s *Service) { s.leavePlace = leave }
}

// WithCharacterStateCleaner sets what clears a deleted character's state outside SQL. Bans keep that state.
func WithCharacterStateCleaner(clear func(context.Context, string) error) Option {
	return func(s *Service) { s.clearState = clear }
}

// Valkey failures cannot undo the committed deletion or ban. clearState may be nil.
func (s *Service) cleanupAfterCommit(ctx context.Context, operation, playerID, characterID string, clearState func(context.Context, string) error) {
	// No later request retries this, so a caller that disconnects must not stop it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.sessions.DeleteByPlayerID(ctx, playerID); err != nil {
		s.logger.Error(ctx, operation+".sessions", err, slog.String("player_id", playerID))
	}
	if characterID != "" {
		if err := s.leavePlace(ctx, characterID); err != nil {
			s.logger.Warn(ctx, operation+".leave", slog.String("character_id", characterID), slog.String("error", err.Error()))
		}
	}
	if characterID != "" && clearState != nil {
		if err := clearState(ctx, characterID); err != nil {
			s.logger.Error(ctx, operation+".state", err, slog.String("character_id", characterID))
		}
	}
	s.logger.Info(ctx, operation, slog.String("player_id", playerID))
}
