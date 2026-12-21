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

func TestMonJobAssetIDMigration(t *testing.T) {
	db := database.CreateTestDatabase(t, "schema_migrations", "players", "characters", "character_depots", "depot_items",
		"character_monster_book", "home_members", "legend_records", "weekly_job_changes", "character_monsters", "runs", "challenge_hall_of_fame", "ranking_snapshots")
	c, err := database.CreateTestCharacter(t.Context(), db, "MonJobMig")
	if err != nil {
		t.Fatal(err)
	}
	state := `{"actors": [{"Icon": "mon/710.gif", "species_id": "monster-710"}, {"Name": "job/12_f.gif", "Icon": "job/12_f.gif"}, {"Icon": "chr_099"}], "RequesterIcon": "job/1_m.gif"}`
	for _, seed := range []string{
		`INSERT INTO character_monster_book (character_id, monster_id, monster_name, icon) VALUES ('` + c.ID + `', 'monster-190', 'a', 'mon/190.gif'), ('` + c.ID + `', 'monster-001', 'b', 'x.svg')`,
		`INSERT INTO home_members (id, character_id, is_npc, name, icon, color) VALUES ('m1', '` + c.ID + `', TRUE, 'pet', 'mon/030.gif', ''), ('m2', '` + c.ID + `', FALSE, 'me', 'job/3_m.gif', '')`,
		`INSERT INTO legend_records (category, character_id, character_name, icon) VALUES ('c', '` + c.ID + `', 'n', 'job/12_f.gif')`,
		`INSERT INTO weekly_job_changes (character_id, change_count, icon) VALUES ('` + c.ID + `', 1, 'job/4_m.gif')`,
		`INSERT INTO character_monsters (id, character_id, monster_id, custom_name) VALUES ('b1', '` + c.ID + `', 'mon/042.gif', 'a'), ('b2', '` + c.ID + `', 'chr_029', 'b')`,
		`INSERT INTO runs (run_id, version, admission_json, state_json) VALUES ('mon-job-mig', 1, '{}', '` + state + `')`,
		`INSERT INTO challenge_hall_of_fame (tier_id, party_name, members_json) VALUES ('t', 'p', '[{"name":"job/1_m.gif","icon":"job/1_m.gif"}]')`,
		`INSERT INTO ranking_snapshots (ranking_type, snapshot_data, total_count, calculated_at, updated_at) VALUES ('weekly_job_change', '[{"character_name":"job/2_f.gif","icon":"job/2_f.gif"}]', 1, NOW(), NOW())`,
	} {
		if _, err := db.Exec(seed); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile("../../migrations/184_mon_job_asset_ids.sql")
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
		`SELECT icon FROM character_monster_book WHERE monster_id = 'monster-190'`:             "mon_190",
		`SELECT icon FROM character_monster_book WHERE monster_id = 'monster-001'`:             "x.svg",
		`SELECT icon FROM home_members WHERE id = 'm1'`:                                        "mon_030",
		`SELECT icon FROM home_members WHERE id = 'm2'`:                                        "job_3_m",
		`SELECT icon FROM legend_records`:                                                      "job_12_f",
		`SELECT icon FROM weekly_job_changes`:                                                  "job_4_m",
		`SELECT monster_id FROM character_monsters WHERE id = 'b1'`:                            "monster-042",
		`SELECT monster_id FROM character_monsters WHERE id = 'b2'`:                            "chr_029",
		`SELECT state_json FROM runs WHERE run_id = 'mon-job-mig'`:                             `{"actors": [{"Icon": "mon_710", "species_id": "monster-710"}, {"Name": "job/12_f.gif", "Icon": "job_12_f"}, {"Icon": "chr_099"}], "RequesterIcon": "job_1_m"}`,
		`SELECT members_json FROM challenge_hall_of_fame`:                                      `[{"name":"job/1_m.gif","icon":"job_1_m"}]`,
		`SELECT snapshot_data FROM ranking_snapshots WHERE ranking_type = 'weekly_job_change'`: `[{"character_name":"job/2_f.gif","icon":"job_2_f"}]`,
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", query, got, err, want)
		}
	}
}
