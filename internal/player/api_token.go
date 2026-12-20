package player

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/validation"
)

// CreateAPIToken creates a new Personal Access Token for the specified player.
func (s *Service) CreateAPIToken(ctx context.Context, playerID string, name string, expiresAt *time.Time) (coreplayer.APIToken, string, error) {
	if s.apiTokens == nil {
		return coreplayer.APIToken{}, "", errors.New("api token repository not configured")
	}
	if coreplayer.IsReservedPlayerID(playerID) {
		return coreplayer.APIToken{}, "", coreplayer.ErrPlayerNotFound
	}
	// REST names skip the gateway's text checks, so they are applied here.
	clean, err := validation.ValidateSingleLine(name, coreplayer.MaxAPITokenNameLen)
	if err != nil {
		err = fmt.Errorf("%w: %w", coreplayer.ErrInvalidAPITokenName, err)
		s.logger.Warn(ctx, "player.create_token", slog.String("player_id", playerID), slog.String("reason", err.Error()))
		return coreplayer.APIToken{}, "", err
	}
	token, plaintext, err := coreplayer.NewAPIToken(playerID, clean, expiresAt, s.now())
	if err != nil {
		s.logger.Warn(ctx, "player.create_token", slog.String("player_id", playerID), slog.String("reason", err.Error()))
		return coreplayer.APIToken{}, "", err
	}
	if err := s.apiTokens.Save(ctx, token); err != nil {
		s.logger.Error(ctx, "player.create_token", err, slog.String("player_id", playerID))
		return coreplayer.APIToken{}, "", err
	}
	s.logger.Info(ctx, "player.create_token", slog.String("player_id", playerID), slog.String("pat_id", token.ID))
	return token, plaintext, nil
}

// ListAPITokens returns all API tokens belonging to the specified player.
func (s *Service) ListAPITokens(ctx context.Context, playerID string) ([]coreplayer.APIToken, error) {
	if s.apiTokens == nil {
		return nil, errors.New("api token repository not configured")
	}
	if coreplayer.IsReservedPlayerID(playerID) {
		return nil, coreplayer.ErrPlayerNotFound
	}
	return s.apiTokens.FindByPlayerID(ctx, playerID)
}

// RevokeAPIToken revokes (deletes) a specific API token belonging to the player.
func (s *Service) RevokeAPIToken(ctx context.Context, playerID, tokenID string) error {
	if s.apiTokens == nil {
		return errors.New("api token repository not configured")
	}
	if coreplayer.IsReservedPlayerID(playerID) {
		return coreplayer.ErrPlayerNotFound
	}
	if err := s.apiTokens.Revoke(ctx, playerID, tokenID); err != nil {
		s.logger.Warn(ctx, "player.revoke_token", slog.String("player_id", playerID), slog.String("pat_id", tokenID), slog.String("reason", "revoke_failed"))
		return err
	}
	s.logger.Info(ctx, "player.revoke_token", slog.String("player_id", playerID), slog.String("pat_id", tokenID))
	return nil
}
