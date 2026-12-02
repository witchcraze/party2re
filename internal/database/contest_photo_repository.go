package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/contest"
	"github.com/witchcraze/party2re/internal/id"
)

func marshalCapture(c contest.ScreenshotCapture) (string, error) {
	if c.Members == nil {
		c.Members = []contest.ScreenshotMember{}
	}
	if c.Logs == nil {
		c.Logs = []contest.ScreenshotLogEntry{}
	}
	b, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func unmarshalCapture(raw sql.NullString) (contest.ScreenshotCapture, error) {
	var c contest.ScreenshotCapture
	if raw.Valid && raw.String != "" {
		if err := json.Unmarshal([]byte(raw.String), &c); err != nil {
			return contest.ScreenshotCapture{}, err
		}
	}
	if c.Members == nil {
		c.Members = []contest.ScreenshotMember{}
	}
	if c.Logs == nil {
		c.Logs = []contest.ScreenshotLogEntry{}
	}
	return c, nil
}

// Photos

func (r *ContestRepository) SavePhoto(ctx context.Context, p contest.Photo) error {
	if p.ID == "" {
		p.ID = id.New()
	}
	now := time.Now().UTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = now
	}
	captureJSON, err := marshalCapture(p.Capture)
	if err != nil {
		return err
	}

	_, err = ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO character_photos (id, character_id, capture_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			capture_json = VALUES(capture_json),
			updated_at = VALUES(updated_at)
	`, p.ID, p.CharacterID, captureJSON, p.CreatedAt, p.UpdatedAt)
	return err
}

func (r *ContestRepository) FindPhotoByID(ctx context.Context, id string) (contest.Photo, error) {
	row := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT id, character_id, capture_json, created_at, updated_at
		FROM character_photos
		WHERE id = ?
	`, id)
	return r.scanPhoto(row)
}

func (r *ContestRepository) FindPhotoByIDForUpdate(ctx context.Context, id string) (contest.Photo, error) {
	row := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT id, character_id, capture_json, created_at, updated_at
		FROM character_photos
		WHERE id = ?
		FOR UPDATE
	`, id)
	return r.scanPhoto(row)
}

func (r *ContestRepository) ListPhotosByCharacterID(ctx context.Context, characterID string) ([]contest.Photo, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT id, character_id, capture_json, created_at, updated_at
		FROM character_photos
		WHERE character_id = ?
		ORDER BY created_at DESC, id ASC
	`, characterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var photos []contest.Photo
	for rows.Next() {
		p, err := r.scanPhoto(rows)
		if err != nil {
			return nil, err
		}
		photos = append(photos, p)
	}
	return photos, rows.Err()
}

func (r *ContestRepository) CountPhotosByCharacterID(ctx context.Context, characterID string) (int, error) {
	var count int
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM character_photos
		WHERE character_id = ?
	`, characterID).Scan(&count)
	return count, err
}

func (r *ContestRepository) DeletePhoto(ctx context.Context, id string) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		DELETE FROM character_photos
		WHERE id = ?
	`, id)
	return err
}

func (r *ContestRepository) scanPhoto(row interface{ Scan(...any) error }) (contest.Photo, error) {
	var p contest.Photo
	var captureRaw sql.NullString
	err := row.Scan(&p.ID, &p.CharacterID, &captureRaw, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return contest.Photo{}, contest.ErrPhotoNotFound
		}
		return contest.Photo{}, err
	}
	p.Capture, err = unmarshalCapture(captureRaw)
	if err != nil {
		return contest.Photo{}, err
	}
	return p, nil
}

// Public Screenshot Feed

// LockScreenshotFeedForUpdate acquires an exclusive Rank-0 lock on screenshot_feed_lock
// so concurrent captures across different characters serialize before inserting and pruning.
func (r *ContestRepository) LockScreenshotFeedForUpdate(ctx context.Context) error {
	exec := ExecutorFromContext(ctx, r.db)
	var lockID int
	err := exec.QueryRowContext(ctx, `SELECT id FROM screenshot_feed_lock WHERE id = 1 FOR UPDATE`).Scan(&lockID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := exec.ExecContext(ctx, `
		INSERT INTO screenshot_feed_lock (id) VALUES (1)
		ON DUPLICATE KEY UPDATE id = id
	`); err != nil {
		return err
	}
	return exec.QueryRowContext(ctx, `SELECT id FROM screenshot_feed_lock WHERE id = 1 FOR UPDATE`).Scan(&lockID)
}

func (r *ContestRepository) AppendScreenshotFeed(ctx context.Context, entry contest.ScreenshotFeedEntry, maxEntries int) error {
	if entry.ID == "" {
		entry.ID = id.New()
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	captureJSON, err := marshalCapture(entry.Capture)
	if err != nil {
		return err
	}
	return RunInTx(ctx, r.db, func(txCtx context.Context) error {
		if err := r.LockScreenshotFeedForUpdate(txCtx); err != nil {
			return err
		}
		exec := ExecutorFromContext(txCtx, r.db)
		if _, err := exec.ExecContext(txCtx, `
			INSERT INTO screenshot_feed (id, capture_json, created_at)
			VALUES (?, ?, ?)
		`, entry.ID, captureJSON, entry.CreatedAt); err != nil {
			return err
		}
		if maxEntries > 0 {
			var cutoff uint64
			err := exec.QueryRowContext(txCtx, `
				SELECT seq
				FROM screenshot_feed
				ORDER BY seq DESC
				LIMIT 1 OFFSET ?
			`, maxEntries).Scan(&cutoff)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return nil
				}
				return err
			}
			if _, err := exec.ExecContext(txCtx, `
				DELETE FROM screenshot_feed
				WHERE seq <= ?
			`, cutoff); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *ContestRepository) ListScreenshotFeed(ctx context.Context, limit, offset int) ([]contest.ScreenshotFeedEntry, int, error) {
	exec := ExecutorFromContext(ctx, r.db)
	var total int
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM screenshot_feed`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := exec.QueryContext(ctx, `
		SELECT id, capture_json, created_at
		FROM screenshot_feed
		ORDER BY seq DESC
		LIMIT ? OFFSET ?
	`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	entries := []contest.ScreenshotFeedEntry{}
	for rows.Next() {
		var entry contest.ScreenshotFeedEntry
		var captureRaw sql.NullString
		if err := rows.Scan(&entry.ID, &captureRaw, &entry.CreatedAt); err != nil {
			return nil, 0, err
		}
		entry.Capture, err = unmarshalCapture(captureRaw)
		if err != nil {
			return nil, 0, err
		}
		entries = append(entries, entry)
	}
	return entries, total, rows.Err()
}
