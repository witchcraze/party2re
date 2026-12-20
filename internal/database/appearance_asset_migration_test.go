package database_test

import (
	"os"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/database"
)

func TestAppearanceAssetIDMigration(t *testing.T) {
	db := database.CreateTestDatabase(t, "schema_migrations", "players", "characters", "character_depots", "depot_items",
		"character_profiles", "home_members", "character_monsters", "challenge_hall_of_fame")
	c, err := database.CreateTestCharacter(t.Context(), db, "AssetMig")
	if err != nil {
		t.Fatal(err)
	}
	for _, seed := range []string{
		`INSERT INTO home_members (id, character_id, is_npc, name, icon, color) VALUES ('m1', '` + c.ID + `', TRUE, 'cat', 'chr/030.gif', ''), ('m2', '` + c.ID + `', TRUE, 'pet', 'mon/030.gif', '')`,
		`INSERT INTO character_monsters (id, character_id, monster_id, custom_name) VALUES ('b1', '` + c.ID + `', 'chr/029.gif', 'a'), ('b2', '` + c.ID + `', 'monster-029', 'b')`,
		`INSERT INTO challenge_hall_of_fame (tier_id, party_name, members_json) VALUES ('t', 'p', '[{"name":"chr/099.gif","icon":"chr/099.gif"},{"name":"b","icon":"x.svg"}]')`,
		`INSERT INTO character_profiles (character_id, avatar_url) VALUES ('` + c.ID + `', 'chr/052.gif')`,
	} {
		if _, err := db.Exec(seed); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile("../../migrations/182_appearance_asset_ids.sql")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // re-running changes nothing
		for stmt := range strings.SplitSeq(string(data), ";\n") {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			if _, err := db.Exec(stmt); err != nil {
				t.Fatal(err)
			}
		}
	}
	for query, want := range map[string]string{
		`SELECT icon FROM home_members WHERE id = 'm1'`:             "chr_030",
		`SELECT icon FROM home_members WHERE id = 'm2'`:             "mon/030.gif",
		`SELECT monster_id FROM character_monsters WHERE id = 'b1'`: "chr_029",
		`SELECT monster_id FROM character_monsters WHERE id = 'b2'`: "monster-029",
		`SELECT members_json FROM challenge_hall_of_fame`:           `[{"name":"chr/099.gif","icon":"chr_099"},{"name":"b","icon":"x.svg"}]`,
		`SELECT avatar_url FROM character_profiles`:                 "",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", query, got, err, want)
		}
	}
}
