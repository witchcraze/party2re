package architecture_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Compose applies migrations/ on first start, then migrate.sh replays every file that did not record itself.
func TestMigrationsRecordThemselves(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "migrations", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		version := strings.TrimSuffix(filepath.Base(file), ".sql")
		want := fmt.Sprintf("INSERT IGNORE INTO schema_migrations (version) VALUES ('%s')", version)
		if !strings.Contains(string(data), want) {
			t.Errorf("%s must contain %q (05-database-and-caching.md §2)", filepath.Base(file), want)
		}
	}
}
