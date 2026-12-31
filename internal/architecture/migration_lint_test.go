package architecture_test

import (
	"fmt"
	"io/fs"
	"regexp"
	"testing"

	"github.com/witchcraze/party2re/migrations"
)

// The server applies the files in the order of their names, so two branches must not take one number.
func TestMigrationsAreNumberedInOrder(t *testing.T) {
	files, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	form := regexp.MustCompile(`^\d{3}_[a-z0-9_]+\.sql$`)
	for i, file := range files {
		if want := fmt.Sprintf("%03d_", i+1); !form.MatchString(file) || file[:4] != want {
			t.Errorf("%s must be named %s<change>.sql (05-database-and-caching.md §2)", file, want)
		}
	}
}
