package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

var ErrPlayerNotFound = coreplayer.ErrPlayerNotFound

// The login name is the character's name; it is empty for a player without a character.
const playerSelectColumns = `id, COALESCE((SELECT c.name FROM characters c WHERE c.player_id = players.id), '') AS username, password_hash, banned_at, created_at, updated_at, last_ip`

func scanPlayer(scanner interface{ Scan(dest ...any) error }) (coreplayer.Player, error) {
	var value coreplayer.Player
	var bannedAt sql.NullTime
	err := scanner.Scan(
		&value.ID,
		&value.Username,
		&value.PasswordHash,
		&bannedAt,
		&value.CreatedAt,
		&value.UpdatedAt,
		&value.LastIP,
	)
	if err != nil {
		return coreplayer.Player{}, err
	}
	if bannedAt.Valid {
		t := bannedAt.Time.UTC()
		value.BannedAt = &t
	}
	return value, nil
}

type PlayerRepository struct{ db *sql.DB }

func NewPlayerRepository(db *sql.DB) (*PlayerRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &PlayerRepository{db: db}, nil
}

func (r *PlayerRepository) Save(ctx context.Context, value coreplayer.Player) error {
	var bannedVal any
	if value.BannedAt != nil {
		bannedVal = value.BannedAt.UTC()
	}
	updatedAt := value.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = value.CreatedAt
	}
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx,
		`INSERT INTO players (id, password_hash, banned_at, created_at, updated_at, last_ip) VALUES (?, ?, ?, ?, ?, ?)`,
		value.ID, value.PasswordHash, bannedVal, value.CreatedAt, updatedAt, value.LastIP)
	return err
}

func (r *PlayerRepository) FindByUsername(ctx context.Context, username string) (coreplayer.Player, error) {
	row := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx,
		fmt.Sprintf(`SELECT %s FROM players WHERE id = (SELECT player_id FROM characters WHERE name = ?)`, playerSelectColumns), username)
	value, err := scanPlayer(row)
	if errors.Is(err, sql.ErrNoRows) {
		return coreplayer.Player{}, ErrPlayerNotFound
	}
	return value, err
}

func (r *PlayerRepository) FindByID(ctx context.Context, id string) (coreplayer.Player, error) {
	row := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx,
		fmt.Sprintf(`SELECT %s FROM players WHERE id = ?`, playerSelectColumns), id)
	value, err := scanPlayer(row)
	if errors.Is(err, sql.ErrNoRows) {
		return coreplayer.Player{}, ErrPlayerNotFound
	}
	return value, err
}

// FindByIDForUpdate locks the player row (Rank 1).
func (r *PlayerRepository) FindByIDForUpdate(ctx context.Context, id string) (coreplayer.Player, error) {
	row := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx,
		fmt.Sprintf(`SELECT %s FROM players WHERE id = ? FOR UPDATE`, playerSelectColumns), id)
	value, err := scanPlayer(row)
	if errors.Is(err, sql.ErrNoRows) {
		return coreplayer.Player{}, ErrPlayerNotFound
	}
	return value, err
}

func (r *PlayerRepository) List(ctx context.Context, sort string) ([]coreplayer.Player, error) {
	var orderBy string
	switch strings.ToLower(strings.TrimSpace(sort)) {
	case "name":
		orderBy = "username ASC"
	case "ldate":
		orderBy = "COALESCE(a.last_gameplay_at, TIMESTAMPDIFF(SECOND, '1970-01-01 00:00:00', p.updated_at)) DESC, p.updated_at DESC, p.created_at DESC"
	case "updated_at":
		orderBy = "p.updated_at DESC, p.created_at DESC"
	case "addr":
		orderBy = "p.last_ip ASC, username ASC"
	default:
		orderBy = "p.last_ip ASC, username ASC" // legacy admin.cgi default is addr
	}

	query := fmt.Sprintf(`
		SELECT p.id, COALESCE(c.name, '') AS username, p.password_hash, p.banned_at, p.created_at, p.updated_at, p.last_ip, a.last_gameplay_at
		FROM players p
		LEFT JOIN characters c ON c.player_id = p.id
		LEFT JOIN character_activity a ON a.character_id = c.id
		WHERE p.id <> ?
		ORDER BY %s`, orderBy)
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, query, coreplayer.SystemPlayerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var players []coreplayer.Player
	for rows.Next() {
		var (
			p        coreplayer.Player
			bannedAt sql.NullTime
			savedAt  sql.NullInt64
		)
		if err := rows.Scan(
			&p.ID,
			&p.Username,
			&p.PasswordHash,
			&bannedAt,
			&p.CreatedAt,
			&p.UpdatedAt,
			&p.LastIP,
			&savedAt,
		); err != nil {
			return nil, err
		}
		if bannedAt.Valid {
			t := bannedAt.Time.UTC()
			p.BannedAt = &t
		}
		if savedAt.Valid {
			t := time.Unix(savedAt.Int64, 0).UTC()
			p.LastSavedAt = &t
		}
		players = append(players, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return players, nil
}

// UpdatePasswordHash replaces the stored bcrypt hash.
func (r *PlayerRepository) UpdatePasswordHash(ctx context.Context, id, hash string) error {
	if coreplayer.IsReservedPlayerID(id) {
		return ErrPlayerNotFound
	}
	res, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx,
		`UPDATE players SET password_hash = ?, updated_at = UTC_TIMESTAMP(6) WHERE id = ? AND id <> ?`,
		hash, id, coreplayer.SystemPlayerID)
	if err != nil {
		return err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrPlayerNotFound
	}
	return nil
}

func (r *PlayerRepository) UpdateBannedAt(ctx context.Context, id string, bannedAt *time.Time) error {
	if coreplayer.IsReservedPlayerID(id) {
		return ErrPlayerNotFound
	}
	var bannedVal any
	if bannedAt != nil {
		bannedVal = bannedAt.UTC()
	}
	res, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx,
		`UPDATE players SET banned_at = ?, updated_at = UTC_TIMESTAMP(6) WHERE id = ? AND id <> ?`,
		bannedVal, id, coreplayer.SystemPlayerID)
	if err != nil {
		return err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrPlayerNotFound
	}
	return nil
}

func (r *PlayerRepository) UpdateLastLogin(ctx context.Context, id string, ip string, at time.Time) error {
	if coreplayer.IsReservedPlayerID(id) {
		return nil
	}
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx,
		`UPDATE players SET last_ip = ?, updated_at = ? WHERE id = ? AND id <> ?`,
		ip, at.UTC(), id, coreplayer.SystemPlayerID)
	return err
}

// Theme is the theme the character's player chose, empty before any choice.
func (r *PlayerRepository) Theme(ctx context.Context, characterID string) (string, error) {
	var theme string
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx,
		`SELECT p.theme FROM players p JOIN characters c ON c.player_id = p.id WHERE c.id = ?`, characterID).Scan(&theme)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrPlayerNotFound
	}
	return theme, err
}

// SetTheme keeps updated_at, which tells the administrator of the last login.
func (r *PlayerRepository) SetTheme(ctx context.Context, characterID, theme string) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx,
		`UPDATE players SET theme = ?, updated_at = updated_at WHERE id = (SELECT player_id FROM characters WHERE id = ?)`, theme, characterID)
	return err
}

func (r *PlayerRepository) Delete(ctx context.Context, id string) error {
	if coreplayer.IsReservedPlayerID(id) {
		return nil
	}
	exec := ExecutorFromContext(ctx, r.db)

	queries := []string{
		`DELETE FROM player_api_tokens WHERE player_id = ? AND player_id <> ?`,
		`DELETE FROM players WHERE id = ? AND id <> ?`,
	}

	for _, q := range queries {
		if _, err := exec.ExecContext(ctx, q, id, coreplayer.SystemPlayerID); err != nil {
			return err
		}
	}

	return nil
}

// CountActive returns the number of active, non-banned playable player accounts,
// excluding the reserved non-playable system principal.
func (r *PlayerRepository) CountActive(ctx context.Context) (int, error) {
	row := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx,
		`SELECT COUNT(*) FROM players WHERE banned_at IS NULL AND id <> ?`, coreplayer.SystemPlayerID)
	var count int
	if err := row.Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// LockRegistrationForUpdate serializes concurrent player registrations to atomically enforce the population limit.
func (r *PlayerRepository) LockRegistrationForUpdate(ctx context.Context) error {
	exec := ExecutorFromContext(ctx, r.db)
	if _, err := exec.ExecContext(ctx,
		`INSERT IGNORE INTO system_maintenance (id, is_enabled, message, estimated_end_time, updated_at)
		VALUES ('global', FALSE, 'System is operating normally.', NULL, UTC_TIMESTAMP())`); err != nil {
		return err
	}
	var id string
	return exec.QueryRowContext(ctx,
		`SELECT id FROM system_maintenance WHERE id = 'global' FOR UPDATE`).Scan(&id)
}
