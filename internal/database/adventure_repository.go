package database

import (
	"context"
	"database/sql"
	"errors"

	"github.com/witchcraze/party2re/internal/adventure"
)

type AdventureRepository struct {
	db *sql.DB
}

func NewAdventureRepository(db *sql.DB) (*AdventureRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &AdventureRepository{db: db}, nil
}

func (r *AdventureRepository) Save(ctx context.Context, value adventure.Adventure) error {
	season, subID := adventure.NormalizeSeason(value.Season, value.SeasonalSubID)

	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO adventures
			(id, character_id, adventure_type, is_cleared, seasonal_sub_id, season, resolved)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			is_cleared = VALUES(is_cleared),
			seasonal_sub_id = VALUES(seasonal_sub_id),
			season = VALUES(season),
			resolved = VALUES(resolved)
	`, value.ID, value.CharacterID, value.StageID, value.IsCleared, subID, season, value.Resolved)
	return err
}

func (r *AdventureRepository) GetStageClearCounts(ctx context.Context, characterID string) ([]adventure.StageClearCount, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT
			adventure_type,
			seasonal_sub_id,
			season,
			COUNT(*) AS clear_count
		FROM adventures
		WHERE character_id = ? AND resolved = TRUE AND is_cleared = TRUE
		GROUP BY adventure_type, seasonal_sub_id, season
		ORDER BY adventure_type ASC, seasonal_sub_id ASC
	`, characterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var counts []adventure.StageClearCount
	for rows.Next() {
		var item adventure.StageClearCount
		var seasonStr string
		if err := rows.Scan(&item.StageID, &item.SeasonalSubID, &seasonStr, &item.ClearCount); err != nil {
			return nil, err
		}
		item.Season, item.SeasonalSubID = adventure.NormalizeSeason(seasonStr, item.SeasonalSubID)
		counts = append(counts, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return counts, nil
}
