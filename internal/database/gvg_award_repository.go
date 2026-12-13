package database

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/guild"
)

// AwardGuilds adds GP and the winner's bronze medal inside the caller's run
// command transaction. A guild that no longer exists is skipped.
// Transaction: ambient (run command). Lock Order: guilds(7, ascending ID) -> guild_decorations(8).
func (r *GvGRepository) AwardGuilds(ctx context.Context, points map[string]int, medalGuildID string) error {
	return RunInTx(ctx, r.db, func(ctx context.Context) error {
		e := ExecutorFromContext(ctx, r.db)
		ids := slices.Sorted(maps.Keys(points))
		if _, ok := points[medalGuildID]; !ok {
			ids = append(ids, medalGuildID)
			slices.Sort(ids)
		}
		guilds := GuildRepository{db: r.db}
		medal := false
		for _, id := range ids {
			if id == "" {
				continue
			}
			var locked string
			err := e.QueryRowContext(ctx, `SELECT id FROM guilds WHERE id = ? FOR UPDATE`, id).Scan(&locked)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if gp := points[id]; gp != 0 {
				if err := guilds.AddPoints(ctx, id, int64(gp)); err != nil {
					return err
				}
			}
			medal = medal || id == medalGuildID
		}
		if !medal {
			return nil
		}
		return guilds.awardWinMedal(ctx, medalGuildID)
	})
}

// awardWinMedal runs inside the reward transaction after the guild row is locked.
func (r *GuildRepository) awardWinMedal(ctx context.Context, guildID string) error {
	e := ExecutorFromContext(ctx, r.db)
	decorations, err := r.ListDecorations(ctx, guildID)
	if err != nil {
		return err
	}
	counts := make(map[string]int)
	for _, decoration := range decorations {
		counts[decoration.Kind]++
	}
	cleared, awarded, ordinal := guild.WinMedalPromotion(counts)
	for _, kind := range cleared {
		if _, err := e.ExecContext(ctx, `DELETE FROM guild_decorations WHERE guild_id = ? AND kind = ?`, guildID, kind); err != nil {
			return err
		}
	}
	medal := guild.NewMedalDecoration(awarded, time.Now())
	medal.Ordinal = ordinal
	return r.AddDecoration(ctx, guildID, medal)
}
