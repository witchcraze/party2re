package database

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/character"
)

func (r *CharacterRepository) RecordFirstSave(ctx context.Context, characterID string) error {
	return RunInTx(ctx, r.db, func(ctx context.Context) error {
		return recordSave(ctx, ExecutorFromContext(ctx, r.db), characterID, time.Now().Unix())
	})
}

// ActivityRepository reads the per-character gameplay save clock.
type ActivityRepository struct {
	db *sql.DB
}

func NewActivityRepository(db *sql.DB) (*ActivityRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &ActivityRepository{db: db}, nil
}

func (r *ActivityRepository) LastSave(ctx context.Context, characterID string) (time.Time, error) {
	var at int64
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx,
		`SELECT last_gameplay_at FROM character_activity WHERE character_id = ? AND NOT is_baseline`, characterID).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(at, 0).UTC(), nil
}

// recordSave ends a root transaction: it stores the character's gameplay save and, when
// the sampled clock is due, publishes the presence sample.
func recordSave(ctx context.Context, exec sqlContextExecutor, characterID string, at int64) error {
	if err := saveActivity(ctx, exec, characterID, at); err != nil {
		return err
	}
	res, err := exec.ExecContext(ctx, `
		UPDATE character_activity SET presence_sampled_at = ?
		WHERE character_id = ? AND (presence_sampled_at IS NULL OR ? > presence_sampled_at + ?)`,
		at, characterID, at, character.PresenceWindowSeconds)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	return publishPresence(ctx, exec, characterID, character.PresenceSample, at)
}

// saveActivity advances the gameplay save clock. character_activity and the snapshots
// it owns rank after every other lock, so it must not lock the characters row.
func saveActivity(ctx context.Context, exec sqlContextExecutor, characterID string, at int64) error {
	res, err := exec.ExecContext(ctx, `
		UPDATE character_activity SET last_gameplay_at = GREATEST(last_gameplay_at, ?), is_baseline = FALSE
		WHERE character_id = ?`, at, characterID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	// Either a save within the same second, or a character without a row yet. Only
	// the latter inserts, because the foreign key check locks the characters row.
	var missing bool
	err = exec.QueryRowContext(ctx, `
		SELECT a.character_id IS NULL FROM characters c
		LEFT JOIN character_activity a ON a.character_id = c.id
		WHERE c.id = ?`, characterID).Scan(&missing)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !missing) {
		return nil
	}
	if err != nil {
		return err
	}
	// Not INSERT ... SELECT: its read view makes MariaDB fail a concurrent first save (1020).
	_, err = exec.ExecContext(ctx, `
		INSERT INTO character_activity (character_id, last_gameplay_at, is_baseline) VALUES (?, ?, FALSE)
		ON DUPLICATE KEY UPDATE last_gameplay_at = GREATEST(last_gameplay_at, VALUES(last_gameplay_at)), is_baseline = FALSE`,
		characterID, at)
	return err
}

// activityExecutor commits a standalone write together with the pending save.
type activityExecutor struct{ *sql.DB }

func (e activityExecutor) ExecContext(ctx context.Context, query string, args ...any) (res sql.Result, err error) {
	err = RunInTx(ctx, e.DB, func(ctx context.Context) error {
		res, err = ExecutorFromContext(ctx, e.DB).ExecContext(ctx, query, args...)
		return err
	})
	return res, err
}
