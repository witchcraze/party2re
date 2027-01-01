package database

import (
	"context"
	"database/sql"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/ranking"
)

// GetPlayerList reads every playable character of an account that is not banned, by job changes
// and then level, the order the original page opens with.
func (r *RankingRepository) GetPlayerList(ctx context.Context) ([]ranking.PlayerListEntry, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT c.id, c.name, c.color, c.gender, COALESCE(g.name, ''), c.level, c.job_level,
			c.job_id, c.sp, c.old_job_id, c.old_sp, c.max_hp, c.max_mp, c.attack, c.defense, c.agility,
			c.money, COALESCE(ca.coins, 0), c.small_medals,
			(SELECT GROUP_CONCAT(i.definition_id ORDER BY i.id DESC) FROM inventory_items i WHERE i.character_id = c.id),
			c.monster_kills, COALESCE(c.pvp_wins, 0), c.hero_count, c.mao_count, c.casino_wins, a.last_gameplay_at
		FROM characters c
		JOIN players p ON p.id = c.player_id AND p.banned_at IS NULL AND p.id <> ?
		LEFT JOIN guild_members gm ON c.id = gm.character_id AND gm.is_pending = FALSE
		LEFT JOIN guilds g ON gm.guild_id = g.id
		LEFT JOIN casino_accounts ca ON ca.character_id = c.id
		LEFT JOIN character_activity a ON a.character_id = c.id
		ORDER BY c.job_level DESC, c.level DESC, c.id ASC`, coreplayer.SystemPlayerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []ranking.PlayerListEntry
	for rows.Next() {
		var (
			e     ranking.PlayerListEntry
			held  sql.NullString
			saved sql.NullInt64
		)
		if err := rows.Scan(&e.CharacterID, &e.CharacterName, &e.Color, &e.Gender, &e.GuildName, &e.Level, &e.JobChanges,
			&e.JobID, &e.SP, &e.OldJobID, &e.OldSP, &e.MaxHP, &e.MaxMP, &e.Attack, &e.Defense, &e.Agility,
			&e.Gold, &e.Coins, &e.SmallMedals, &held,
			&e.MonsterKills, &e.PlayerKills, &e.SealCount, &e.ReleaseCount, &e.CasinoWins, &saved); err != nil {
			return nil, err
		}
		e.Icon = corecharacter.JobAppearance(e.JobID, corecharacter.Gender(e.Gender))
		if held.Valid { // the inventory is the three hands
			for id := range strings.SplitSeq(held.String, ",") {
				switch item.LegacyHandKindByID(id) {
				case 1:
					e.WeaponID = id
				case 2:
					e.ArmorID = id
				default:
					e.ItemID = id
				}
			}
		}
		if saved.Valid {
			at := time.Unix(saved.Int64, 0).UTC()
			e.LastSavedAt = &at
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.CharacterID
	}
	worn, err := r.readWornAppearances(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		if icon, ok := worn[entries[i].CharacterID]; ok {
			entries[i].Icon = icon
		}
	}
	return entries, nil
}
