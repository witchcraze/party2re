package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCharacterGenderMigration(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "migrations", "185_character_gender_check.sql"))
	if err != nil {
		t.Fatal(err)
	}
	setup := func(t *testing.T, character, memory string) *sql.DB {
		t.Helper()
		db := CreateTestDatabase(t)
		for _, query := range []string{
			"CREATE TABLE schema_migrations (version VARCHAR(255) PRIMARY KEY)",
			"CREATE TABLE characters (id CHAR(32) PRIMARY KEY, gender VARCHAR(32) NOT NULL DEFAULT 'unspecified')",
			"CREATE TABLE character_memories (id INT PRIMARY KEY, gender VARCHAR(8) NOT NULL)",
			"INSERT INTO characters VALUES ('a', '" + character + "')",
			"INSERT INTO character_memories VALUES (1, '" + memory + "')",
		} {
			if _, err := db.ExecContext(t.Context(), query); err != nil {
				t.Fatalf("%s: %v", query, err)
			}
		}
		return db
	}
	migrate := func(t *testing.T, db *sql.DB) error {
		t.Helper()
		for _, statement := range strings.Split(string(source), ";") {
			if query := strings.TrimSpace(statement); query != "" {
				if _, err := db.ExecContext(t.Context(), query); err != nil {
					return err
				}
			}
		}
		return nil
	}

	for _, stored := range []string{"unspecified", "M", "m "} {
		t.Run("stops on character "+stored, func(t *testing.T) {
			db := setup(t, stored, "m")
			if err := migrate(t, db); err == nil || !strings.Contains(err.Error(), "chk_characters_gender") {
				t.Fatalf("migration error = %v, want chk_characters_gender", err)
			}
			var got string
			if err := db.QueryRowContext(t.Context(), "SELECT gender FROM characters").Scan(&got); err != nil || got != stored {
				t.Fatalf("stored gender = %q, %v; want %q unchanged", got, err, stored)
			}
		})
	}

	t.Run("resumes after memory repair", func(t *testing.T) {
		db := setup(t, "m", "F")
		if err := migrate(t, db); err == nil || !strings.Contains(err.Error(), "chk_character_memories_gender") {
			t.Fatalf("migration error = %v, want chk_character_memories_gender", err)
		}
		if _, err := db.ExecContext(t.Context(), "UPDATE character_memories SET gender = 'f'"); err != nil {
			t.Fatal(err)
		}
		if err := migrate(t, db); err != nil {
			t.Fatalf("rerun after repair: %v", err)
		}
		for _, query := range []string{
			"INSERT INTO characters VALUES ('b', 'f')",
			"INSERT INTO character_memories VALUES (2, 'm')",
		} {
			if _, err := db.ExecContext(t.Context(), query); err != nil {
				t.Fatalf("%s: %v", query, err)
			}
		}
		for _, query := range []string{
			"INSERT INTO characters (id) VALUES ('c')",
			"INSERT INTO characters VALUES ('d', 'male')",
			"INSERT INTO characters VALUES ('e', 'M')",
			"INSERT INTO characters VALUES ('g', 'f ')",
			"UPDATE characters SET gender = '2' WHERE id = 'a'",
			"INSERT INTO character_memories VALUES (3, 'F')",
			"INSERT INTO character_memories VALUES (4, 'unspecified')",
		} {
			if _, err := db.ExecContext(t.Context(), query); err == nil {
				t.Fatalf("%s: accepted a noncanonical gender", query)
			}
		}
	})
}
