package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/depot"
)

type CharacterRepository struct {
	db *sql.DB
}

func NewCharacterRepository(db *sql.DB) (*CharacterRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &CharacterRepository{db: db}, nil
}

func (r *CharacterRepository) Save(ctx context.Context, value corecharacter.Character) error {
	memoryJobID, memoryOldJobID := "", ""
	memorySP, memoryOldSP := 0, 0
	memoryKind := string(corecharacter.JobMemoryKindPersistent)
	if value.JobMemory != nil {
		memoryJobID, memorySP = value.JobMemory.JobID, value.JobMemory.SP
		memoryOldJobID, memoryOldSP = value.JobMemory.OldJobID, value.JobMemory.OldSP
		if value.JobMemory.Kind != "" {
			memoryKind = string(value.JobMemory.Kind)
		}
	}
	color := value.Color
	if color == "" {
		color = corecharacter.DefaultColor
	}
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO characters
			(id, player_id, name, job_id, gender, max_hp, max_mp, hp, mp, attack, defense, agility, money, level, experience, sp, job_level, old_job_id, old_sp, job_memory_job_id, job_memory_sp, job_memory_old_job_id, job_memory_old_sp, job_memory_kind, small_medals, help_count, hero_count, pvp_wins, casino_wins, monster_kills, mao_count, orb, tired, over_level, over_depot, over_monster, over_future, over_flea, over_store, color, deposit, crystal, wea_seal, wea_name, arm_name, pending_wake, god_visit)
		VALUES (
			?, ?, ?, ?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?, ?
		)
	`, value.ID, value.PlayerID, value.Name, value.JobID, value.Gender, value.Stats.MaxHP, value.Stats.MaxMP,
		value.Stats.HP, value.Stats.MP, value.Stats.Attack, value.Stats.Defense, value.Stats.Agility,
		value.Money, value.Level, value.Experience, value.SP, value.JobLevel, value.OldJobID, value.OldSP,
		memoryJobID, memorySP, memoryOldJobID, memoryOldSP, memoryKind, value.SmallMedals, value.HelpCount, value.HeroCount, value.PvPWins, value.CasinoWins,
		value.MonsterKills, value.MaoCount,
		value.Orb, value.Tired, value.OverLevel, value.OverDepot, value.OverMonster, value.OverFuture, value.OverFlea, value.OverStore, color,
		value.Deposit, value.Crystal, value.WeaponSeal, value.WeaponCustomName, value.ArmorCustomName, value.PendingWake, value.GodVisit)
	if err != nil {
		return characterNameError(err)
	}

	initCap := depot.CalculateCapacity(value.JobLevel, 0, value.OverDepot)
	_, err = ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT IGNORE INTO character_depots (character_id, ex_depot, capacity)
		VALUES (?, 0, ?)
	`, value.ID, initCap)
	return err
}

func (r *CharacterRepository) FindNamesByIDs(ctx context.Context, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	args := make([]any, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		args = append(args, id)
	}
	if len(args) == 0 {
		return map[string]string{}, nil
	}
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(
		ctx,
		`SELECT id, name FROM characters WHERE id IN (?`+strings.Repeat(",?", len(args)-1)+`)`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := make(map[string]string, len(args))
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		names[id] = name
	}
	return names, rows.Err()
}

func (r *CharacterRepository) FindPresentationsByIDs(ctx context.Context, ids []string) (map[string]character.Presentation, error) {
	if len(ids) == 0 {
		return map[string]character.Presentation{}, nil
	}
	args := make([]any, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		args = append(args, id)
	}
	if len(args) == 0 {
		return map[string]character.Presentation{}, nil
	}
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(
		ctx,
		`SELECT c.id, c.color, COALESCE(p.avatar_url, ''), COALESCE(p.aura_effect, 0)
		FROM characters c
		LEFT JOIN character_profiles p ON p.character_id = c.id
		WHERE c.id IN (?`+strings.Repeat(",?", len(args)-1)+`)`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	presentations := make(map[string]character.Presentation, len(args))
	for rows.Next() {
		var pres character.Presentation
		if err := rows.Scan(&pres.CharacterID, &pres.Color, &pres.AvatarURL, &pres.AuraEffect); err != nil {
			return nil, err
		}
		presentations[pres.CharacterID] = pres
	}
	return presentations, rows.Err()
}

func (r *CharacterRepository) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	return r.findByIDWithQuery(ctx, id, `
		SELECT `+characterColumns+`
		FROM characters
		WHERE id = ?
	`)
}

func (r *CharacterRepository) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return r.findByIDWithQuery(ctx, id, `
		SELECT `+characterColumns+`
		FROM characters
		WHERE id = ? FOR UPDATE
	`)
}

func (r *CharacterRepository) FindByName(ctx context.Context, name string) (corecharacter.Character, error) {
	return scanCharacterRow(ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT `+characterColumns+`
		FROM characters
		WHERE name = ?
	`, name))
}

func (r *CharacterRepository) FindByNameForUpdate(ctx context.Context, name string) (corecharacter.Character, error) {
	return scanCharacterRow(ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT `+characterColumns+`
		FROM characters
		WHERE name = ? FOR UPDATE
	`, name))
}

func (r *CharacterRepository) findByIDWithQuery(ctx context.Context, id string, query string) (corecharacter.Character, error) {
	return scanCharacterRow(ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, query, id))
}

func (r *CharacterRepository) FindByPlayerID(ctx context.Context, playerID string) (corecharacter.Character, error) {
	return scanCharacterRow(ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT `+characterColumns+`
		FROM characters
		WHERE player_id = ?
	`, playerID))
}

func (r *CharacterRepository) Update(ctx context.Context, value corecharacter.Character) error {
	return updateCharacter(ctx, ExecutorFromContext(ctx, r.db), value)
}

func (r *CharacterRepository) GetProfile(ctx context.Context, characterID string) (character.Profile, error) {
	var (
		charID     string
		avatarURL  string
		auraEffect int
		rawBio     sql.NullString
		updatedAt  time.Time
	)
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT character_id, avatar_url, aura_effect, bio_data, updated_at
		FROM character_profiles
		WHERE character_id = ?
	`, characterID).Scan(&charID, &avatarURL, &auraEffect, &rawBio, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return character.Profile{
			CharacterID: characterID,
			BioData:     make(map[string]string),
			UpdatedAt:   time.Now().UTC(),
		}, nil
	}
	if err != nil {
		return character.Profile{}, err
	}

	bio := make(map[string]string)
	if rawBio.Valid && rawBio.String != "" {
		if err := json.Unmarshal([]byte(rawBio.String), &bio); err != nil {
			return character.Profile{}, err
		}
	}

	return character.Profile{
		CharacterID: charID,
		AvatarURL:   avatarURL,
		AuraEffect:  auraEffect,
		BioData:     bio,
		UpdatedAt:   updatedAt,
	}, nil
}

func (r *CharacterRepository) SaveProfile(ctx context.Context, profile character.Profile) error {
	var bioJSON []byte
	var err error
	if len(profile.BioData) > 0 {
		bioJSON, err = json.Marshal(profile.BioData)
		if err != nil {
			return err
		}
	}

	_, err = ExecutorFromContext(ctx, r.db).ExecContext(ctx, `
		INSERT INTO character_profiles (character_id, avatar_url, aura_effect, bio_data, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			avatar_url = VALUES(avatar_url),
			aura_effect = VALUES(aura_effect),
			bio_data = VALUES(bio_data),
			updated_at = VALUES(updated_at)
	`, profile.CharacterID, profile.AvatarURL, profile.AuraEffect, bioJSON, profile.UpdatedAt)
	return err
}

func (r *CharacterRepository) Delete(ctx context.Context, id string) error {
	return r.DeleteIf(ctx, id, nil)
}

// DeleteIf is Delete with an optional confirm run right before the characters row goes.
func (r *CharacterRepository) DeleteIf(ctx context.Context, id string, confirm func(context.Context) error) error {
	standalone := TxFromContext(ctx) == nil
	return RunInTx(ctx, r.db, func(txCtx context.Context) error {
		if standalone {
			if err := r.DeleteSharedRows(txCtx, id); err != nil {
				return err
			}
		}
		return r.deleteLockedCharacter(txCtx, id, confirm)
	})
}

var errDeletionRowsChanged = errors.New("market rows changed during character deletion")

func (r *CharacterRepository) deleteLockedCharacter(ctx context.Context, id string, confirm func(context.Context) error) error {
	if _, err := r.FindByIDForUpdate(ctx, id); err != nil && !errors.Is(err, corecharacter.ErrNotFound) {
		return err
	}
	// Creators hold the seller lock. A nonlocking READ COMMITTED read detects new rows
	// without waiting on a purchase that holds Rank 0 and needs this character.
	var changed bool
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM fleamarket_listings WHERE seller_character_id = ?)
			OR EXISTS(SELECT 1 FROM store_sales WHERE character_id = ?)
	`, id, id).Scan(&changed)
	if err != nil {
		return err
	}
	if changed {
		return errDeletionRowsChanged
	}

	exec := ExecutorFromContext(ctx, r.db)
	queries := []string{
		`DELETE FROM casino_accounts WHERE character_id = ?`,
		`DELETE FROM casino_departure_claims WHERE character_id = ?`,
		`DELETE FROM character_lottery WHERE character_id = ?`,
		`DELETE FROM takarakuji_tickets WHERE character_id = ?`,
		`DELETE FROM character_blessings WHERE character_id = ?`,
		`DELETE FROM blackmarket_character_points WHERE character_id = ?`,
		`DELETE FROM tavern_deliveries WHERE character_id = ?`,
		`DELETE FROM tavern_character_status WHERE character_id = ?`,
		`DELETE FROM altar_ramia_awakenings WHERE character_id = ?`,
		`DELETE FROM rescue_records WHERE character_id = ?`,
		`DELETE FROM contest_votes WHERE voter_character_id = ?`,
		`DELETE FROM contest_entries WHERE character_id = ?`,
		`DELETE FROM character_photos WHERE character_id = ?`,
		`DELETE FROM character_companion_phrases WHERE character_id = ?`,
		`DELETE FROM character_delivery_notices WHERE character_id = ?`,
		`DELETE FROM character_homes WHERE character_id = ?`,
		`DELETE FROM character_monsters WHERE character_id = ?`,
		`DELETE FROM character_monster_book WHERE character_id = ?`,
		`DELETE FROM character_item_collection WHERE character_id = ?`,
		`DELETE FROM character_collection_completions WHERE character_id = ?`,
		`DELETE FROM guild_members WHERE character_id = ?`,
		`DELETE FROM run_enrollments WHERE character_id = ?`,
		`DELETE FROM run_recipients WHERE character_id = ?`,
		`DELETE FROM replay_latest_slots WHERE recipient_id = ?`,
		`DELETE FROM replay_archive_copies WHERE recipient_id = ?`,
		`DELETE FROM adventures WHERE character_id = ?`,
		`DELETE FROM character_custom_skills WHERE character_id = ?`,
		`DELETE FROM equipment_slots WHERE character_id = ?`,
		`DELETE FROM blacksmith_deposits WHERE character_id = ?`,
		`DELETE inventory_items FROM inventory_items FORCE INDEX (idx_inventory_items_character) WHERE character_id = ?`,
		`DELETE gem_box_items FROM gem_box_items FORCE INDEX (idx_gem_box_items_character) WHERE character_id = ?`,
		`DELETE FROM character_gem_boxes WHERE character_id = ?`,
		`DELETE FROM character_pending_remittances WHERE character_id = ?`,
		`DELETE depot_items FROM depot_items FORCE INDEX (idx_depot_items_character) WHERE character_id = ?`,
		`DELETE FROM character_depots WHERE character_id = ?`,
		`DELETE FROM store_interiors WHERE character_id = ?`,
		`DELETE FROM character_stores WHERE character_id = ?`,
		`DELETE FROM character_job_masteries WHERE character_id = ?`,
		`DELETE FROM character_job_history WHERE character_id = ?`,
		`DELETE FROM character_jobs WHERE character_id = ?`,
		`DELETE FROM character_profiles WHERE character_id = ?`,
	}

	for _, q := range queries {
		if _, err := exec.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	if confirm != nil {
		if err := confirm(ctx); err != nil {
			return err
		}
	}
	if _, err := exec.ExecContext(ctx, `DELETE FROM characters WHERE id = ?`, id); err != nil {
		return err
	}
	return hideDeletedCharacterLetters(ctx, exec, id)
}

// hideDeletedCharacterLetters hides the deleted character's copies and purges rows neither
// owner keeps. It runs after the character row is deleted and locked, as CreateLetter locks
// both characters, so no letter arrives unflagged. A letter belongs to two characters, so
// rows are updated in ascending ID order, like evictOverflowLetters. Multi-character
// deletion must first hold the complete letter set through LockDeletionLetters.
func hideDeletedCharacterLetters(ctx context.Context, exec sqlContextExecutor, id string) error {
	ids, err := letterIDs(ctx, exec, `
		SELECT id FROM character_letters WHERE sender_character_id = ?
		UNION SELECT id FROM character_letters WHERE recipient_character_id = ?
	`, id, id)
	if err != nil {
		return err
	}
	slices.Sort(ids)
	for _, letterID := range ids {
		if _, err := exec.ExecContext(ctx, `
			UPDATE character_letters
			SET is_deleted_by_sender = is_deleted_by_sender OR sender_character_id = ?,
				is_deleted_by_recipient = is_deleted_by_recipient OR recipient_character_id = ?
			WHERE id = ?
		`, id, id, letterID); err != nil {
			return err
		}
		if _, err := exec.ExecContext(ctx, `
			DELETE FROM character_letters
			WHERE id = ? AND is_deleted_by_sender AND is_deleted_by_recipient
		`, letterID); err != nil {
			return err
		}
	}
	return nil
}

// DeleteSharedRows removes the character's Rank 0 rows before character deletion locks any
// character: flea market listings and store sales, which purchases lock before the seller,
// and admission rows no other participant still claims. Delete checks for new market rows
// under the seller lock and requests a whole-transaction restart if discovery went stale.
func (r *CharacterRepository) DeleteSharedRows(ctx context.Context, characterID string) error {
	exec := ExecutorFromContext(ctx, r.db)
	for _, q := range []string{
		`DELETE FROM fleamarket_listings WHERE seller_character_id = ?`,
		`DELETE FROM store_sales WHERE character_id = ?`,
	} {
		if _, err := exec.ExecContext(ctx, q, characterID); err != nil {
			return err
		}
	}
	return nil
}
