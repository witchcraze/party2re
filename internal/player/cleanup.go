package player

import (
	"context"
	"log/slog"
)

func WithPlaceLeave(leave func(context.Context, string) error) Option {
	return func(s *Service) { s.leavePlace = leave }
}

// Valkey failures cannot undo the committed deletion or ban.
func (s *Service) cleanupAfterCommit(ctx context.Context, operation, playerID, characterID string) {
	if err := s.sessions.DeleteByPlayerID(ctx, playerID); err != nil {
		s.logger.Error(ctx, operation+".sessions", err, slog.String("player_id", playerID))
	}
	if characterID != "" && s.leavePlace != nil {
		if err := s.leavePlace(ctx, characterID); err != nil {
			s.logger.Warn(ctx, operation+".leave", slog.String("character_id", characterID), slog.String("error", err.Error()))
		}
	}
	s.logger.Info(ctx, operation, slog.String("player_id", playerID))
}
