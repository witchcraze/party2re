package database_test

import (
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
)

func TestGvGRepository(t *testing.T) {
	db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "guilds", "guild_members", "guild_decorations")
	ctx := t.Context()
	guildRepo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	gvgRepo, err := database.NewGvGRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	makeGuild := func(prefix string) string {
		t.Helper()
		g, _, err := database.CreateTestGuildWithLeader(ctx, db, prefix+id.New()[:8], 10000)
		if err != nil {
			t.Fatal(err)
		}
		return g.ID
	}
	a, b := makeGuild("GvG A "), makeGuild("GvG B ")
	for range 4 {
		if err := guildRepo.AddDecoration(ctx, a, guild.NewMedalDecoration("bronze_medal", time.Now())); err != nil {
			t.Fatal(err)
		}
	}
	assertRewards := func(guildID string, points int64, kind string, count int) {
		t.Helper()
		g, _, err := guildRepo.GetGuild(ctx, guildID)
		if err != nil || g.Points != points {
			t.Fatalf("guild %s: points=%d want=%d err=%v", guildID, g.Points, points, err)
		}
		medals, err := guildRepo.ListDecorations(ctx, guildID)
		if err != nil || len(medals) != count {
			t.Fatalf("guild %s: medals=%+v want %d %s, err=%v", guildID, medals, count, kind, err)
		}
		for _, medal := range medals {
			if medal.Kind != kind {
				t.Fatalf("medal=%+v want %s", medal, kind)
			}
		}
	}
	if err := gvgRepo.AwardGuilds(ctx, map[string]int{a: gvg.RoundWinGP}, ""); err != nil {
		t.Fatal(err)
	}
	assertRewards(a, 3, "bronze_medal", 4)

	// The deciding round skips a guild that no longer exists.
	if err := gvgRepo.AwardGuilds(ctx, map[string]int{a: 3 + 4, b: 4, id.New(): 4}, a); err != nil {
		t.Fatal(err)
	}
	assertRewards(a, 10, "silver_medal", 1)
	if medals, err := guildRepo.ListDecorations(ctx, a); err != nil || medals[0].Ordinal != 1 {
		t.Fatalf("promoted silver ordinal: %+v, %v", medals, err)
	}
	assertRewards(b, 4, "", 0)

	// Two consecutive victories record award-time ordinals 1 and 2 on bronze medals.
	if err := gvgRepo.AwardGuilds(ctx, nil, b); err != nil {
		t.Fatal(err)
	}
	if err := gvgRepo.AwardGuilds(ctx, nil, b); err != nil {
		t.Fatal(err)
	}
	medals, err := guildRepo.ListDecorations(ctx, b)
	if err != nil || len(medals) != 2 || medals[0].Kind != "bronze_medal" || medals[0].Ordinal != 1 || medals[1].Kind != "bronze_medal" || medals[1].Ordinal != 2 {
		t.Fatalf("consecutive bronze ordinals: %+v, %v", medals, err)
	}

	// Promoting into a tier containing a Heaven wish medal and a historical row
	// (no ordinal) counts both in the new medal's ordinal while leaving them plain.
	c := makeGuild("GvG C ")
	for range 4 {
		if err := guildRepo.AddDecoration(ctx, c, guild.NewMedalDecoration("bronze_medal", time.Now())); err != nil {
			t.Fatal(err)
		}
		if err := guildRepo.AddDecoration(ctx, c, guild.NewMedalDecoration("silver_medal", time.Now())); err != nil {
			t.Fatal(err)
		}
	}
	if err := guildRepo.AddDecoration(ctx, c, guild.NewMedalDecoration(guild.GoldMedal, time.Now())); err != nil {
		t.Fatal(err)
	}
	if err := guildRepo.AddDecoration(ctx, c, guild.NewMedalDecoration(guild.GoldMedal, time.Now())); err != nil {
		t.Fatal(err)
	}
	if err := gvgRepo.AwardGuilds(ctx, nil, c); err != nil {
		t.Fatal(err)
	}
	promoted, err := guildRepo.ListDecorations(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]int, 0, len(promoted))
	for _, m := range promoted {
		if m.Kind != guild.GoldMedal {
			t.Fatalf("unexpected medal after promotion: %+v", promoted)
		}
		got = append(got, m.Ordinal)
	}
	if !slices.Equal(got, []int{0, 0, 3}) {
		t.Fatalf("gold ordinals = %v, want [0 0 3]", got)
	}
}
