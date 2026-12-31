package database

import (
	"context"
	"database/sql"

	"github.com/witchcraze/party2re/internal/guild"
)

func (r *GuildRepository) AddDecoration(ctx context.Context, guildID string, d guild.Decoration) error {
	ordinal := sql.NullInt64{Int64: int64(d.Ordinal), Valid: d.Ordinal > 0}
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO guild_decorations (id, guild_id, kind, ordinal, created_at)
		VALUES (?, ?, ?, ?, ?)
	`, d.ID, guildID, d.Kind, ordinal, d.CreatedAt)
	return err
}

func (r *GuildRepository) ListDecorations(ctx context.Context, guildID string) ([]guild.Decoration, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT id, kind, ordinal, created_at FROM guild_decorations
		WHERE guild_id = ? ORDER BY created_at, id
	`, guildID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	decorations := make([]guild.Decoration, 0)
	for rows.Next() {
		var d guild.Decoration
		var ordinal sql.NullInt64
		if err := rows.Scan(&d.ID, &d.Kind, &ordinal, &d.CreatedAt); err != nil {
			return nil, err
		}
		d.Icon = guild.MedalAppearance(d.Kind)
		if ordinal.Valid && ordinal.Int64 > 0 {
			d.Ordinal = int(ordinal.Int64)
		}
		decorations = append(decorations, d)
	}
	return decorations, rows.Err()
}
