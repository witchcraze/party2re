package database

import (
	"context"
	"database/sql"
	"errors"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// characterColumns lists all standard columns of the characters table in canonical order.
const characterColumns = "id, player_id, name, job_id, gender, max_hp, max_mp, hp, mp, attack, defense, agility, money, level, experience, sp, job_level, old_job_id, old_sp, job_memory_job_id, job_memory_sp, job_memory_old_job_id, job_memory_old_sp, job_memory_kind, covered_job_memory_job_id, covered_job_memory_sp, covered_job_memory_old_job_id, covered_job_memory_old_sp, small_medals, help_count, hero_count, pvp_wins, casino_wins, monster_kills, mao_count, orb, tired, over_level, over_depot, over_monster, over_future, over_flea, over_store, color, deposit, crystal, wea_seal, wea_name, arm_name, pending_wake, god_visit"

// rowScanner abstracts *sql.Row, *sql.Rows, or any scanner implementation.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanCharacterRow scans a single database row into a corecharacter.Character struct.
func scanCharacterRow(scanner rowScanner) (corecharacter.Character, error) {
	var value corecharacter.Character
	var memoryJobID, memoryOldJobID string
	var memorySP, memoryOldSP int
	var memoryKind string
	var covered corecharacter.JobMemory
	err := scanner.Scan(
		&value.ID,
		&value.PlayerID,
		&value.Name,
		&value.JobID,
		&value.Gender,
		&value.Stats.MaxHP,
		&value.Stats.MaxMP,
		&value.Stats.HP,
		&value.Stats.MP,
		&value.Stats.Attack,
		&value.Stats.Defense,
		&value.Stats.Agility,
		&value.Money,
		&value.Level,
		&value.Experience,
		&value.SP,
		&value.JobLevel,
		&value.OldJobID,
		&value.OldSP,
		&memoryJobID,
		&memorySP,
		&memoryOldJobID,
		&memoryOldSP,
		&memoryKind,
		&covered.JobID,
		&covered.SP,
		&covered.OldJobID,
		&covered.OldSP,
		&value.SmallMedals,
		&value.HelpCount,
		&value.HeroCount,
		&value.PvPWins,
		&value.CasinoWins,
		&value.MonsterKills,
		&value.MaoCount,
		&value.Orb,
		&value.Tired,
		&value.OverLevel,
		&value.OverDepot,
		&value.OverMonster,
		&value.OverFuture,
		&value.OverFlea,
		&value.OverStore,
		&value.Color,
		&value.Deposit,
		&value.Crystal,
		&value.WeaponSeal,
		&value.WeaponCustomName,
		&value.ArmorCustomName,
		&value.PendingWake,
		&value.GodVisit,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	if err != nil {
		return corecharacter.Character{}, err
	}
	if value.Color == "" {
		value.Color = corecharacter.DefaultColor
	}
	if memoryJobID != "" {
		kind := corecharacter.JobMemoryKindPersistent
		if memoryKind == string(corecharacter.JobMemoryKindTemporary) {
			kind = corecharacter.JobMemoryKindTemporary
		}
		value.JobMemory = &corecharacter.JobMemory{
			Kind:     kind,
			JobID:    memoryJobID,
			SP:       memorySP,
			OldJobID: memoryOldJobID,
			OldSP:    memoryOldSP,
		}
		if covered.JobID != "" {
			covered.Kind = corecharacter.JobMemoryKindPersistent
			value.JobMemory.Covered = &covered
		}
	}
	return value, nil
}

// storedJobMemory gives the column values for memory; none is stored as an
// empty job ID.
func storedJobMemory(memory *corecharacter.JobMemory) corecharacter.JobMemory {
	var stored corecharacter.JobMemory
	if memory != nil {
		stored = *memory
	}
	if stored.Kind == "" {
		stored.Kind = corecharacter.JobMemoryKindPersistent
	}
	return stored
}

// executeCharacterUpdate runs the standard UPDATE characters query with full state persistence.
func executeCharacterUpdate(ctx context.Context, executor sqlContextExecutor, value corecharacter.Character) (int64, error) {
	memory := storedJobMemory(value.JobMemory)
	covered := storedJobMemory(memory.Covered)
	color := value.Color
	if color == "" {
		color = corecharacter.DefaultColor
	}
	result, err := executor.ExecContext(ctx, `
		UPDATE characters
		SET name = ?, job_id = ?, gender = ?, max_hp = ?, max_mp = ?, hp = ?, mp = ?,
			attack = ?, defense = ?, agility = ?, money = ?, level = ?, experience = ?, sp = ?, job_level = ?, old_job_id = ?, old_sp = ?,
			job_memory_job_id = ?, job_memory_sp = ?, job_memory_old_job_id = ?, job_memory_old_sp = ?, job_memory_kind = ?,
			covered_job_memory_job_id = ?, covered_job_memory_sp = ?, covered_job_memory_old_job_id = ?, covered_job_memory_old_sp = ?, small_medals = ?, help_count = ?, hero_count = ?, pvp_wins = ?, casino_wins = ?, monster_kills = ?, mao_count = ?,
			orb = ?, tired = ?, over_level = ?, over_depot = ?, over_monster = ?, over_future = ?, over_flea = ?, over_store = ?, color = ?,
			deposit = ?, crystal = ?, wea_seal = ?, wea_name = ?, arm_name = ?, pending_wake = ?, god_visit = ?
		WHERE id = ?
	`, value.Name, value.JobID, value.Gender, value.Stats.MaxHP, value.Stats.MaxMP, value.Stats.HP,
		value.Stats.MP, value.Stats.Attack, value.Stats.Defense, value.Stats.Agility, value.Money,
		value.Level, value.Experience, value.SP, value.JobLevel, value.OldJobID, value.OldSP,
		memory.JobID, memory.SP, memory.OldJobID, memory.OldSP, memory.Kind,
		covered.JobID, covered.SP, covered.OldJobID, covered.OldSP, value.SmallMedals, value.HelpCount, value.HeroCount, value.PvPWins, value.CasinoWins, value.MonsterKills, value.MaoCount,
		value.Orb, value.Tired, value.OverLevel, value.OverDepot, value.OverMonster, value.OverFuture, value.OverFlea, value.OverStore, color,
		value.Deposit, value.Crystal, value.WeaponSeal, value.WeaponCustomName, value.ArmorCustomName, value.PendingWake, value.GodVisit, value.ID)
	if err != nil {
		return 0, characterNameError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return affected, nil
}

// updateCharacter updates character fields in the database, returning corecharacter.ErrNotFound if no row matched.
// It succeeds even if MySQL reports 0 affected rows because values were unchanged.
func updateCharacter(ctx context.Context, executor sqlContextExecutor, value corecharacter.Character) error {
	affected, err := executeCharacterUpdate(ctx, executor, value)
	if err != nil {
		return err
	}
	if affected != 0 {
		return nil
	}

	var id string
	if err := executor.QueryRowContext(ctx, "SELECT id FROM characters WHERE id = ?", value.ID).Scan(&id); errors.Is(err, sql.ErrNoRows) {
		return corecharacter.ErrNotFound
	} else if err != nil {
		return err
	}
	return nil
}
