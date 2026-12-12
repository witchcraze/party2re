package database

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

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

// saveActivity is the last statement of a root transaction: character_activity
// rows rank after every other lock, so it must not lock the characters row.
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
	_, err = exec.ExecContext(ctx, `
		INSERT INTO character_activity (character_id, last_gameplay_at, is_baseline)
		SELECT c.id, ?, FALSE FROM characters c
		WHERE c.id = ? AND NOT EXISTS (SELECT 1 FROM character_activity a WHERE a.character_id = c.id)
		ON DUPLICATE KEY UPDATE last_gameplay_at = GREATEST(character_activity.last_gameplay_at, VALUES(last_gameplay_at)), is_baseline = FALSE`,
		at, characterID)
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
