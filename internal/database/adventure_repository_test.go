package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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

	records := []adventure.Adventure{
		{ID: id.New(), CharacterID: character.ID, StageID: "stage-01", IsCleared: true, Resolved: true},
		{ID: id.New(), CharacterID: character.ID, StageID: "stage-01", IsCleared: true, Resolved: true},
		{ID: id.New(), CharacterID: character.ID, StageID: "stage-01", IsCleared: false, Resolved: true},
		{ID: id.New(), CharacterID: character.ID, StageID: "stage-02", IsCleared: false, Resolved: true},
		{ID: id.New(), CharacterID: character.ID, StageID: "stage-03", IsCleared: true, Resolved: false},
	}
	for _, a := range records {
		if err := repo.Save(ctx, a); err != nil {
			t.Fatalf("Save(%s) error = %v", a.ID, err)
		}
	}

	// Upsert an existing record to verify is_cleared updates without duplicating rows.
	records[2].IsCleared = true
	if err := repo.Save(ctx, records[2]); err != nil {
		t.Fatalf("Save(update %s) error = %v", records[2].ID, err)
	}

	counts, err := repo.GetStageClearCounts(ctx, character.ID)
	if err != nil {
		t.Fatalf("GetStageClearCounts() error = %v", err)
	}
	want := []adventure.StageClearCount{
		{StageID: "stage-01", ClearCount: 3},
	}
	if !reflect.DeepEqual(counts, want) {
		t.Fatalf("GetStageClearCounts() = %+v, want %+v", counts, want)
	}
}

func TestAdventureRepository_CoopAndSeasonalClears(t *testing.T) {
	db := OpenTestDB(t)
	ctx := context.Background()

	character, err := CreateTestCharacter(ctx, db, "SeasonClr")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, character)

	repo, err := NewAdventureRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Stage 26 Spring clear (only Season set; normalized to SeasonalSubID=1)
	advSpring := adventure.Adventure{
		ID:          id.New(),
		CharacterID: character.ID,
		StageID:     "stage-26",
		Season:      "spring",
		IsCleared:   true,
		Resolved:    true,
	}
	if err := repo.Save(ctx, advSpring); err != nil {
		t.Fatalf("Save advSpring: %v", err)
	}

	// 2. Stage 26 Summer clear (only SeasonalSubID set; normalized to Season="summer")
	advSummer := adventure.Adventure{
		ID:            id.New(),
		CharacterID:   character.ID,
		StageID:       "stage-26",
		SeasonalSubID: 2,
		IsCleared:     true,
		Resolved:      true,
	}
	if err := repo.Save(ctx, advSummer); err != nil {
		t.Fatalf("Save advSummer: %v", err)
	}

	// 3. Retry saving advSummer (same run ID) - must be idempotent
	if err := repo.Save(ctx, advSummer); err != nil {
		t.Fatalf("Retry Save advSummer: %v", err)
	}

	// 4. Deterministic party run ID deduplicates retries across live crawl / retry.
	hash := sha256.Sum256([]byte(fmt.Sprintf("party:%s:%s", "party-log-db-test", character.ID)))
	partyAdvID := hex.EncodeToString(hash[:16])
	livePartyAdv := adventure.Adventure{
		ID:          partyAdvID,
		CharacterID: character.ID,
		StageID:     "stage-02",
		IsCleared:   true,
		Resolved:    true,
	}
	if err := repo.Save(ctx, livePartyAdv); err != nil {
		t.Fatalf("Save livePartyAdv: %v", err)
	}
	if err := repo.Save(ctx, livePartyAdv); err != nil {
		t.Fatalf("Retry Save livePartyAdv: %v", err)
	}

	counts, err := repo.GetStageClearCounts(ctx, character.ID)
	if err != nil {
		t.Fatalf("GetStageClearCounts: %v", err)
	}
	want := []adventure.StageClearCount{
		{StageID: "stage-02", SeasonalSubID: 0, Season: "", ClearCount: 1},
		{StageID: "stage-26", SeasonalSubID: 1, Season: "spring", ClearCount: 1},
		{StageID: "stage-26", SeasonalSubID: 2, Season: "summer", ClearCount: 1},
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

	repo, err := NewAdventureRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetStageClearCounts(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetStageClearCounts after migration: %v", err)
	}
	want := []adventure.StageClearCount{
		{StageID: "stage-01", ClearCount: 2},
		{StageID: "stage-26", SeasonalSubID: 1, Season: "spring", ClearCount: 1},
		{StageID: "stage-26", SeasonalSubID: 2, Season: "summer", ClearCount: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("post-migration clear counts = %+v, want %+v", got, want)
	}

	if err := repo.Save(ctx, adventure.Adventure{
		ID:          id.New(),
		CharacterID: char.ID,
		StageID:     "stage-01",
		IsCleared:   true,
		Resolved:    true,
	}); err != nil {
		t.Fatalf("Save on migrated schema: %v", err)
	}
	gotAfter, err := repo.GetStageClearCounts(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetStageClearCounts after Save: %v", err)
	}
	want[0].ClearCount = 3
	if !reflect.DeepEqual(gotAfter, want) {
		t.Fatalf("post-save clear counts = %+v, want %+v", gotAfter, want)
	}
}
