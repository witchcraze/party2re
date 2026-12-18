package database

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/guild"
)

type GuildRepository struct {
	db *sql.DB
}

func NewGuildRepository(db *sql.DB) (*GuildRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &GuildRepository{db: db}, nil
}

func (r *GuildRepository) CreateGuild(ctx context.Context, g guild.Guild, creator guild.Member, fee int) (guild.Guild, guild.Member, corecharacter.Character, error) {
	var createdGuild guild.Guild
	var createdMember guild.Member
	var updatedChar corecharacter.Character

	err := RunInTx(ctx, r.db, func(txCtx context.Context) error {
		executor := ExecutorFromContext(txCtx, r.db)

		// 1. Deduct fee from character wallet (if fee > 0)
		if fee > 0 {
			res, err := executor.ExecContext(txCtx, `
				UPDATE characters
				SET money = money - ?
				WHERE id = ? AND money >= ?
			`, fee, creator.CharacterID, fee)
			if err != nil {
				return err
			}
			rows, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if rows == 0 {
				return guild.ErrInsufficientFunds
			}
		} else {
			var charID string
			err := executor.QueryRowContext(txCtx, `SELECT id FROM characters WHERE id = ? FOR UPDATE`, creator.CharacterID).Scan(&charID)
			if errors.Is(err, sql.ErrNoRows) {
				return guild.ErrCharacterNotFound
			}
			if err != nil {
				return err
			}
		}

		// Re-verify creator does not already have an active affiliation
		var activeGuildID string
		err := executor.QueryRowContext(txCtx, `
			SELECT guild_id FROM guild_members
			WHERE character_id = ? AND is_pending = FALSE
		`, creator.CharacterID).Scan(&activeGuildID)
		if err == nil {
			return guild.ErrCharacterAlreadyInGuild
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		// 2. Insert guild record
		now := time.Now().UTC()
		createdAt := g.CreatedAt
		if createdAt.IsZero() {
			createdAt = now
		}
		updatedAt := g.UpdatedAt
		if updatedAt.IsZero() {
			updatedAt = createdAt
		}
		lastActive := g.LastActiveAt
		if lastActive.IsZero() {
			lastActive = createdAt
		}
		guildColor := g.Color
		if guildColor == "" {
			guildColor = guild.DefaultColor
		}
		mark := g.Mark
		if mark == "" {
			mark = guild.DefaultMark
		}
		_, err = executor.ExecContext(txCtx, `
			INSERT INTO guilds (id, name, leader_character_id, points, notice, color, mark, bgimg, last_active_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, g.ID, g.Name, g.LeaderCharacterID, g.Points, g.Notice, guildColor, mark, g.Bgimg, lastActive, createdAt, updatedAt)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "duplicate") || strings.Contains(strings.ToLower(err.Error()), "unique") {
				return guild.ErrGuildNameTaken
			}
			return err
		}

		// 3. Insert creator as leader
		creator.GuildID = g.ID
		if creator.Title == "" {
			creator.Title = guild.DefaultTitleLeader
		}
		if creator.JoinedAt.IsZero() {
			creator.JoinedAt = createdAt
		}
		creator.IsPending = false
		_, err = executor.ExecContext(txCtx, `
			INSERT INTO guild_members (guild_id, character_id, role, title, is_pending, joined_at)
			VALUES (?, ?, ?, ?, ?, ?)
		`, creator.GuildID, creator.CharacterID, string(creator.Role), creator.Title, creator.IsPending, creator.JoinedAt)
		if err != nil {
			return err
		}

		// 4. Fetch updated character
		char, err := scanCharacterRow(executor.QueryRowContext(txCtx, `
			SELECT `+characterColumns+`
			FROM characters
			WHERE id = ?
		`, creator.CharacterID))
		if err != nil {
			return err
		}

		createdGuild = g
		createdGuild.Color = guildColor
		createdGuild.Mark = mark
		createdGuild.CreatedAt = createdAt
		createdGuild.UpdatedAt = updatedAt
		createdGuild.LastActiveAt = lastActive
		createdMember = creator
		updatedChar = char
		return nil
	})
	if err != nil {
		return guild.Guild{}, guild.Member{}, corecharacter.Character{}, err
	}

	return createdGuild, createdMember, updatedChar, nil
}

func (r *GuildRepository) GetGuild(ctx context.Context, guildID string) (guild.Guild, []guild.Member, error) {
	var g guild.Guild
	executor := ExecutorFromContext(ctx, r.db)
	err := executor.QueryRowContext(ctx, `
		SELECT id, name, leader_character_id, points, notice, color, mark, COALESCE(bgimg, ''), last_active_at, created_at, updated_at
		FROM guilds
		WHERE id = ?
	`, guildID).Scan(
		&g.ID, &g.Name, &g.LeaderCharacterID, &g.Points,
		&g.Notice, &g.Color, &g.Mark, &g.Bgimg, &g.LastActiveAt, &g.CreatedAt, &g.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return guild.Guild{}, nil, guild.ErrGuildNotFound
	}
	if err != nil {
		return guild.Guild{}, nil, err
	}

	rows, err := executor.QueryContext(ctx, `
		SELECT gm.guild_id, gm.character_id, c.name, gm.role, gm.title, gm.is_pending, gm.joined_at
		FROM guild_members gm
		JOIN characters c ON c.id = gm.character_id
		WHERE gm.guild_id = ?
		ORDER BY gm.joined_at ASC, gm.character_id ASC
	`, guildID)
	if err != nil {
		return guild.Guild{}, nil, err
	}
	defer rows.Close()

	var members []guild.Member
	for rows.Next() {
		var m guild.Member
		var roleStr string
		if err := rows.Scan(&m.GuildID, &m.CharacterID, &m.CharacterName, &roleStr, &m.Title, &m.IsPending, &m.JoinedAt); err != nil {
			return guild.Guild{}, nil, err
		}
		m.Role = guild.Role(roleStr)
		members = append(members, m)
	}
	if err := rows.Err(); err != nil {
		return guild.Guild{}, nil, err
	}

	return g, members, nil
}

func scanGuilds(rows *sql.Rows) ([]guild.Guild, error) {
	var guilds []guild.Guild
	for rows.Next() {
		var g guild.Guild
		if err := rows.Scan(
			&g.ID, &g.Name, &g.LeaderCharacterID, &g.Points,
			&g.Notice, &g.Color, &g.Mark, &g.Bgimg, &g.LastActiveAt, &g.CreatedAt, &g.UpdatedAt,
		); err != nil {
			return nil, err
		}
		guilds = append(guilds, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return guilds, nil
}

func (r *GuildRepository) ListGuilds(ctx context.Context, offset, limit int) ([]guild.Guild, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT id, name, leader_character_id, points, notice, color, mark, COALESCE(bgimg, ''), last_active_at, created_at, updated_at
		FROM guilds
		ORDER BY points DESC, created_at ASC
		LIMIT ? OFFSET ?
	`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanGuilds(rows)
}

func (r *GuildRepository) ListInactiveGuilds(ctx context.Context, cutoff time.Time, limit int) ([]guild.Guild, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `
		SELECT id, name, leader_character_id, points, notice, color, mark, COALESCE(bgimg, ''), last_active_at, created_at, updated_at
		FROM guilds
		WHERE last_active_at < ?
		ORDER BY last_active_at ASC
		LIMIT ?
	`, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanGuilds(rows)
}

func (r *GuildRepository) TouchActive(ctx context.Context, guildID string) error {
	now := time.Now().UTC()
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		UPDATE guilds
		SET last_active_at = ?
		WHERE id = ?
	`, now, guildID)
	return err
}

func checkGuildLeaderUpdateResult(ctx context.Context, executor sqlContextExecutor, guildID string, rows int64) error {
	if rows > 0 {
		return nil
	}
	var count int
	err := executor.QueryRowContext(ctx, `SELECT COUNT(*) FROM guilds WHERE id = ?`, guildID).Scan(&count)
	if err != nil {
		return err
	}
	if count == 0 {
		return guild.ErrGuildNotFound
	}
	return guild.ErrUnauthorized
}

func (r *GuildRepository) TransferLeadership(ctx context.Context, guildID string, oldLeaderID, newLeaderID string) error {
	if oldLeaderID == newLeaderID {
		return nil
	}
	return RunInTx(ctx, r.db, func(txCtx context.Context) error {
		executor := ExecutorFromContext(txCtx, r.db)
		now := time.Now().UTC()

		// Verify new leader is not already an active member of another guild
		var otherGuildID string
		err := executor.QueryRowContext(txCtx, `
			SELECT guild_id FROM guild_members
			WHERE character_id = ? AND is_pending = FALSE AND guild_id != ?
		`, newLeaderID, guildID).Scan(&otherGuildID)
		if err == nil {
			return guild.ErrCharacterAlreadyInGuild
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		// 1. Guard guilds row against stale current leader (and non-existent guild)
		res, err := executor.ExecContext(txCtx, `
			UPDATE guilds
			SET leader_character_id = ?, last_active_at = ?, updated_at = ?
			WHERE id = ? AND leader_character_id = ?
		`, newLeaderID, now, now, guildID, oldLeaderID)
		if err != nil {
			return err
		}
		rows, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if err := checkGuildLeaderUpdateResult(txCtx, executor, guildID, rows); err != nil {
			return err
		}

		// 2. Demote old leader in guild_members
		res, err = executor.ExecContext(txCtx, `
			UPDATE guild_members
			SET role = ?, title = ?
			WHERE guild_id = ? AND character_id = ?
		`, string(guild.RoleMember), "", guildID, oldLeaderID)
		if err != nil {
			return err
		}
		rows, err = res.RowsAffected()
		if err != nil {
			return err
		}
		if rows == 0 {
			return guild.ErrCharacterNotInGuild
		}

		// 3. Promote new leader in guild_members
		res, err = executor.ExecContext(txCtx, `
			UPDATE guild_members
			SET role = ?, title = ?, is_pending = FALSE
			WHERE guild_id = ? AND character_id = ?
		`, string(guild.RoleLeader), guild.DefaultTitleLeader, guildID, newLeaderID)
		if err != nil {
			return err
		}
		rows, err = res.RowsAffected()
		if err != nil {
			return err
		}
		if rows == 0 {
			return guild.ErrTargetNotMember
		}

		return nil
	})
}

// LockCharacterForUpdate acquires a pessimistic Rank 2 lock on the character row (SELECT ... FOR UPDATE).
// Used before guild mutation locks to maintain the deterministic Rank 2 -> Rank 7 lock hierarchy.
func (r *GuildRepository) LockCharacterForUpdate(ctx context.Context, characterID string) error {
	var id string
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT id
		FROM characters
		WHERE id = ?
		FOR UPDATE
	`, characterID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return guild.ErrCharacterNotFound
	}
	return err
}

func (r *GuildRepository) UpdateMark(ctx context.Context, guildID string, mark string, fee int, leaderID string) (corecharacter.Character, error) {
	var updatedChar corecharacter.Character

	err := RunInTx(ctx, r.db, func(txCtx context.Context) error {
		executor := ExecutorFromContext(txCtx, r.db)

		// 1. Deduct fee from character wallet (Rank 2)
		if fee > 0 {
			res, err := executor.ExecContext(txCtx, `
				UPDATE characters
				SET money = money - ?
				WHERE id = ? AND money >= ?
			`, fee, leaderID, fee)
			if err != nil {
				return err
			}
			rows, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if rows == 0 {
				return guild.ErrInsufficientFunds
			}
		}

		// 2. Update guild mark (Rank 7) guarded by current leader
		now := time.Now().UTC()
		res, err := executor.ExecContext(txCtx, `
			UPDATE guilds
			SET mark = ?, last_active_at = ?, updated_at = ?
			WHERE id = ? AND leader_character_id = ?
		`, mark, now, now, guildID, leaderID)
		if err != nil {
			return err
		}
		rows, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if err := checkGuildLeaderUpdateResult(txCtx, executor, guildID, rows); err != nil {
			return err
		}

		// 3. Scan updated character
		char, err := scanCharacterRow(executor.QueryRowContext(txCtx, `
			SELECT `+characterColumns+`
			FROM characters
			WHERE id = ?
		`, leaderID))
		if err != nil {
			return err
		}
		updatedChar = char
		return nil
	})
	if err != nil {
		return corecharacter.Character{}, err
	}
	return updatedChar, nil
}

func (r *GuildRepository) UpdateBgimg(ctx context.Context, guildID string, bgimg string) error {
	now := time.Now().UTC()
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		UPDATE guilds
		SET bgimg = ?, last_active_at = ?, updated_at = ?
		WHERE id = ?
	`, bgimg, now, now, guildID)
	return err
}

func (r *GuildRepository) UpdateWallpaper(ctx context.Context, guildID string, wallpaper string, fee int, leaderID string) (corecharacter.Character, error) {
	var updatedChar corecharacter.Character

	err := RunInTx(ctx, r.db, func(txCtx context.Context) error {
		executor := ExecutorFromContext(txCtx, r.db)

		// 1. Deduct fee from character wallet (Rank 2)
		if fee > 0 {
			res, err := executor.ExecContext(txCtx, `
				UPDATE characters
				SET money = money - ?
				WHERE id = ? AND money >= ?
			`, fee, leaderID, fee)
			if err != nil {
				return err
			}
			rows, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if rows == 0 {
				return guild.ErrInsufficientFunds
			}
		}

		// 2. Update guild wallpaper (Rank 7) guarded by current leader
		now := time.Now().UTC()
		res, err := executor.ExecContext(txCtx, `
			UPDATE guilds
			SET bgimg = ?, last_active_at = ?, updated_at = ?
			WHERE id = ? AND leader_character_id = ?
		`, wallpaper, now, now, guildID, leaderID)
		if err != nil {
			return err
		}
		rows, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if err := checkGuildLeaderUpdateResult(txCtx, executor, guildID, rows); err != nil {
			return err
		}

		// 3. Scan updated character
		char, err := scanCharacterRow(executor.QueryRowContext(txCtx, `
			SELECT `+characterColumns+`
			FROM characters
			WHERE id = ?
		`, leaderID))
		if err != nil {
			return err
		}
		updatedChar = char
		return nil
	})
	if err != nil {
		return corecharacter.Character{}, err
	}
	return updatedChar, nil
}
