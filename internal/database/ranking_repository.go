package database

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/ranking"
)

// ActiveCostumeReader reads a character's currently worn appearance (costume or wish).
type ActiveCostumeReader interface {
	GetActiveCostume(ctx context.Context, characterID string) (*costume.ActiveCostume, error)
	GetActiveCostumes(ctx context.Context, characterIDs []string) (map[string]*costume.ActiveCostume, error)
}

// costumeReadLimit bounds one costume read, since the player list has no limit.
const costumeReadLimit = 500

type RankingRepository struct {
	db       *sql.DB
	costumes ActiveCostumeReader
}

var _ ranking.Repository = (*RankingRepository)(nil)

// NewRankingRepository takes the reader of the appearance worn on boards, the
// player list, the Hall of Fame and weekly job-change rows.
func NewRankingRepository(db *sql.DB, costumes ActiveCostumeReader) (*RankingRepository, error) {
	if db == nil || costumes == nil {
		return nil, errors.New("ranking repository requires a database and a costume reader")
	}
	return &RankingRepository{db: db, costumes: costumes}, nil
}

func (r *RankingRepository) readWornAppearance(ctx context.Context, characterID string) (string, error) {
	if strings.TrimSpace(characterID) == "" {
		return "", nil
	}
	active, err := r.costumes.GetActiveCostume(ctx, characterID)
	if err != nil || active == nil {
		return "", err
	}
	return strings.TrimSpace(active.Icon), nil
}

// readWornAppearances reads the appearances of a whole list; whoever wears none is not in the map.
func (r *RankingRepository) readWornAppearances(ctx context.Context, characterIDs []string) (map[string]string, error) {
	icons := make(map[string]string)
	for ids := range slices.Chunk(characterIDs, costumeReadLimit) {
		costumes, err := r.costumes.GetActiveCostumes(ctx, ids)
		if err != nil {
			return nil, err
		}
		for id, active := range costumes {
			if icon := strings.TrimSpace(active.Icon); icon != "" {
				icons[id] = icon
			}
		}
	}
	return icons, nil
}

func (r *RankingRepository) resolveAppearance(ctx context.Context, characterID, jobID, gender string) (string, error) {
	worn, err := r.readWornAppearance(ctx, characterID)
	if err != nil {
		return "", err
	}
	if worn != "" {
		return worn, nil
	}
	return corecharacter.JobAppearance(jobID, corecharacter.Gender(gender)), nil
}

func (r *RankingRepository) GetPvPVictoryRanking(ctx context.Context, limit int) ([]ranking.CharacterRankingEntry, error) {
	return r.queryBoard(ctx, limit, "COALESCE(c.pvp_wins, 0)", "")
}

func (r *RankingRepository) GetMonsterKillsRanking(ctx context.Context, limit int) ([]ranking.CharacterRankingEntry, error) {
	return r.queryBoard(ctx, limit, "c.monster_kills", "")
}

func (r *RankingRepository) GetMaoCountRanking(ctx context.Context, limit int) ([]ranking.CharacterRankingEntry, error) {
	return r.queryBoard(ctx, limit, "c.mao_count", "")
}

func (r *RankingRepository) GetHeroCountRanking(ctx context.Context, limit int) ([]ranking.CharacterRankingEntry, error) {
	return r.queryBoard(ctx, limit, "c.hero_count", "")
}

func (r *RankingRepository) GetHelperRanking(ctx context.Context, limit int) ([]ranking.CharacterRankingEntry, error) {
	return r.queryBoard(ctx, limit, "c.help_count", "")
}

func (r *RankingRepository) GetCasinoWinsRanking(ctx context.Context, limit int) ([]ranking.CharacterRankingEntry, error) {
	return r.queryBoard(ctx, limit, "c.casino_wins", "")
}

func (r *RankingRepository) GetAlchemyRanking(ctx context.Context, limit int) ([]ranking.CharacterRankingEntry, error) {
	return r.queryBoard(ctx, limit, "COALESCE(ca.total_crafts, 0)",
		"LEFT JOIN character_alchemy ca ON c.id = ca.character_id")
}

// queryBoard accepts only repository-defined SQL fragments. Like login.cgi's
// write_ranking, it reads each character's display values at publication and leaves
// out removed players: a ban replaces the original's deletion.
func (r *RankingRepository) queryBoard(ctx context.Context, limit int, score, extraJoin string) ([]ranking.CharacterRankingEntry, error) {
	query := `
		SELECT c.id, c.name, COALESCE(g.name, ''), c.color, c.job_id, c.gender, c.login_message, ` + score + ` AS board_score
		FROM characters c
		JOIN players p ON p.id = c.player_id AND p.banned_at IS NULL AND p.id <> ?
		LEFT JOIN guild_members gm ON c.id = gm.character_id AND gm.is_pending = FALSE
		LEFT JOIN guilds g ON gm.guild_id = g.id
		` + extraJoin + `
		ORDER BY board_score DESC, c.level DESC, c.id ASC
		LIMIT ?
	`
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, query, coreplayer.SystemPlayerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []ranking.CharacterRankingEntry
	for rows.Next() {
		var e ranking.CharacterRankingEntry
		var jobID, gender string
		if err := rows.Scan(&e.CharacterID, &e.CharacterName, &e.GuildName, &e.Color, &jobID, &gender, &e.Message, &e.Score); err != nil {
			return nil, err
		}
		e.Icon = corecharacter.JobAppearance(jobID, corecharacter.Gender(gender))
		e.Rank = len(entries) + 1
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

func (r *RankingRepository) GetJobPopularityRanking(ctx context.Context) ([]ranking.JobPopularityEntry, error) {
	query := `
		SELECT job_id, total_points, male_points, female_points
		FROM job_popularity_stats
		ORDER BY total_points DESC, job_id ASC
	`
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []ranking.JobPopularityEntry
	var totalPoints int
	idx := 0
	for rows.Next() {
		var e ranking.JobPopularityEntry
		if err := rows.Scan(&e.JobID, &e.TotalCount, &e.MaleCount, &e.FemaleCount); err != nil {
			return nil, err
		}
		e.Rank = idx + 1
		idx++
		totalPoints += e.TotalCount
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if entries == nil {
		entries = []ranking.JobPopularityEntry{}
	}
	if totalPoints > 0 {
		for i := range entries {
			entries[i].Percentage = float64(entries[i].TotalCount) / float64(totalPoints) * 100.0
		}
	}
	return entries, nil
}

func (r *RankingRepository) RecordJobPopularity(ctx context.Context, jobID string, gender corecharacter.Gender, points int) error {
	if jobID == "" {
		return errors.New("job ID required")
	}
	if points < 0 {
		points = 0
	}

	var malePoints, femalePoints int
	switch gender {
	case corecharacter.GenderMale:
		malePoints = points
	case corecharacter.GenderFemale:
		femalePoints = points
	default:
		return corecharacter.ErrInvalidGender
	}
	query := `
		INSERT INTO job_popularity_stats (job_id, male_points, female_points, total_points)
		VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			male_points = male_points + VALUES(male_points),
			female_points = female_points + VALUES(female_points),
			total_points = total_points + VALUES(total_points)
	`
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, query, jobID, malePoints, femalePoints, points)
	return err
}

func (r *RankingRepository) SaveSnapshot(ctx context.Context, snapshot ranking.RankingSnapshot) error {
	query := `
		INSERT INTO ranking_snapshots (ranking_type, snapshot_data, total_count, calculated_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			snapshot_data = VALUES(snapshot_data),
			total_count = VALUES(total_count),
			calculated_at = VALUES(calculated_at),
			updated_at = VALUES(updated_at)
	`
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, query, string(snapshot.RankingType), snapshot.SnapshotData, snapshot.TotalCount, snapshot.CalculatedAt, snapshot.UpdatedAt)
	return err
}

func (r *RankingRepository) GetSnapshot(ctx context.Context, rankingType ranking.RankingType) (ranking.RankingSnapshot, error) {
	query := `
		SELECT ranking_type, snapshot_data, total_count, calculated_at, updated_at
		FROM ranking_snapshots
		WHERE ranking_type = ?
	`
	var s ranking.RankingSnapshot
	var typeStr string
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, query, string(rankingType)).Scan(&typeStr, &s.SnapshotData, &s.TotalCount, &s.CalculatedAt, &s.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ranking.RankingSnapshot{}, ranking.ErrSnapshotNotFound
	}
	if err != nil {
		return ranking.RankingSnapshot{}, err
	}
	s.RankingType = ranking.RankingType(typeStr)
	return s, nil
}

func (r *RankingRepository) GetAllSnapshots(ctx context.Context) (map[ranking.RankingType]ranking.RankingSnapshot, error) {
	query := `
		SELECT ranking_type, snapshot_data, total_count, calculated_at, updated_at
		FROM ranking_snapshots
	`
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make(map[ranking.RankingType]ranking.RankingSnapshot)
	for rows.Next() {
		var s ranking.RankingSnapshot
		var typeStr string
		if err := rows.Scan(&typeStr, &s.SnapshotData, &s.TotalCount, &s.CalculatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		s.RankingType = ranking.RankingType(typeStr)
		result[s.RankingType] = s
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
