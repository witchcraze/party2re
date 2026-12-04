package database

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"

	"github.com/witchcraze/party2re/internal/gvg"
)

// AwardGuilds adds GP and the winner's bronze medal inside the caller's run
// command transaction. A guild that no longer exists is skipped.
// Transaction: ambient (run command). Lock Order: guilds(7, ascending ID) -> gvg_standings(8).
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
		return r.awardWinMedal(ctx, medalGuildID)
	})
}

// awardWinMedal runs inside the reward transaction after the guild row is locked.
func (r *GvGRepository) awardWinMedal(ctx context.Context, guildID string) error {
	e := ExecutorFromContext(ctx, r.db)
	if _, err := r.GetOrCreateStanding(ctx, guildID); err != nil {
		return err
	}
	var st gvg.GvGStanding
	if err := e.QueryRowContext(ctx, `
		SELECT bronze_medals, silver_medals, gold_medals, orders, trophies, championship_cups, champion_cups
		FROM gvg_standings WHERE guild_id = ? FOR UPDATE
	`, guildID).Scan(&st.BronzeMedals, &st.SilverMedals, &st.GoldMedals, &st.Orders, &st.Trophies, &st.ChampionshipCups, &st.ChampionCups); err != nil {
		return err
	}
	st.BronzeMedals++
	st.PromoteMedals()
	_, err := e.ExecContext(ctx, `
		UPDATE gvg_standings
		SET bronze_medals = ?, silver_medals = ?, gold_medals = ?, orders = ?, trophies = ?,
		    championship_cups = ?, champion_cups = ?, updated_at = NOW()
		WHERE guild_id = ?
	`, st.BronzeMedals, st.SilverMedals, st.GoldMedals, st.Orders, st.Trophies, st.ChampionshipCups, st.ChampionCups, guildID)
	return err
}
