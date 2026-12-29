package database

import (
	"context"
	"slices"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/ranking"
)

func TestRankingRepository_PlayerList(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "character_depots", "guilds", "guild_members",
		"casino_accounts", "inventory_items", "character_activity")
	ctx := context.Background()
	repo, err := NewRankingRepository(db, costume.NewMemoryCostumeRepository())
	if err != nil {
		t.Fatal(err)
	}
	chars, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	create := func(name string, jobLevel, level int) corecharacter.Character {
		t.Helper()
		c, err := CreateTestCharacter(ctx, db, name)
		if err != nil {
			t.Fatal(err)
		}
		c.JobLevel, c.Level, c.CasinoWins = jobLevel, level, 5
		if err := chars.Update(ctx, c); err != nil {
			t.Fatal(err)
		}
		return c
	}

	low := create("low", 1, 99)
	older := create("older", 2, 10)
	full := create("full", 2, 20)
	banned := create("banned", 9, 99)
	exec(`UPDATE players SET banned_at = UTC_TIMESTAMP(6) WHERE id = ?`, banned.PlayerID)
	system := create("system", 9, 99) // a row that migration 015 gave to the reserved principal
	exec(`INSERT IGNORE INTO players (id, password_hash, created_at, updated_at) VALUES (?, "", UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))`, coreplayer.SystemPlayerID)
	exec(`UPDATE characters SET player_id = ? WHERE id = ?`, coreplayer.SystemPlayerID, system.ID)

	exec(`UPDATE characters SET color = '#123456', gender = 'f', job_id = 'job-03', sp = 4, old_job_id = 'job-02', old_sp = 6,
		max_hp = 101, max_mp = 102, attack = 103, defense = 104, agility = 105, money = 106, small_medals = 107,
		monster_kills = 108, pvp_wins = 109, hero_count = 110, mao_count = 111, casino_wins = 112 WHERE id = ?`, full.ID)
	exec(`INSERT INTO casino_accounts (character_id, coins) VALUES (?, 113)`, full.ID)
	if _, err := CreateTestInventoryWithItems(ctx, db, full.ID, []coreitem.Instance{
		{ID: "hand-a", DefinitionID: "item-001", Quantity: 1},
		{ID: "hand-b", DefinitionID: "armor-02", Quantity: 1},
		{ID: "hand-c", DefinitionID: "weapon-03", Quantity: 1},
	}); err != nil {
		t.Fatal(err)
	}
	saved := time.Date(2026, 12, 1, 2, 3, 4, 0, time.UTC)
	exec(`REPLACE INTO character_activity (character_id, last_gameplay_at, is_baseline) VALUES (?, ?, FALSE), (?, ?, TRUE)`,
		full.ID, saved.Unix(), low.ID, saved.Unix())

	list, err := repo.GetPlayerList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range list {
		ids = append(ids, e.CharacterID)
	}
	if want := []string{full.ID, older.ID, low.ID}; !slices.Equal(ids, want) {
		t.Fatalf("order %v, want %v", ids, want)
	}
	got := list[0]
	if got.LastSavedAt == nil || !got.LastSavedAt.Equal(saved) || list[2].LastSavedAt != nil {
		t.Fatalf("saved at %v and %v", got.LastSavedAt, list[2].LastSavedAt)
	}
	got.LastSavedAt = nil
	if want := (ranking.PlayerListEntry{
		CharacterID: full.ID, CharacterName: full.Name, Color: "#123456", Icon: "job_3_f", Gender: "f", Level: 20, JobChanges: 2,
		JobID: "job-03", SP: 4, OldJobID: "job-02", OldSP: 6, MaxHP: 101, MaxMP: 102, Attack: 103, Defense: 104, Agility: 105,
		Gold: 106, Coins: 113, SmallMedals: 107, WeaponID: "weapon-03", ArmorID: "armor-02", ItemID: "item-001",
		MonsterKills: 108, PlayerKills: 109, SealCount: 110, ReleaseCount: 111, CasinoWins: 112,
	}); got != want {
		t.Fatalf("row\n%+v, want\n%+v", got, want)
	}

	board, err := repo.GetCasinoWinsRanking(ctx, 10)
	if err != nil || len(board) != 3 || slices.ContainsFunc(board, func(e ranking.CharacterRankingEntry) bool {
		return e.CharacterID == banned.ID || e.CharacterID == system.ID
	}) {
		t.Fatalf("board lists a banned or system character: %+v, %v", board, err)
	}
}
