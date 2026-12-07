package database_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/database"
)

func TestReplayArchiveMigrationPreservesUnknownRows(t *testing.T) {
	db := database.OpenTestDB(t)
	ctx := context.Background()
	// Connection-local tables shadow shared tables, so migration/pruning tests cannot affect other packages.
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, "CREATE TEMPORARY TABLE schema_migrations (version VARCHAR(255) PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	apply := func(name string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", "migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		script := strings.Replace(string(data), "CREATE TABLE IF NOT EXISTS battle_replays", "CREATE TEMPORARY TABLE battle_replays", 1)
		for _, statement := range strings.Split(script, ";") {
			if strings.TrimSpace(statement) != "" {
				if _, err := db.ExecContext(ctx, statement); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	apply("027_battle_replays.sql")
	if _, err := db.ExecContext(ctx, `INSERT INTO battle_replays
		(id, combat_type, initiator_id, initiator_name, opponent_id, opponent_name, outcome, initial_participants_json, turn_logs_json)
		VALUES ('historical', 'adventure', 'recipient-guess', 'Owner', 'other', 'Opponent', 'win', '[{"id":"recipient-guess","attack":123}]', '[{"turn":1,"message":"preserved"}]')`); err != nil {
		t.Fatal(err)
	}
	apply("102_replay_archive_provenance.sql")
	var provenance, recipient, participants, logs string
	if err := db.QueryRowContext(ctx, `SELECT provenance, archive_recipient_id, initial_participants_json, turn_logs_json FROM battle_replays WHERE id = 'historical'`).
		Scan(&provenance, &recipient, &participants, &logs); err != nil {
		t.Fatal(err)
	}
	if provenance != "" || recipient != "" || !strings.Contains(participants, "123") || !strings.Contains(logs, "preserved") {
		t.Fatalf("migration guessed ownership or changed payload: %q %q %s %s", provenance, recipient, participants, logs)
	}
}
