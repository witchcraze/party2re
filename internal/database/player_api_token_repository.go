package database

import (
	"context"
	"database/sql"
	"errors"
	"time"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

type PlayerAPITokenRepository struct {
	db *sql.DB
}

func NewPlayerAPITokenRepository(db *sql.DB) (*PlayerAPITokenRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &PlayerAPITokenRepository{db: db}, nil
}

// Save stores the player's only token. The single statement replaces a held one
// atomically, so concurrent issues leave exactly one.
func (r *PlayerAPITokenRepository) Save(ctx context.Context, token coreplayer.APIToken) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx,
		`INSERT INTO player_api_tokens (player_id, token_hash, created_at, expires_at) VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE token_hash = VALUES(token_hash), created_at = VALUES(created_at), last_used_at = NULL, expires_at = VALUES(expires_at)`,
		token.PlayerID, token.TokenHash, token.CreatedAt, token.ExpiresAt,
	)
	return err
}

func (r *PlayerAPITokenRepository) FindByTokenHash(ctx context.Context, tokenHash string) (coreplayer.APIToken, error) {
	return r.find(ctx, `token_hash = ?`, tokenHash)
}

func (r *PlayerAPITokenRepository) FindByPlayerID(ctx context.Context, playerID string) (coreplayer.APIToken, error) {
	return r.find(ctx, `player_id = ?`, playerID)
}

func (r *PlayerAPITokenRepository) find(ctx context.Context, where, value string) (coreplayer.APIToken, error) {
	var t coreplayer.APIToken
	var lastUsedAt, expiresAt sql.NullTime
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx,
		`SELECT player_id, token_hash, created_at, last_used_at, expires_at FROM player_api_tokens WHERE `+where, value,
	).Scan(&t.PlayerID, &t.TokenHash, &t.CreatedAt, &lastUsedAt, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return coreplayer.APIToken{}, coreplayer.ErrAPITokenNotFound
	}
	if err != nil {
		return coreplayer.APIToken{}, err
	}
	if lastUsedAt.Valid {
		t.LastUsedAt = &lastUsedAt.Time
	}
	if expiresAt.Valid {
		t.ExpiresAt = &expiresAt.Time
	}
	return t, nil
}

// TouchLastUsed matches the digest, so a token replaced meanwhile is not marked as used.
func (r *PlayerAPITokenRepository) TouchLastUsed(ctx context.Context, tokenHash string, lastUsed time.Time) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `UPDATE player_api_tokens SET last_used_at = ? WHERE token_hash = ?`, lastUsed.UTC(), tokenHash)
	return err
}

func (r *PlayerAPITokenRepository) DeleteByPlayerID(ctx context.Context, playerID string) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `DELETE FROM player_api_tokens WHERE player_id = ?`, playerID)
	return err
}
