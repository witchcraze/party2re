package database

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/character"
)

// PresenceRepository stores login messages and public presence snapshots.
type PresenceRepository struct {
	db *sql.DB
}

func NewPresenceRepository(db *sql.DB) (*PresenceRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &PresenceRepository{db: db}, nil
}

func (r *PresenceRepository) LockPresenceOwner(ctx context.Context, characterID string) (string, error) {
	var owner string
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx,
		`SELECT player_id FROM characters WHERE id = ? FOR UPDATE`, characterID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", character.ErrNotFound
	}
	return owner, err
}

func (r *PresenceRepository) SetLoginMessage(ctx context.Context, characterID, message string) error {
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx,
		`UPDATE characters SET login_message = ? WHERE id = ?`, message, characterID)
	return err
}

// PublishEntry records game entry as a gameplay save, which owns and locks the
// character's snapshots, and publishes the entry snapshot.
func (r *PresenceRepository) PublishEntry(ctx context.Context, characterID string, at int64) error {
	return RunInTx(ctx, r.db, func(ctx context.Context) error {
		exec := ExecutorFromContext(ctx, r.db)
		if err := saveActivity(ctx, exec, characterID, at); err != nil {
			return err
		}
		return publishPresence(ctx, exec, characterID, character.PresenceEntry, at)
	})
}

// publishPresence replaces the character's snapshot of this kind with its current
// display fields, unless the stored one is newer (another instance's clock). The caller
// holds the character_activity row; the plain SELECT locks nothing it reads.
func publishPresence(ctx context.Context, exec sqlContextExecutor, characterID string, kind character.PresenceKind, at int64) error {
	var s character.PresenceSnapshot
	err := exec.QueryRowContext(ctx, `
		SELECT c.name, c.color, COALESCE(g.id, ''), COALESCE(g.name, ''), COALESCE(p.avatar_url, ''), COALESCE(p.aura_effect, 0), c.login_message
		FROM characters c
		LEFT JOIN guild_members gm ON gm.character_id = c.id AND gm.is_pending = FALSE
		LEFT JOIN guilds g ON g.id = gm.guild_id
		LEFT JOIN character_profiles p ON p.character_id = c.id
		WHERE c.id = ? AND NOT EXISTS (
			SELECT 1 FROM character_presence_snapshots cur
			WHERE cur.character_id = c.id AND cur.kind = ? AND cur.recorded_at > ?)`,
		characterID, string(kind), at).Scan(&s.Name, &s.Color, &s.GuildID, &s.GuildName, &s.IconURL, &s.AuraEffect, &s.LoginMessage)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !character.IsSafePresenceIcon(s.IconURL) {
		s.IconURL = "" // an avatar outside the contract never blocks presence
	}
	_, err = exec.ExecContext(ctx, `
		REPLACE INTO character_presence_snapshots
			(character_id, kind, recorded_at, name, color, guild_id, guild_name, icon_url, aura_effect, login_message)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		characterID, string(kind), at, s.Name, s.Color, s.GuildID, s.GuildName, s.IconURL, s.AuraEffect, s.LoginMessage)
	return err
}

// ObservePresence reads without locks and deletes only what an observation discards for
// good: banned owners' rows and samples hidden by a valid entry. Expired rows can never
// reappear, so they are only filtered.
func (r *PresenceRepository) ObservePresence(ctx context.Context, now, window int64) ([]character.PresenceSnapshot, error) {
	var rows []character.PresenceSnapshot
	err := RunInTx(ctx, r.db, func(ctx context.Context) error {
		exec := ExecutorFromContext(ctx, r.db)
		visible, discarded, err := readPresence(ctx, exec, now, window)
		if err != nil {
			return err
		}
		// Primary key order, as publishers and other observers lock these rows.
		slices.SortFunc(discarded, func(a, b presenceKey) int {
			return cmp.Or(cmp.Compare(a.characterID, b.characterID), cmp.Compare(a.kind, b.kind))
		})
		for _, k := range discarded {
			// recorded_at spares a snapshot republished since the read.
			if _, err := exec.ExecContext(ctx,
				`DELETE FROM character_presence_snapshots WHERE character_id = ? AND kind = ? AND recorded_at = ?`,
				k.characterID, k.kind, k.recordedAt); err != nil {
				return err
			}
		}
		rows = visible
		return nil
	})
	return rows, err
}

type presenceKey struct {
	characterID, kind string
	recordedAt        int64
}

func readPresence(ctx context.Context, exec sqlContextExecutor, now, window int64) (visible []character.PresenceSnapshot, discarded []presenceKey, err error) {
	res, err := exec.QueryContext(ctx, `
		SELECT s.character_id, s.name, s.color, s.guild_id, s.guild_name, s.icon_url, s.aura_effect, s.login_message,
			s.kind, s.recorded_at, p.banned_at IS NOT NULL
		FROM character_presence_snapshots s
		JOIN characters c ON c.id = s.character_id
		JOIN players p ON p.id = c.player_id
		WHERE s.recorded_at BETWEEN ? AND ?
		ORDER BY s.kind = 'entry' DESC,
			IF(s.kind = 'entry', -s.recorded_at, s.recorded_at),
			IF(s.kind = 'entry', s.published_at, NULL) DESC,
			s.published_at`, now-window, now)
	if err != nil {
		return nil, nil, err
	}
	defer res.Close()           //lint:ignore error-swallow read-only cursor close; Err() below reports scan failures
	listed := map[string]bool{} // entries come first, so a listed sample's character has an entry
	for res.Next() {
		var s character.PresenceSnapshot
		var k presenceKey
		var banned bool
		if err := res.Scan(&s.CharacterID, &s.Name, &s.Color, &s.GuildID, &s.GuildName, &s.IconURL, &s.AuraEffect, &s.LoginMessage,
			&k.kind, &k.recordedAt, &banned); err != nil {
			return nil, nil, err
		}
		if banned || listed[s.CharacterID] {
			k.characterID = s.CharacterID
			discarded = append(discarded, k)
			continue
		}
		listed[s.CharacterID] = true
		visible = append(visible, s)
	}
	return visible, discarded, res.Err()
}

func (r *PresenceRepository) GetPresenceState(ctx context.Context, characterID string) (character.PresenceState, error) {
	var state character.PresenceState
	var sampled sql.NullInt64
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT c.login_message, a.presence_sampled_at FROM characters c
		LEFT JOIN character_activity a ON a.character_id = c.id
		WHERE c.id = ?`, characterID).Scan(&state.LoginMessage, &sampled)
	if errors.Is(err, sql.ErrNoRows) {
		return state, character.ErrNotFound
	}
	if sampled.Valid {
		state.SampledAt = time.Unix(sampled.Int64, 0).UTC()
	}
	return state, err
}
