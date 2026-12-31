package database_test

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
)

func TestGvGMedalMigration(t *testing.T) {
	db := database.CreateTestDatabase(t, "schema_migrations", "players", "characters", "character_depots", "guilds", "guild_members", "guild_decorations")
	ctx := t.Context()
	apply := func(version string) {
		t.Helper()
		migration, err := os.ReadFile("../../migrations/" + version + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := conn.Close(); err != nil {
				t.Error(err)
			}
		}()
		for _, statement := range strings.Split(string(migration), ";") {
			if sql := strings.TrimSpace(statement); sql != "" {
				if _, err := conn.ExecContext(ctx, sql); err != nil {
					t.Fatalf("%s: %v", version, err)
				}
			}
		}
	}
	apply("024_gvg_combat")
	apply("076_gvg_live_battles")
	apply("159_drop_gvg_standings_counters")

	g, _, err := database.CreateTestGuildWithLeader(ctx, db, "Old Medals", 10000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO gvg_standings
		(guild_id, bronze_medals, silver_medals, gold_medals, orders, trophies, championship_cups, champion_cups)
		VALUES (?, 4, 4, 3, 1, 2, 3, 4)`, g.ID); err != nil {
		t.Fatal(err)
	}
	repo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	wish := guild.NewMedalDecoration(guild.GoldMedal, time.Now().Truncate(time.Microsecond))
	if err := repo.AddDecoration(ctx, g.ID, wish); err != nil {
		t.Fatal(err)
	}
	// Migration 199 has dropped the column that 166 filled.
	if _, err := db.ExecContext(ctx, `ALTER TABLE guild_decorations ADD COLUMN icon VARCHAR(255) NOT NULL DEFAULT ''`); err != nil {
		t.Fatal(err)
	}
	apply("166_gvg_medal_decorations")
	apply("166_gvg_medal_decorations") // Retry after the transfer committed.
	apply("167_drop_gvg_standings")

	assertMedals := func(want map[string]int, wantWish bool) {
		t.Helper()
		repo, err := database.NewGuildRepository(db)
		if err != nil {
			t.Fatal(err)
		}
		medals, err := repo.ListDecorations(ctx, g.ID)
		if err != nil {
			t.Fatal(err)
		}
		counts := make(map[string]int)
		foundWish := false
		for _, medal := range medals {
			counts[medal.Kind]++
			if medal.ID == wish.ID {
				foundWish = true
				if medal.Kind != wish.Kind || medal.Icon != wish.Icon || !medal.CreatedAt.Equal(wish.CreatedAt) {
					t.Fatalf("previously stored wish changed: got %+v, want %+v", medal, wish)
				}
			}
		}
		if !reflect.DeepEqual(counts, want) || foundWish != wantWish {
			t.Fatalf("medals=%v want=%v, wish present=%t want=%t", counts, want, foundWish, wantWish)
		}
	}
	assertMedals(map[string]int{"bronze_medal": 4, "silver_medal": 4, "gold_medal": 4, "order": 1, "trophy": 2, "championship_cup": 3, "champion_cup": 4}, true)

	rewards, err := database.NewGvGRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := rewards.AwardGuilds(ctx, nil, g.ID); err != nil {
		t.Fatal(err)
	}
	assertMedals(map[string]int{"order": 2, "trophy": 2, "championship_cup": 3, "champion_cup": 4}, false)
	medals, err := repo.ListDecorations(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	var orderOrdinals []int
	for _, m := range medals {
		if m.Kind == "order" {
			orderOrdinals = append(orderOrdinals, m.Ordinal)
		}
	}
	if !reflect.DeepEqual(orderOrdinals, []int{0, 2}) {
		t.Fatalf("order ordinals after promotion = %v, want [0 2]", orderOrdinals)
	}
}
