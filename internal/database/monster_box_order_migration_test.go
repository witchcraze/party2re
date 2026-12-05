package database

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/monster"
)

func TestMonsterBoxOrderMigration(t *testing.T) {
	db := CreateTestDatabase(t)
	ctx := t.Context()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	apply := func(name string) {
		t.Helper()
		sqlBytes, err := os.ReadFile(filepath.Join("..", "..", "migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		// Keep session variables (e.g. @box_order) on one connection across statements.
		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := conn.Close(); err != nil {
				t.Errorf("close migration conn: %v", err)
			}
		}()
		for _, statement := range strings.Split(string(sqlBytes), ";") {
			if query := strings.TrimSpace(statement); query != "" {
				if _, err := conn.ExecContext(ctx, query); err != nil {
					t.Fatalf("%s: %v", query, err)
				}
			}
		}
	}

	exec("CREATE TABLE schema_migrations (version VARCHAR(255) PRIMARY KEY)")
	exec("CREATE TABLE characters (id CHAR(32) PRIMARY KEY)")
	apply("045_monster_grandpa_and_pets.sql")

	exec("INSERT INTO characters (id) VALUES ('c1')")
	t1 := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 1, 2, 10, 0, 0, 0, time.UTC)
	u1 := time.Date(2025, 2, 1, 12, 0, 0, 0, time.UTC)
	u2 := time.Date(2025, 2, 2, 12, 0, 0, 0, time.UTC)
	u3 := time.Date(2025, 2, 3, 12, 0, 0, 0, time.UTC)

	// Insert rows out of display order: m-tie-b and m-tie-a share t2; m-old has t1.
	exec(`INSERT INTO character_monsters (id, character_id, monster_id, custom_name, location, created_at, updated_at) VALUES
		('m-tie-b', 'c1', 'slime', 'B', 'box', ?, ?),
		('m-old',   'c1', 'slime', 'O', 'box', ?, ?),
		('m-tie-a', 'c1', 'slime', 'A', 'box', ?, ?)`,
		t2, u1, t1, u2, t2, u3)

	const migration = "162_character_monsters_box_order.sql"
	apply(migration)
	// Re-applying must be idempotent and preserve backfilled/updated order.
	apply(migration)

	repo, err := NewMonsterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	list, err := repo.ListByCharacterIDAndLocation(ctx, "c1", monster.LocationBox)
	if err != nil {
		t.Fatal(err)
	}
	gotIDs := []string{list[0].ID, list[1].ID, list[2].ID}
	wantIDs := []string{"m-old", "m-tie-a", "m-tie-b"}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("migrated initial order = %v, want %v", gotIDs, wantIDs)
	}

	wantTimes := map[string][2]time.Time{
		"m-old":   {t1, u2},
		"m-tie-a": {t2, u3},
		"m-tie-b": {t2, u1},
	}
	for _, m := range list {
		want := wantTimes[m.ID]
		if !m.CreatedAt.Equal(want[0]) || !m.UpdatedAt.Equal(want[1]) {
			t.Fatalf("timestamps changed for %s: got (%v, %v), want (%v, %v)", m.ID, m.CreatedAt, m.UpdatedAt, want[0], want[1])
		}
	}

	// Re-applying after a move must not reset order.
	mOld := list[0]
	mOld.UpdatedAt = time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	if err := repo.SaveAtEnd(ctx, mOld); err != nil {
		t.Fatal(err)
	}
	apply(migration)
	afterMove, err := repo.ListByCharacterIDAndLocation(ctx, "c1", monster.LocationBox)
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{afterMove[0].ID, afterMove[1].ID, afterMove[2].ID}; !slices.Equal(got, []string{"m-tie-a", "m-tie-b", "m-old"}) {
		t.Fatalf("order after move + re-apply = %v, want [m-tie-a m-tie-b m-old]", got)
	}
}
