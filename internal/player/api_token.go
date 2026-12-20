package player

import (
	"context"
	"errors"
	"log/slog"
	"time"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

var errAPITokensNotConfigured = errors.New("api token repository not configured")

// IssueAPIToken creates the player's personal access token, replacing the one they hold.
func (s *Service) IssueAPIToken(ctx context.Context, playerID string, expiresAt *time.Time) (coreplayer.APIToken, string, error) {
	if s.apiTokens == nil {
		return coreplayer.APIToken{}, "", errAPITokensNotConfigured
	}
	if coreplayer.IsReservedPlayerID(playerID) {
		return coreplayer.APIToken{}, "", coreplayer.ErrPlayerNotFound
	}
	token, plaintext, err := coreplayer.NewAPIToken(playerID, expiresAt, s.now())
	if err != nil {
		s.logger.Warn(ctx, "player.issue_token", slog.String("player_id", playerID), slog.String("reason", err.Error()))
		return coreplayer.APIToken{}, "", err
	}
	if err := s.apiTokens.Save(ctx, token); err != nil {
		s.logger.Error(ctx, "player.issue_token", err, slog.String("player_id", playerID))
		return coreplayer.APIToken{}, "", err
	}
	s.logger.Info(ctx, "player.issue_token", slog.String("player_id", playerID))
	return token, plaintext, nil
}

// GetAPIToken returns the player's token, or ErrAPITokenNotFound when they hold none.
func (s *Service) GetAPIToken(ctx context.Context, playerID string) (coreplayer.APIToken, error) {
	if s.apiTokens == nil {
		return coreplayer.APIToken{}, errAPITokensNotConfigured
	}
	if coreplayer.IsReservedPlayerID(playerID) {
		return coreplayer.APIToken{}, coreplayer.ErrPlayerNotFound
	}
	return s.apiTokens.FindByPlayerID(ctx, playerID)
}

// RevokeAPIToken deletes the player's token; holding none is success, so a lost response can be repeated.
func (s *Service) RevokeAPIToken(ctx context.Context, playerID string) error {
	if s.apiTokens == nil {
		return errAPITokensNotConfigured
	}
	if coreplayer.IsReservedPlayerID(playerID) {
		return coreplayer.ErrPlayerNotFound
	}
	if err := s.apiTokens.DeleteByPlayerID(ctx, playerID); err != nil {
		s.logger.Warn(ctx, "player.revoke_token", slog.String("player_id", playerID), slog.String("reason", "revoke_failed"))
		return err
	}
	s.logger.Info(ctx, "player.revoke_token", slog.String("player_id", playerID))
	return nil
}
