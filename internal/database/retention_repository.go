package database

import (
	"context"
	"database/sql"
	"errors"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

const selectRetentionEvidence = `
	SELECT c.player_id, c.id, c.level, c.job_level, COALESCE(a.last_gameplay_at, 0), COALESCE(a.is_baseline, FALSE)
	FROM characters c LEFT JOIN character_activity a ON a.character_id = c.id`

// ListRetentionEvidence returns every playable character, including those without a save clock.
func (r *CharacterRepository) ListRetentionEvidence(ctx context.Context) (list []character.RetentionEvidence, err error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, selectRetentionEvidence+` WHERE c.player_id <> ? ORDER BY c.id`, coreplayer.SystemPlayerID)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var e character.RetentionEvidence
		if err := rows.Scan(&e.PlayerID, &e.CharacterID, &e.Level, &e.JobLevel, &e.LastSave, &e.Baseline); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

// LockRetentionEvidence locks the characters row, which deletion already holds, and the
// save clock that ranks after every other row.
func (r *CharacterRepository) LockRetentionEvidence(ctx context.Context, characterID string) (e character.RetentionEvidence, err error) {
	err = ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, selectRetentionEvidence+` WHERE c.id = ? FOR UPDATE`, characterID).
		Scan(&e.PlayerID, &e.CharacterID, &e.Level, &e.JobLevel, &e.LastSave, &e.Baseline)
	if errors.Is(err, sql.ErrNoRows) {
		err = corecharacter.ErrNotFound
	}
	return e, err
}
