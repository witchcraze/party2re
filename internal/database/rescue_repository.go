package database

import (
	"context"
	"database/sql"
	"errors"

	"github.com/witchcraze/party2re/internal/rescue"
)

type RescueRepository struct {
	db *sql.DB
}

func NewRescueRepository(db *sql.DB) (*RescueRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &RescueRepository{db: db}, nil
}

func (r *RescueRepository) Save(ctx context.Context, rec rescue.RescueRecord) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO rescue_records (id, character_id, reason, penalty_seconds, created_at, sleep_until)
		VALUES (?, ?, ?, ?, ?, ?)
	`, rec.ID, rec.CharacterID, rec.Reason, rec.PenaltySeconds, rec.CreatedAt, rec.SleepUntil)
	return err
}

func (r *RescueRepository) Settle(ctx context.Context, id string) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `DELETE FROM rescue_records WHERE id = ?`, id)
	return err
}

func (r *RescueRepository) FindOwed(ctx context.Context, characterID string) (rescue.RescueRecord, error) {
	var rec rescue.RescueRecord
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT id, character_id, reason, penalty_seconds, created_at, sleep_until
		FROM rescue_records
		WHERE character_id = ?
	`, characterID).Scan(&rec.ID, &rec.CharacterID, &rec.Reason, &rec.PenaltySeconds, &rec.CreatedAt, &rec.SleepUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return rescue.RescueRecord{}, rescue.ErrNoRescueRecord
	}
	if err != nil {
		return rescue.RescueRecord{}, err
	}
	return rec, nil
}
