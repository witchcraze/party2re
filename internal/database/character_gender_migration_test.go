package database

import (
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
	for _, stored := range []string{"m", "unspecified"} {
		t.Run(stored, func(t *testing.T) {
			db := CreateTestDatabase(t)
			ctx := t.Context()
			for _, query := range []string{
				"CREATE TABLE schema_migrations (version VARCHAR(255) PRIMARY KEY)",
				"CREATE TABLE characters (id CHAR(32) PRIMARY KEY, gender VARCHAR(32) NOT NULL DEFAULT 'unspecified')",
				"CREATE TABLE character_memories (id INT PRIMARY KEY, gender VARCHAR(8) NOT NULL)",
				"INSERT INTO characters VALUES ('a', '" + stored + "')",
			} {
				if _, err := db.ExecContext(ctx, query); err != nil {
					t.Fatalf("%s: %v", query, err)
				}
			}
			var migrateErr error
			for _, statement := range strings.Split(string(source), ";") {
				if query := strings.TrimSpace(statement); query != "" && migrateErr == nil {
					_, migrateErr = db.ExecContext(ctx, query)
				}
			}
			var got string
			if err := db.QueryRowContext(ctx, "SELECT gender FROM characters WHERE id = 'a'").Scan(&got); err != nil || got != stored {
				t.Fatalf("stored gender = %q, %v; want %q unchanged", got, err, stored)
			}
			if stored != "m" {
				if migrateErr == nil {
					t.Fatal("migration accepted a noncanonical row")
				}
				return
			}
			if migrateErr != nil {
				t.Fatal(migrateErr)
			}
			for _, query := range []string{
				"INSERT INTO characters VALUES ('b', 'f')",
				"INSERT INTO character_memories VALUES (1, 'm')",
			} {
				if _, err := db.ExecContext(ctx, query); err != nil {
					t.Fatalf("%s: %v", query, err)
				}
			}
			for _, query := range []string{
				"INSERT INTO characters (id) VALUES ('c')",
				"INSERT INTO characters VALUES ('d', 'male')",
				"UPDATE characters SET gender = '2' WHERE id = 'a'",
				"INSERT INTO character_memories VALUES (2, 'unspecified')",
			} {
				if _, err := db.ExecContext(ctx, query); err == nil {
					t.Fatalf("%s: accepted a noncanonical gender", query)
				}
			}
		})
	}
}
