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

func (r *AdventureRepository) AddStageClear(ctx context.Context, characterID, stageID, season string) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO character_stage_clears (character_id, stage_id, season, clear_count)
		VALUES (?, ?, ?, 1)
		ON DUPLICATE KEY UPDATE clear_count = clear_count + 1
	`, characterID, stageID, season)
	return err
}

func (r *AdventureRepository) GetStageClearCounts(ctx context.Context, characterID string) ([]adventure.StageClearCount, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT stage_id, season, clear_count
		FROM character_stage_clears
		WHERE character_id = ?
		ORDER BY stage_id, FIELD(season, 'spring', 'summer', 'autumn', 'winter')
	`, characterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var counts []adventure.StageClearCount
	for rows.Next() {
		var item adventure.StageClearCount
		if err := rows.Scan(&item.StageID, &item.Season, &item.ClearCount); err != nil {
			return nil, err
		}
		item.SeasonalSubID = adventure.SeasonToSubID(item.Season)
		counts = append(counts, item)
	}
	return counts, rows.Err()
}
