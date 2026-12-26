package database

import (
	"context"
	"errors"
	"time"

	"github.com/go-sql-driver/mysql"
)

// HasRoomExitClaim reports whether this exact room enrollment's exit already committed.
func (r *GvGRepository) HasRoomExitClaim(ctx context.Context, roomID, characterID, joinID string) (bool, error) {
	var claimed bool
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM gvg_exit_claims WHERE room_id = ? AND character_id = ? AND join_id = ?)
	`, roomID, characterID, joinID).Scan(&claimed)
	return claimed, err
}

// ClaimRoomExit records a character's per-join GvG exit and reports whether this call claimed it.
// A concurrent claim of the same join waits for the transaction that holds it.
// Transaction: joins ambient RunInTx
// Lock Order: gvg_exit_claims(0)
func (r *GvGRepository) ClaimRoomExit(ctx context.Context, roomID, characterID, joinID string) (bool, error) {
	if roomID == "" || characterID == "" || joinID == "" {
		return false, errors.New("room_id, character_id, and join_id are required")
	}
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO gvg_exit_claims (room_id, character_id, join_id) VALUES (?, ?, ?)
	`, roomID, characterID, joinID)
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return false, nil
	}
	return err == nil, err
}

// RetireExitClaims deletes up to limit claims older than retention.
func (r *GvGRepository) RetireExitClaims(ctx context.Context, retention time.Duration, limit int) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		DELETE FROM gvg_exit_claims
		WHERE created_at < CURRENT_TIMESTAMP - INTERVAL ? MICROSECOND
		ORDER BY created_at
		LIMIT ?
	`, retention.Microseconds(), limit)
	return err
}
