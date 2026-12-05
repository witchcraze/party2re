package database_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
)

func TestGvGRepository(t *testing.T) {
	db := database.OpenTestDB(t)

	ctx := context.Background()
	guildRepo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	gvgRepo, err := database.NewGvGRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()

	// 1. Create Guild A
	charA, err := database.CreateTestCharacter(ctx, db, "GvG Leader A")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = ? WHERE id = ?", 10000, charA.ID); err != nil {
		t.Fatal(err)
	}
	guildA_ID := fmt.Sprintf("ga_%016x", time.Now().UnixNano())
	guildA_Name := fmt.Sprintf("GuildA_%d", time.Now().UnixNano()%1000000)
	gA := guild.Guild{
		ID:                guildA_ID,
		Name:              guildA_Name,
		LeaderCharacterID: charA.ID,
		Points:            0,
		Color:             "#FF3333",
		Notice:            "Guild A",
		CreatedAt:         now,
		UpdatedAt:         now,
		LastActiveAt:      now,
	}
	memA := guild.Member{
		GuildID:     guildA_ID,
		CharacterID: charA.ID,
		Role:        guild.RoleLeader,
		JoinedAt:    now,
	}
	if _, _, _, err := guildRepo.CreateGuild(ctx, gA, memA, 5000); err != nil {
		t.Fatalf("create guild A: %v", err)
	}

	// 2. Create Guild B
	charB, err := database.CreateTestCharacter(ctx, db, "GvG Leader B")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = ? WHERE id = ?", 10000, charB.ID); err != nil {
		t.Fatal(err)
	}
	guildB_ID := fmt.Sprintf("gb_%016x", time.Now().UnixNano())
	guildB_Name := fmt.Sprintf("GuildB_%d", time.Now().UnixNano()%1000000)
	gB := guild.Guild{
		ID:                guildB_ID,
		Name:              guildB_Name,
		LeaderCharacterID: charB.ID,
		Points:            0,
		Color:             "#6666FF",
		Notice:            "Guild B",
		CreatedAt:         now,
		UpdatedAt:         now,
		LastActiveAt:      now,
	}
	memB := guild.Member{
		GuildID:     guildB_ID,
		CharacterID: charB.ID,
		Role:        guild.RoleLeader,
		JoinedAt:    now,
	}
	if _, _, _, err := guildRepo.CreateGuild(ctx, gB, memB, 5000); err != nil {
		t.Fatalf("create guild B: %v", err)
	}

	assertRewards := func(guildID string, points int64, bronze, silver int) {
		t.Helper()
		g, _, err := guildRepo.GetGuild(ctx, guildID)
		if err != nil || g.Points != points {
			t.Fatalf("guild %s: points=%d want=%d err=%v", guildID, g.Points, points, err)
		}
		st, err := gvgRepo.GetOrCreateStanding(ctx, guildID)
		if err != nil || st.BronzeMedals != bronze || st.SilverMedals != silver {
			t.Fatalf("guild %s: standing=%+v want bronze=%d silver=%d err=%v", guildID, st, bronze, silver, err)
		}
	}
	assertRewards(guildA_ID, 0, 0, 0)
	if _, err := db.ExecContext(ctx, "UPDATE gvg_standings SET bronze_medals = 4 WHERE guild_id = ?", guildA_ID); err != nil {
		t.Fatal(err)
	}

	// A round win pays 3 GP and no medal.
	if err := gvgRepo.AwardGuilds(ctx, map[string]int{guildA_ID: gvg.RoundWinGP}, ""); err != nil {
		t.Fatalf("award round win: %v", err)
	}
	assertRewards(guildA_ID, 3, 4, 0)

	// The deciding round pays the pool and 4 GP per side; the fifth bronze promotes to silver.
	// A guild that no longer exists is skipped.
	if err := gvgRepo.AwardGuilds(ctx, map[string]int{guildA_ID: 3 + 4, guildB_ID: 4, id.New(): 4}, guildA_ID); err != nil {
		t.Fatalf("award match: %v", err)
	}
	assertRewards(guildA_ID, 10, 0, 1)
	assertRewards(guildB_ID, 4, 0, 0)
}
