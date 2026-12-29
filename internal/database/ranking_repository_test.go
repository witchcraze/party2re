package database

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/ranking"
)

func TestRankingRepository_Integration(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "character_depots", "job_popularity_stats", "ranking_snapshots", "guilds", "guild_members")

	rankingRepo, err := NewRankingRepository(db, costume.NewMemoryCostumeRepository())
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	playerRepo, err := NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	now := time.Now().UTC()
	prefix := fmt.Sprintf("rank_%d_", time.Now().UnixNano())

	// 1. Create players
	p1, err := coreplayer.New(prefix+"p1", "password123", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := playerRepo.Save(ctx, p1); err != nil {
		t.Fatal(err)
	}

	p2, err := coreplayer.New(prefix+"p2", "password123", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := playerRepo.Save(ctx, p2); err != nil {
		t.Fatal(err)
	}

	// 2. Create characters with funds and deposits
	c1Name := fmt.Sprintf("r1_%05d", time.Now().UnixNano()%100000)
	c1, err := corecharacter.NewWithOptions(c1Name, "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	c1.PlayerID = p1.ID
	c1.Level = 80
	c1.Experience = 64000
	c1.Money = 50000
	c1.Deposit = 500000
	c1.SP = 3
	c1.SmallMedals = 15
	c1.HelpCount = 10
	if err := charRepo.Save(ctx, c1); err != nil {
		t.Fatal(err)
	}

	c2Name := fmt.Sprintf("r2_%05d", time.Now().UnixNano()%100000)
	c2, err := corecharacter.NewWithOptions(c2Name, "job-02", "f", nil)
	if err != nil {
		t.Fatal(err)
	}
	c2.PlayerID = p2.ID
	c2.Level = 90
	c2.Experience = 81000
	c2.Money = 300000
	c2.Deposit = 200000
	c2.SP = 1
	c2.SmallMedals = 50
	c2.HelpCount = 2
	if err := charRepo.Save(ctx, c2); err != nil {
		t.Fatal(err)
	}

	// 3. PvP Wins & Authentic Combat Counters
	_, err = db.ExecContext(ctx, `
		UPDATE characters SET pvp_wins = 25, monster_kills = 88, mao_count = 5, hero_count = 14 WHERE id = ?
	`, c1.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `
		UPDATE characters SET pvp_wins = 5, monster_kills = 30, mao_count = 1, hero_count = 2 WHERE id = ?
	`, c2.ID)
	if err != nil {
		t.Fatal(err)
	}

	// c1 is in a guild and has a comment; c2 only applied to the guild, so it has none (guild.cgi sets $m{guild} on approval).
	guildName := prefix + "g"
	if _, err := db.ExecContext(ctx, `UPDATE characters SET color = '#123456', login_message = 'yo' WHERE id = ?`, c1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO guilds (id, name, leader_character_id, notice) VALUES (?, ?, ?, '')`, prefix+"gid", guildName, c1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO guild_members (guild_id, character_id, role, is_pending) VALUES (?, ?, 'leader', FALSE), (?, ?, 'member', TRUE)`,
		prefix+"gid", c1.ID, prefix+"gid", c2.ID); err != nil {
		t.Fatal(err)
	}
	want := [2]ranking.CharacterRankingEntry{
		{CharacterID: c1.ID, CharacterName: c1.Name, GuildName: guildName, Color: "#123456", Icon: "job_1_m", Message: "yo"},
		{CharacterID: c2.ID, CharacterName: c2.Name, Color: c2.Color, Icon: "job_2_f"},
	}

	for _, tc := range []struct {
		name   string
		query  func(context.Context, int) ([]ranking.CharacterRankingEntry, error)
		scores [2]int64
	}{
		{"pvp", rankingRepo.GetPvPVictoryRanking, [2]int64{25, 5}},
		{"monster kills", rankingRepo.GetMonsterKillsRanking, [2]int64{88, 30}},
		{"mao", rankingRepo.GetMaoCountRanking, [2]int64{5, 1}},
		{"hero", rankingRepo.GetHeroCountRanking, [2]int64{14, 2}},
		{"helper", rankingRepo.GetHelperRanking, [2]int64{10, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries, err := tc.query(ctx, 2)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 2 {
				t.Fatalf("got %d entries, want 2", len(entries))
			}
			for i, w := range want {
				w.Rank, w.Score = i+1, tc.scores[i]
				if entries[i] != w {
					t.Errorf("entry %d = %+v, want %+v", i, entries[i], w)
				}
			}
		})
	}

	// === Test Job Popularity Ranking ===
	popJobA := fmt.Sprintf("%s_job_a", prefix)
	popJobB := fmt.Sprintf("%s_job_b", prefix)
	for _, gender := range []corecharacter.Gender{"unknown", "male", ""} {
		if err := rankingRepo.RecordJobPopularity(ctx, popJobA, gender, 10); !errors.Is(err, corecharacter.ErrInvalidGender) {
			t.Fatalf("RecordJobPopularity(%q) = %v, want invalid gender", gender, err)
		}
	}
	if err := rankingRepo.RecordJobPopularity(ctx, popJobA, "m", 10); err != nil {
		t.Fatalf("RecordJobPopularity male failed: %v", err)
	}
	if err := rankingRepo.RecordJobPopularity(ctx, popJobA, "f", 10); err != nil {
		t.Fatalf("RecordJobPopularity female failed: %v", err)
	}
	if err := rankingRepo.RecordJobPopularity(ctx, popJobB, "f", 30); err != nil {
		t.Fatalf("RecordJobPopularity popJobB failed: %v", err)
	}

	popRankings, err := rankingRepo.GetJobPopularityRanking(ctx)
	if err != nil {
		t.Fatalf("GetJobPopularityRanking failed: %v", err)
	}
	if len(popRankings) < 2 {
		t.Fatalf("expected at least 2 job popularity entries, got %d", len(popRankings))
	}
	var foundA, foundB *ranking.JobPopularityEntry
	for i := range popRankings {
		if popRankings[i].JobID == popJobA {
			foundA = &popRankings[i]
		}
		if popRankings[i].JobID == popJobB {
			foundB = &popRankings[i]
		}
	}
	if foundA == nil || foundB == nil {
		t.Fatalf("expected to find both %s and %s in rankings", popJobA, popJobB)
	}
	if foundA.TotalCount != 20 || foundA.MaleCount != 10 || foundA.FemaleCount != 10 {
		t.Errorf("jobA: expected total 20, male 10, female 10; got total %d, male %d, female %d", foundA.TotalCount, foundA.MaleCount, foundA.FemaleCount)
	}
	if foundB.TotalCount != 30 || foundB.MaleCount != 0 || foundB.FemaleCount != 30 {
		t.Errorf("jobB: expected total 30, male 0, female 30; got total %d, male %d, female %d", foundB.TotalCount, foundB.MaleCount, foundB.FemaleCount)
	}
	if foundB.Rank >= foundA.Rank {
		t.Errorf("expected jobB (30 pts) to outrank jobA (20 pts): rankB=%d, rankA=%d", foundB.Rank, foundA.Rank)
	}

	// === Test Snapshots ===
	snap := ranking.RankingSnapshot{
		RankingType:  ranking.RankingTypeMonsterKills,
		SnapshotData: `[{"rank":1,"character_id":"test"}]`,
		TotalCount:   1,
		CalculatedAt: now,
		UpdatedAt:    now,
	}
	if err := rankingRepo.SaveSnapshot(ctx, snap); err != nil {
		t.Fatalf("SaveSnapshot failed: %v", err)
	}

	gotSnap, err := rankingRepo.GetSnapshot(ctx, ranking.RankingTypeMonsterKills)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if gotSnap.SnapshotData != snap.SnapshotData || gotSnap.TotalCount != 1 {
		t.Fatalf("snapshot mismatch: %+v", gotSnap)
	}

	allSnaps, err := rankingRepo.GetAllSnapshots(ctx)
	if err != nil {
		t.Fatalf("GetAllSnapshots failed: %v", err)
	}
	if _, ok := allSnaps[ranking.RankingTypeMonsterKills]; !ok {
		t.Fatalf("expected monster_kills snapshot in all snapshots")
	}

	_, err = rankingRepo.GetSnapshot(ctx, ranking.RankingType("non_existent"))
	if err != ranking.ErrSnapshotNotFound {
		t.Fatalf("expected ErrSnapshotNotFound, got %v", err)
	}
}

func TestRankingRepository_GetActiveWeeklyJobChangeRanking_ExcludesBannedAndSystem_Integration(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "character_depots", "weekly_job_changes", "ranking_snapshots", "guilds", "guild_members")

	rankingRepo, err := NewRankingRepository(db, costume.NewMemoryCostumeRepository())
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	playerRepo, err := NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	now := time.Now().UTC()
	prefix := fmt.Sprintf("wjcban_%d_", time.Now().UnixNano()%1000000)

	// Active player + character
	activePlayer, err := coreplayer.New(prefix+"active", "password123", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := playerRepo.Save(ctx, activePlayer); err != nil {
		t.Fatal(err)
	}
	activeChar, err := corecharacter.NewWithOptions("ac1", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	activeChar.PlayerID = activePlayer.ID
	if err := charRepo.Save(ctx, activeChar); err != nil {
		t.Fatal(err)
	}

	// Soft-banned player + character with higher count
	bannedPlayer, err := coreplayer.New(prefix+"banned", "password123", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := playerRepo.Save(ctx, bannedPlayer); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE players SET banned_at = UTC_TIMESTAMP() WHERE id = ?`, bannedPlayer.ID); err != nil {
		t.Fatal(err)
	}
	bannedChar, err := corecharacter.NewWithOptions("bc1", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	bannedChar.PlayerID = bannedPlayer.ID
	if err := charRepo.Save(ctx, bannedChar); err != nil {
		t.Fatal(err)
	}

	// System player + character with highest count
	sysPlayer, err := coreplayer.New(prefix+"sys", "password123", now)
	if err != nil {
		t.Fatal(err)
	}
	sysPlayer.ID = coreplayer.SystemPlayerID
	if err := playerRepo.Save(ctx, sysPlayer); err != nil {
		t.Fatal(err)
	}
	sysChar, err := corecharacter.NewWithOptions("sc1", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	sysChar.PlayerID = coreplayer.SystemPlayerID
	if err := charRepo.Save(ctx, sysChar); err != nil {
		t.Fatal(err)
	}

	for _, row := range []struct {
		charID string
		count  int
	}{
		{activeChar.ID, 3},
		{bannedChar.ID, 10},
		{sysChar.ID, 20},
	} {
		if _, err := db.ExecContext(ctx, `INSERT INTO weekly_job_changes (character_id, change_count) VALUES (?, ?)`, row.charID, row.count); err != nil {
			t.Fatal(err)
		}
	}

	entries, total, err := rankingRepo.GetActiveWeeklyJobChangeRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetActiveWeeklyJobChangeRanking failed: %v", err)
	}
	if total != 1 || len(entries) != 1 {
		t.Fatalf("got total=%d entries=%+v, want total=1 with only active character", total, entries)
	}
	if entries[0].CharacterID != activeChar.ID || entries[0].Rank != 1 || entries[0].Score != 3 {
		t.Fatalf("entry[0] = %+v, want active character %s rank 1 score 3", entries[0], activeChar.ID)
	}
}
