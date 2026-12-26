package database

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/id"
)

func TestAdventureRepositoryStageClearCounts(t *testing.T) {
	db := OpenTestDB(t)
	ctx := context.Background()

	character, err := CreateTestCharacter(ctx, db, "ClearCount")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, character)

	repo, err := NewAdventureRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	// A rolled-back command counts nothing.
	rollback := errors.New("rollback")
	if err := RunInTx(ctx, db, func(ctx context.Context) error {
		return errors.Join(repo.AddStageClear(ctx, character.ID, "stage-01", ""), rollback)
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	for _, clear := range [][2]string{{"stage-26", "winter"}, {"stage-26", "spring"}, {"stage-01", ""}, {"stage-26", "winter"}, {"stage-01", ""}, {"stage-01", ""}} {
		if err := repo.AddStageClear(ctx, character.ID, clear[0], clear[1]); err != nil {
			t.Fatal(err)
		}
	}
	counts, err := repo.GetStageClearCounts(ctx, character.ID)
	if err != nil {
		t.Fatalf("GetStageClearCounts() error = %v", err)
	}
	want := []adventure.StageClearCount{
		{StageID: "stage-01", ClearCount: 3},
		{StageID: "stage-26", SeasonalSubID: 1, Season: "spring", ClearCount: 1},
		{StageID: "stage-26", SeasonalSubID: 4, Season: "winter", ClearCount: 2},
	}
	if !reflect.DeepEqual(counts, want) {
		t.Fatalf("GetStageClearCounts() = %+v, want %+v", counts, want)
	}
}

func TestReduceAdventuresToClearRecordMigration(t *testing.T) {
	db := CreateTestDatabase(t, "schema_migrations", "players", "characters", "character_depots")
	ctx := context.Background()

	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	}()

	apply := func(version string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", "migrations", version+".sql"))
		if err != nil {
			t.Fatal(err)
		}
		for _, stmt := range strings.Split(string(data), ";") {
			if sqlText := strings.TrimSpace(stmt); sqlText != "" {
				if _, err := conn.ExecContext(ctx, sqlText); err != nil {
					t.Fatalf("%s exec %q: %v", version, sqlText, err)
				}
			}
		}
	}

	for _, version := range []string{
		"006_adventures",
		"009_adventure_battle_rewards",
		"037_adventure_chronicle",
		"073_purge_adventure_timer",
		"109_adventure_seasonal_sub_identity",
		"141_adventure_reward_crystals",
	} {
		apply(version)
	}

	char, err := CreateTestCharacter(ctx, db, "Adv175Mig")
	if err != nil {
		t.Fatal(err)
	}

	// Seed pre-175 rows covering legacy outcome-only clears, fallen clears, seasonal clears,
	// non-cleared outcomes, and unresolved rows.
	seedRows := []struct {
		id        string
		stage     string
		outcome   any
		winnerID  any
		isCleared bool
		subID     int
		season    string
		resolved  bool
	}{
		{id: id.New(), stage: "stage-01", outcome: "win", winnerID: char.ID, isCleared: false, resolved: true},
		{id: id.New(), stage: "stage-01", outcome: "defeat", winnerID: nil, isCleared: true, resolved: true},
		{id: id.New(), stage: "stage-26", outcome: "win", winnerID: char.ID, isCleared: true, subID: 1, season: "spring", resolved: true},
		{id: id.New(), stage: "stage-26", outcome: "win", winnerID: char.ID, isCleared: true, subID: 2, season: "summer", resolved: true},
		{id: id.New(), stage: "stage-02", outcome: "defeat", winnerID: nil, isCleared: false, resolved: true},
		{id: id.New(), stage: "stage-02", outcome: "loss", winnerID: nil, isCleared: false, resolved: true},
		{id: id.New(), stage: "stage-02", outcome: "draw", winnerID: nil, isCleared: false, resolved: true},
		{id: id.New(), stage: "stage-02", outcome: "timeout", winnerID: nil, isCleared: false, resolved: true},
		{id: id.New(), stage: "stage-02", outcome: "win", winnerID: "mon-01", isCleared: false, resolved: true},
		{id: id.New(), stage: "stage-03", outcome: "win", winnerID: char.ID, isCleared: true, resolved: false},
		{id: id.New(), stage: "stage-03", outcome: "win", winnerID: char.ID, isCleared: false, resolved: false},
	}
	for _, row := range seedRows {
		if _, err := conn.ExecContext(ctx, `
			INSERT INTO adventures
				(id, character_id, adventure_type, started_at, experience_reward,
				 outcome, winner_id, battle_turns, floors_cleared, is_cleared,
				 seasonal_sub_id, season, party_size,
				 reward_experience, reward_currency, reward_crystals, reward_item_definition_id, reward_item_quantity, resolved)
			VALUES (?, ?, ?, UTC_TIMESTAMP(6), 10, ?, ?, 3, 10, ?, ?, ?, 1, 10, 20, 1, 'item-001', 1, ?)
		`, row.id, char.ID, row.stage, row.outcome, row.winnerID, row.isCleared, row.subID, row.season, row.resolved); err != nil {
			t.Fatalf("seed row %+v: %v", row, err)
		}
	}

	// Apply twice on the same session to verify idempotency.
	apply("175_reduce_adventures_to_clear_record")
	apply("175_reduce_adventures_to_clear_record")

	var droppedCols int
	if err := conn.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = DATABASE()
		  AND table_name = 'adventures'
		  AND column_name IN (
			'started_at', 'experience_reward', 'outcome', 'winner_id', 'loser_id',
			'battle_turns', 'floors_cleared', 'party_size', 'reward_experience',
			'reward_currency', 'reward_crystals', 'reward_item_definition_id', 'reward_item_quantity'
		  )
	`).Scan(&droppedCols); err != nil || droppedCols != 0 {
		t.Fatalf("dropped columns still present = %d, err = %v", droppedCols, err)
	}

	var droppedIndexes int
	if err := conn.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.statistics
		WHERE table_schema = DATABASE()
		  AND table_name = 'adventures'
		  AND index_name IN ('idx_adventures_character_started', 'idx_adventures_character_outcome')
	`).Scan(&droppedIndexes); err != nil || droppedIndexes != 0 {
		t.Fatalf("dropped indexes still present = %d, err = %v", droppedIndexes, err)
	}

	var migCount int
	if err := conn.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM schema_migrations WHERE version = '175_reduce_adventures_to_clear_record'
	`).Scan(&migCount); err != nil || migCount != 1 {
		t.Fatalf("migration record count = %d, err = %v", migCount, err)
	}

	// 194 turns the rows into counts.
	for _, stmt := range []string{
		`CREATE TABLE character_stage_clears (character_id CHAR(32) NOT NULL, stage_id VARCHAR(64) NOT NULL, season VARCHAR(32) NOT NULL DEFAULT '', clear_count INT NOT NULL, PRIMARY KEY (character_id, stage_id, season))`,
		migrationStatement(t, "194_compact_character_records", "INSERT INTO character_stage_clears"),
	} {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := NewAdventureRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetStageClearCounts(ctx, char.ID)
	want := []adventure.StageClearCount{
		{StageID: "stage-01", ClearCount: 2},
		{StageID: "stage-26", SeasonalSubID: 1, Season: "spring", ClearCount: 1},
		{StageID: "stage-26", SeasonalSubID: 2, Season: "summer", ClearCount: 1},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("post-migration clear counts = %+v, %v; want %+v", got, err, want)
	}
}

// migrationStatement returns the migration's only statement starting with prefix.
func migrationStatement(t *testing.T, version, prefix string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "migrations", version+".sql"))
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range strings.Split(string(data), ";") {
		if stmt = strings.TrimSpace(stmt); strings.HasPrefix(stmt, prefix) {
			return stmt
		}
	}
	t.Fatalf("%s has no statement starting with %q", version, prefix)
	return ""
}
