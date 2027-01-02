package database

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/home"
)

// AddCompanionPhrase adds a taught phrase and removes entries beyond the newest limit.
// The character row lock serializes concurrent teaching so the limit always holds.
func (r *HomeRepository) AddCompanionPhrase(ctx context.Context, phrase home.CompanionPhrase, limit int) error {
	return RunInTx(ctx, r.db, func(txCtx context.Context) error {
		executor := ExecutorFromContext(txCtx, r.db)
		var lockedID string
		err := executor.QueryRowContext(txCtx, `SELECT id FROM characters WHERE id = ? FOR UPDATE`, phrase.CharacterID).Scan(&lockedID)
		if errors.Is(err, sql.ErrNoRows) {
			return home.ErrCharacterNotFound
		}
		if err != nil {
			return err
		}
		if _, err := executor.ExecContext(txCtx, `
			INSERT INTO character_companion_phrases (id, character_id, phrase, created_at)
			VALUES (?, ?, ?, ?)
		`, phrase.ID, phrase.CharacterID, phrase.Phrase, phrase.CreatedAt.UTC()); err != nil {
			return err
		}
		// Deleting by primary key locks only these rows. A DELETE that searches for
		// them may scan the table and wait for the phrases of other characters.
		rows, err := executor.QueryContext(txCtx, `
			SELECT id FROM character_companion_phrases
			WHERE character_id = ?
			ORDER BY created_at DESC, id DESC
			LIMIT 18446744073709551615 OFFSET ?
		`, phrase.CharacterID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		var dropped []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			dropped = append(dropped, id)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range dropped {
			if _, err := executor.ExecContext(txCtx, `DELETE FROM character_companion_phrases WHERE id = ? AND character_id = ?`, id, phrase.CharacterID); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteCompanionPhrase removes a taught phrase belonging to a character.
func (r *HomeRepository) DeleteCompanionPhrase(ctx context.Context, id, characterID string) error {
	executor := ExecutorFromContext(ctx, r.db)
	res, err := executor.ExecContext(ctx, `
		DELETE FROM character_companion_phrases
		WHERE id = ? AND character_id = ?
	`, id, characterID)
	if err != nil {
		return err
	}

	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		// Another character's phrase is indistinguishable from a missing one.
		return home.ErrPhraseNotFound
	}
	return nil
}

// ListCompanionPhrases returns a character's taught phrases, newest first.
func (r *HomeRepository) ListCompanionPhrases(ctx context.Context, characterID string) ([]home.CompanionPhrase, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT id, character_id, phrase, created_at
		FROM character_companion_phrases
		WHERE character_id = ?
		ORDER BY created_at DESC, id DESC
	`, characterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var phrases []home.CompanionPhrase
	for rows.Next() {
		var p home.CompanionPhrase
		if err := rows.Scan(&p.ID, &p.CharacterID, &p.Phrase, &p.CreatedAt); err != nil {
			return nil, err
		}
		phrases = append(phrases, p)
	}

	return phrases, rows.Err()
}

// AddDeliveryNotice records an incoming delivery notice for a character.
func (r *HomeRepository) AddDeliveryNotice(ctx context.Context, notice home.DeliveryNotice) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO character_delivery_notices (id, character_id, notice_type, message, created_at)
		VALUES (?, ?, ?, ?, ?)
	`, notice.ID, notice.CharacterID, notice.NoticeType, notice.Message, notice.CreatedAt.UTC())
	return err
}

// HasDeliveryNotice reports a waiting notice of the type, locking
// the matching rows so a concurrent clear commits first or waits.
func (r *HomeRepository) HasDeliveryNotice(ctx context.Context, characterID, noticeType string) (bool, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT id FROM character_delivery_notices
		WHERE character_id = ? AND notice_type = ?
		FOR UPDATE
	`, characterID, noticeType)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	found := rows.Next()
	return found, rows.Err()
}

// ListDeliveryNotices returns the character's newest waiting notices.
func (r *HomeRepository) ListDeliveryNotices(ctx context.Context, characterID string) ([]home.DeliveryNotice, error) {
	return r.ListDeliveryNoticesPage(ctx, characterID, 50, 0, time.Time{}, "")
}

// ListDeliveryNoticesPage reads waiting notices without changing them.
func (r *HomeRepository) ListDeliveryNoticesPage(ctx context.Context, characterID string, limit, offset int, beforeTime time.Time, beforeID string) ([]home.DeliveryNotice, error) {
	query := `SELECT id, character_id, notice_type, message, created_at
		FROM character_delivery_notices WHERE character_id = ?`
	args := []any{characterID}
	if !beforeTime.IsZero() {
		query += ` AND (created_at < ? OR (created_at = ? AND id < ?))`
		args = append(args, beforeTime.UTC(), beforeTime.UTC(), beforeID)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	return r.listDeliveryNotices(ctx, query, args...)
}

func (r *HomeRepository) listDeliveryNotices(ctx context.Context, query string, args ...any) ([]home.DeliveryNotice, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notices := []home.DeliveryNotice{}
	for rows.Next() {
		var n home.DeliveryNotice
		if err := rows.Scan(&n.ID, &n.CharacterID, &n.NoticeType, &n.Message, &n.CreatedAt); err != nil {
			return nil, err
		}
		notices = append(notices, n)
	}
	return notices, rows.Err()
}

// ClearDeliveryNotices deletes the character's listed notices.
func (r *HomeRepository) ClearDeliveryNotices(ctx context.Context, characterID string, noticeIDs []string) error {
	if len(noticeIDs) == 0 {
		return nil
	}
	args := make([]any, 0, len(noticeIDs)+1)
	args = append(args, characterID)
	for _, id := range noticeIDs {
		args = append(args, id)
	}
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		DELETE FROM character_delivery_notices
		WHERE character_id = ? AND id IN (?`+strings.Repeat(",?", len(noticeIDs)-1)+`)
	`, args...)
	return err
}
