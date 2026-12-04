package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/witchcraze/party2re/internal/gvg"
)

type GvGRepository struct {
	db *sql.DB
}

func NewGvGRepository(db *sql.DB) (*GvGRepository, error) {
	if db == nil {
		return nil, errors.New("nil database connection")
	}
	return &GvGRepository{db: db}, nil
}

func (r *GvGRepository) GetOrCreateStanding(ctx context.Context, guildID string) (gvg.GvGStanding, error) {
	var st gvg.GvGStanding
	var gName sql.NullString

	executor := ExecutorFromContext(ctx, r.db)
	query := `
		SELECT s.guild_id, g.name,
		       s.bronze_medals, s.silver_medals, s.gold_medals, s.orders, s.trophies,
		       s.championship_cups, s.champion_cups, s.updated_at
		FROM gvg_standings s
		JOIN guilds g ON s.guild_id = g.id
		WHERE s.guild_id = ?
	`
	err := executor.QueryRowContext(ctx, query, guildID).Scan(
		&st.GuildID, &gName,
		&st.BronzeMedals, &st.SilverMedals, &st.GoldMedals, &st.Orders, &st.Trophies,
		&st.ChampionshipCups, &st.ChampionCups, &st.UpdatedAt,
	)
	if err == nil {
		if gName.Valid {
			st.GuildName = gName.String
		}
		return st, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return gvg.GvGStanding{}, fmt.Errorf("query gvg standing: %w", err)
	}

	// Verify guild exists
	var exists bool
	if err := executor.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM guilds WHERE id = ?)", guildID).Scan(&exists); err != nil || !exists {
		return gvg.GvGStanding{}, gvg.ErrGuildNotFound
	}

	insertQuery := `
		INSERT INTO gvg_standings (guild_id) VALUES (?)
		ON DUPLICATE KEY UPDATE updated_at = updated_at
	`
	if _, err := executor.ExecContext(ctx, insertQuery, guildID); err != nil {
		return gvg.GvGStanding{}, fmt.Errorf("create gvg standing: %w", err)
	}

	return r.GetOrCreateStanding(ctx, guildID)
}
