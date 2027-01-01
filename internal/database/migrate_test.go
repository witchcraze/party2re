package database_test

import (
	"database/sql"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/go-sql-driver/mysql"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/migrations"
)

func TestMigrate(t *testing.T) {
	files := func(pairs ...string) fs.FS {
		m := fstest.MapFS{}
		for i := 0; i < len(pairs); i += 2 {
			m[pairs[i]] = &fstest.MapFile{Data: []byte(pairs[i+1])}
		}
		return m
	}
	const first = "CREATE TABLE a (id INT PRIMARY KEY); INSERT INTO a VALUES (1);"
	const second = "ALTER TABLE a ADD b INT NOT NULL DEFAULT 2; UPDATE a SET id = id + 1;"

	type step struct {
		files   fs.FS
		wantErr string
		started []string
	}
	for name, tc := range map[string]struct {
		steps    []step
		recorded string
		id       int
	}{
		"a new database, then nothing to do, then the next version": {
			steps: []step{
				{files: files("001_a.sql", first), started: []string{"001_a"}},
				{files: files("001_a.sql", first)},
				{files: files("001_a.sql", first, "002_b.sql", second), started: []string{"002_b"}},
			},
			recorded: "001_a,002_b", id: 2,
		},
		"a failure in a later statement stops there, and a repaired file continues": {
			steps: []step{
				{files: files("001_a.sql", first, "002_b.sql", "SELECT 1; ALTER TABLE a DROP COLUMN missing;", "003_c.sql", second), started: []string{"001_a", "002_b"}, wantErr: "migration 002_b: "},
				{files: files("001_a.sql", first, "002_b.sql", "SELECT 1;", "003_c.sql", second), started: []string{"002_b", "003_c"}},
			},
			recorded: "001_a,002_b,003_c", id: 2,
		},
		"a database of a newer server is refused unchanged": {
			steps: []step{
				{files: files("001_a.sql", first, "003_c.sql", "SELECT 1;"), started: []string{"001_a", "003_c"}},
				{files: files("001_a.sql", first, "002_b.sql", second), wantErr: "does not know (003_c)"},
			},
			recorded: "001_a,003_c", id: 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			db, cfg := emptyDatabase(t)
			for i, s := range tc.steps {
				var started []string
				err := database.Migrate(t.Context(), cfg, s.files, func(version string) { started = append(started, version) })
				if s.wantErr == "" && err != nil || s.wantErr != "" && (err == nil || !strings.Contains(err.Error(), s.wantErr)) {
					t.Fatalf("step %d: %v, want %q", i, err, s.wantErr)
				}
				if !slices.Equal(started, s.started) {
					t.Fatalf("step %d started %v, want %v", i, started, s.started)
				}
			}
			var recorded string
			var id int
			if err := db.QueryRow("SELECT (SELECT GROUP_CONCAT(version ORDER BY version) FROM schema_migrations), (SELECT id FROM a)").Scan(&recorded, &id); err != nil || recorded != tc.recorded || id != tc.id {
				t.Fatalf("recorded %q, id %d, %v; want %q, %d", recorded, id, err, tc.recorded, tc.id)
			}
		})
	}
}

func TestMigrateNeedsADatabaseName(t *testing.T) {
	err := database.Migrate(t.Context(), database.DefaultConfig("user:pass@tcp(127.0.0.1:1)/"), migrations.Files, nil)
	if err == nil || !strings.Contains(err.Error(), "name no database") {
		t.Fatalf("Migrate without a database name = %v", err)
	}
}

// Servers that start together apply each file once.
func TestMigrateConcurrently(t *testing.T) {
	db, cfg := emptyDatabase(t)
	starts := make([]func() error, 4)
	for i := range starts {
		starts[i] = func() error { return database.Migrate(t.Context(), cfg, migrations.Files, func(string) {}) }
	}
	for _, err := range testutil.RunRace(starts...) {
		if err != nil {
			t.Error(err)
		}
	}
	names, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	var recorded, system int
	if err := db.QueryRow("SELECT (SELECT COUNT(*) FROM schema_migrations), (SELECT COUNT(*) FROM players)").Scan(&recorded, &system); err != nil || recorded != len(names) || system != 1 {
		t.Fatalf("recorded %d of %d, system players %d, %v", recorded, len(names), system, err)
	}
}

func emptyDatabase(t *testing.T) (*sql.DB, database.Config) {
	t.Helper()
	db := database.CreateTestDatabase(t)
	dsn, err := mysql.ParseDSN(os.Getenv("PARTY2_TEST_DB_ADMIN_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT DATABASE()").Scan(&dsn.DBName); err != nil {
		t.Fatal(err)
	}
	return db, database.DefaultConfig(dsn.FormatDSN())
}

// The first contest round and every column's default take their time from the migration's session.
func TestMigrationsRunInUTC(t *testing.T) {
	db, cfg := emptyDatabase(t)
	files := fstest.MapFS{"001_zone.sql": {Data: []byte("CREATE TABLE zone AS SELECT @@session.time_zone AS name")}}
	if err := database.Migrate(t.Context(), cfg, files, func(string) {}); err != nil {
		t.Fatal(err)
	}
	var zone string
	if err := db.QueryRow("SELECT name FROM zone").Scan(&zone); err != nil || zone != "+00:00" {
		t.Fatalf("migration time zone = %q, %v", zone, err)
	}
}
