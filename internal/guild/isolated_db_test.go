package guild_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
)

func guildIsolatedDB(t *testing.T) *sql.DB {
	t.Helper()
	return database.CreateTestDatabase(t, []string{"players", "characters", "character_depots", "guilds", "guild_members", "guild_decorations", "character_memories"}...)
}

func TestGuildIsolatedDB_DisbandPreservesSharedGuild(t *testing.T) {
	db := guildIsolatedDB(t)
	shared := database.OpenTestDB(t)
	ctx := context.Background()
	sharedRepo, err := database.NewGuildRepository(shared)
	if err != nil {
		t.Fatal(err)
	}
	sharedGuild, sharedLeader, err := database.CreateTestGuildWithLeader(ctx, shared, "IsolationSentinel_"+id.New()[:8], 10000)
	if err != nil {
		t.Fatal(err)
	}
	registerGuildCharacterCleanup(t, shared, sharedLeader)
	registerTestGuildCleanup(t, sharedRepo, sharedGuild.ID)
	localGuild, _, err := database.CreateTestGuildWithLeader(ctx, db, "IsolatedInactive", 10000)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old := now.Add(-guild.InactivityDisbandDuration - 24*time.Hour)
	if _, err := shared.ExecContext(ctx, "UPDATE guilds SET last_active_at = ? WHERE id = ?", old, sharedGuild.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE guilds SET last_active_at = ? WHERE id = ?", old, localGuild.ID); err != nil {
		t.Fatal(err)
	}
	repo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}
	count, disbanded, err := svc.DisbandInactiveGuilds(ctx, now, 100)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || len(disbanded) != 1 || disbanded[0] != localGuild.ID {
		t.Fatalf("expected only local guild to disband, got count=%d, guilds=%v", count, disbanded)
	}
	var members int
	if err := shared.QueryRowContext(ctx, "SELECT COUNT(*) FROM guilds g JOIN guild_members m ON m.guild_id = g.id WHERE g.id = ?", sharedGuild.ID).Scan(&members); err != nil {
		t.Fatal(err)
	}
	if members != 1 {
		t.Fatalf("shared inactive guild and its member must survive, got %d members", members)
	}
}
