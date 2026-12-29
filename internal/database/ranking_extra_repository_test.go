package database

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/ranking"
)

func TestRankingExtraRepository_Integration(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "character_depots", "character_alchemy",
		"weekly_job_changes", "ranking_snapshots", "legend_records", "guilds", "guild_members", "character_profiles")

	rankingRepo, err := NewRankingRepository(db, costume.NewMemoryCostumeRepository())
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	prefix := fmt.Sprintf("rkx_%d_", time.Now().UnixNano()%1000000)

	// Base test player & fixture character
	p, err := CreateTestPlayer(ctx, db)
	if err != nil {
		t.Fatal(err)
	}

	cName := fmt.Sprintf("rx_%05d", time.Now().UnixNano()%100000)
	c, err := corecharacter.NewWithOptions(cName, "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.PlayerID = p.ID
	c.Level = 25
	c.Experience = 500
	c.CasinoWins = 15
	c.Color = "#123456"
	if err := charRepo.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	charID := c.ID

	// Seed characters that outrank the fixture by score or level.

	const numInterfering = 11
	levels := map[string]int{}
	for i := 0; i < numInterfering; i++ {
		intCharName := fmt.Sprintf("x%02d%05d", i, time.Now().UnixNano()%100000)
		intChar, err := corecharacter.NewWithOptions(intCharName, "job-01", "m", nil)
		if err != nil {
			t.Fatal(err)
		}
		interferePlayer, err := CreateTestPlayer(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		intChar.PlayerID = interferePlayer.ID
		// Mix of higher scores (> 15) and tied scores (15 with higher level 30 vs fixture's 25)
		if i%2 == 0 {
			intChar.CasinoWins = 20
			intChar.Level = 25
		} else {
			intChar.CasinoWins = 15
			intChar.Level = 30
		}
		if err := charRepo.Save(ctx, intChar); err != nil {
			t.Fatal(err)
		}
		intCharID := intChar.ID
		levels[intCharID] = intChar.Level

		// Seed interfering alchemy crafts ahead of fixture's 42 (crafts = 50)
		_, err = db.ExecContext(ctx, "INSERT INTO character_alchemy (character_id, total_crafts) VALUES (?, ?)", intCharID, 50)
		if err != nil {
			t.Fatalf("insert interfering alchemy failed: %v", err)
		}

		// Seed interfering weekly job changes ahead of fixture's 2 (change count = 5)
		_, err = db.ExecContext(ctx, "INSERT INTO weekly_job_changes (character_id, change_count) VALUES (?, ?)", intCharID, 5)
		if err != nil {
			t.Fatalf("insert interfering weekly job changes failed: %v", err)
		}
	}

	withoutCrafts, err := rankingRepo.GetAlchemyRanking(ctx, numInterfering+1)
	if err != nil {
		t.Fatal(err)
	}
	if len(withoutCrafts) != numInterfering+1 || withoutCrafts[numInterfering].CharacterID != charID || withoutCrafts[numInterfering].Score != 0 {
		t.Fatalf("expected fixture with no crafts to rank last with score 0, got %+v", withoutCrafts)
	}
	_, err = db.ExecContext(ctx, "INSERT INTO character_alchemy (character_id, total_crafts) VALUES (?, ?)", charID, 42)
	if err != nil {
		t.Fatalf("insert character_alchemy failed: %v", err)
	}

	for _, tc := range []struct {
		name  string
		query func(context.Context, int) ([]ranking.CharacterRankingEntry, error)
		score int64
	}{
		{"casino wins", rankingRepo.GetCasinoWinsRanking, 15},
		{"alchemy", rankingRepo.GetAlchemyRanking, 42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			top, err := tc.query(ctx, 10)
			if err != nil {
				t.Fatal(err)
			}
			if len(top) != 10 {
				t.Fatalf("got %d top entries, want 10", len(top))
			}
			for i, e := range top {
				if e.CharacterID == charID || e.Rank != i+1 {
					t.Fatalf("unexpected entry at position %d: %+v", i+1, e)
				}
				if i > 0 {
					prev := top[i-1]
					if prev.Score == e.Score && levels[prev.CharacterID] == levels[e.CharacterID] && prev.CharacterID > e.CharacterID {
						t.Fatalf("tied entries are out of ID order: %s, %s", prev.CharacterID, e.CharacterID)
					}
				}
			}
			all, err := tc.query(ctx, numInterfering+1)
			if err != nil {
				t.Fatal(err)
			}
			if len(all) != numInterfering+1 {
				t.Fatalf("got %d entries, want %d", len(all), numInterfering+1)
			}
			last := all[numInterfering]
			if last.CharacterID != charID || last.Score != tc.score || last.Rank != numInterfering+1 {
				t.Fatalf("unexpected last entry: %+v", last)
			}
		})
	}

	// 3. Weekly job changes (job_change.cgi add_week_ranking_job_change): the first
	// change lists count 0 with no values; later ones count and take the current values.
	weekly := func() ranking.CharacterRankingEntry {
		t.Helper()
		entries, _, err := rankingRepo.GetActiveWeeklyJobChangeRanking(ctx, 1, numInterfering)
		if err != nil || len(entries) != 1 || entries[0].CharacterID != charID || entries[0].Rank != numInterfering+1 {
			t.Fatalf("unexpected weekly job change entry: %+v %v", entries, err)
		}
		return entries[0]
	}
	if err := rankingRepo.IncrementJobChangeCount(ctx, charID, "job-03"); err != nil {
		t.Fatalf("IncrementJobChangeCount failed: %v", err)
	}
	if e := weekly(); e != (ranking.CharacterRankingEntry{Rank: numInterfering + 1, CharacterID: charID, CharacterName: c.Name}) {
		t.Fatalf("first change = %+v, want count 0 without guild, color or icon", e)
	}
	g, _, err := CreateTestGuildWithLeader(ctx, db, prefix+"wg", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO guild_members (guild_id, character_id, role, is_pending) VALUES (?, ?, 'member', FALSE)`, g.ID, charID); err != nil {
		t.Fatal(err)
	}
	if err := rankingRepo.IncrementJobChangeCount(ctx, charID, "job-04"); err != nil {
		t.Fatalf("second IncrementJobChangeCount failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE characters SET color = '#654321' WHERE id = ?`, charID); err != nil {
		t.Fatal(err)
	}
	if e := weekly(); e.Score != 1 || e.GuildName != g.Name || e.Color != c.Color || e.Icon != "job_4_m" || e.Message != "" {
		t.Fatalf("second change = %+v, want count 1 with the values at that change", e)
	}
	if _, err := db.ExecContext(ctx, `UPDATE characters SET color = ? WHERE id = ?`, c.Color, charID); err != nil {
		t.Fatal(err)
	}

	firstPageWJC, wjcTotal, err := rankingRepo.GetActiveWeeklyJobChangeRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetActiveWeeklyJobChangeRanking page 0 failed: %v", err)
	}
	if wjcTotal < numInterfering+1 {
		t.Fatalf("expected weekly job change total >= %d, got %d", numInterfering+1, wjcTotal)
	}
	for _, entry := range firstPageWJC {
		if entry.CharacterID == charID {
			t.Fatalf("expected fixture %s to be pushed past first page in weekly job changes", charID)
		}
	}

	// Verify that a failed rotation restores the active counts.
	errRollback := errors.New("rollback weekly reset")
	err = RunInTx(ctx, db, func(txCtx context.Context) error {
		if err := rankingRepo.ResetWeeklyJobChanges(txCtx); err != nil {
			return fmt.Errorf("ResetWeeklyJobChanges failed: %w", err)
		}
		wjcAfter, wjcTotalAfter, err := rankingRepo.GetActiveWeeklyJobChangeRanking(txCtx, 10, 0)
		if err != nil {
			return fmt.Errorf("GetActiveWeeklyJobChangeRanking after reset failed: %w", err)
		}
		if wjcTotalAfter != 0 || len(wjcAfter) != 0 {
			return fmt.Errorf("expected 0 active weekly job changes after reset in transaction, got %d", wjcTotalAfter)
		}
		return errRollback
	})
	if err != nil && !errors.Is(err, errRollback) {
		t.Fatalf("isolated ResetWeeklyJobChanges assertion failed: %v", err)
	}

	wjcRestored, _, err := rankingRepo.GetActiveWeeklyJobChangeRanking(ctx, 1, numInterfering)
	if err != nil {
		t.Fatal(err)
	}
	if len(wjcRestored) != 1 || wjcRestored[0].CharacterID != charID || wjcRestored[0].Score != 1 {
		t.Fatalf("fixture missing or changed after rollback: %+v", wjcRestored)
	}

	// 4. Test Hall of Fame (legend_records)
	legendEntry := ranking.LegendEntry{
		Category:      ranking.LegendCategoryJobMastery,
		CharacterID:   charID,
		CharacterName: prefix + "Legend",
		GuildName:     "Champions",
		Color:         "#00ff00",
		Icon:          "champ.png",
		Message:       "Master of all jobs!",
		InductedAt:    now,
	}

	newlyInducted, err := rankingRepo.RecordLegend(ctx, legendEntry)
	if err != nil {
		t.Fatalf("RecordLegend failed: %v", err)
	}
	if !newlyInducted {
		t.Fatal("expected newlyInducted to be true")
	}

	// Duplicate prevention
	dupInducted, err := rankingRepo.RecordLegend(ctx, legendEntry)
	if err != nil {
		t.Fatalf("duplicate RecordLegend failed: %v", err)
	}
	if dupInducted {
		t.Fatal("expected duplicate RecordLegend to return false")
	}

	// Query inductees
	inductees, err := rankingRepo.GetLegendInductees(ctx, ranking.LegendCategoryJobMastery)
	if err != nil {
		t.Fatalf("GetLegendInductees failed: %v", err)
	}
	foundLegend := false
	for _, ind := range inductees {
		if ind.CharacterID == charID {
			foundLegend = true
			if ind.CharacterName != prefix+"Legend" || ind.GuildName != "Champions" {
				t.Fatalf("unexpected legend details: %+v", ind)
			}
			break
		}
	}
	if !foundLegend {
		t.Fatalf("legend record for %s not found in inductees", charID)
	}

	// Query category counts
	counts, err := rankingRepo.GetLegendCategoryCounts(ctx)
	if err != nil {
		t.Fatalf("GetLegendCategoryCounts failed: %v", err)
	}
	if counts[ranking.LegendCategoryJobMastery] < 1 {
		t.Fatalf("expected comp_job count >= 1, got %d", counts[ranking.LegendCategoryJobMastery])
	}

	// 5. Test auto-enrichment when profile fields are omitted in LegendEntry
	if _, err := db.ExecContext(ctx, `UPDATE characters SET job_id = 'job-12', gender = 'f', login_message = 'Hello Hall!' WHERE id = ?`, charID); err != nil {
		t.Fatalf("update character login_message failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO character_profiles (character_id, avatar_url, aura_effect)
		VALUES (?, 'https://i.imgur.com/abc12.gif', 2)
		ON DUPLICATE KEY UPDATE avatar_url = VALUES(avatar_url)
	`, charID); err != nil {
		t.Fatalf("insert character_profiles failed: %v", err)
	}
	minimalEntry := ranking.LegendEntry{
		Category:    ranking.LegendCategoryMonsterMastery,
		CharacterID: charID,
	}
	newlyInductedMin, err := rankingRepo.RecordLegend(ctx, minimalEntry)
	if err != nil {
		t.Fatalf("RecordLegend with minimalEntry failed: %v", err)
	}
	if !newlyInductedMin {
		t.Fatal("expected newlyInductedMin to be true")
	}
	monInductees, err := rankingRepo.GetLegendInductees(ctx, ranking.LegendCategoryMonsterMastery)
	if err != nil {
		t.Fatalf("GetLegendInductees for comp_mon failed: %v", err)
	}
	foundMon := false
	for _, ind := range monInductees {
		if ind.CharacterID == charID {
			foundMon = true
			if ind.CharacterName != c.Name || ind.Color != c.Color || ind.Icon != "job_12_f" || ind.Message != "Hello Hall!" {
				t.Fatalf("expected auto-enriched name/color/icon/message %s/%s/job_12_f/Hello Hall!, got %s/%s/%s/%s",
					c.Name, c.Color, ind.CharacterName, ind.Color, ind.Icon, ind.Message)
			}
			break
		}
	}
	if !foundMon {
		t.Fatalf("legend record for minimal entry %s not found", charID)
	}
}

func TestRankingRepository_GetLegendInductees_NewestFirst(t *testing.T) {
	t.Parallel()
	db := CreateTestDatabase(t, "players", "characters", "character_depots", "legend_records", "guilds", "guild_members")

	rankingRepo, err := NewRankingRepository(db, costume.NewMemoryCostumeRepository())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	earlier, err := CreateTestCharacter(ctx, db, "LegEarlier")
	if err != nil {
		t.Fatal(err)
	}
	sameFirst, err := CreateTestCharacter(ctx, db, "LegSame1")
	if err != nil {
		t.Fatal(err)
	}
	sameSecond, err := CreateTestCharacter(ctx, db, "LegSame2")
	if err != nil {
		t.Fatal(err)
	}

	t0 := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	t1 := time.Date(2026, 9, 2, 10, 0, 0, 0, time.UTC)

	for _, entry := range []ranking.LegendEntry{
		{
			Category:      ranking.LegendCategoryJobMastery,
			CharacterID:   earlier.ID,
			CharacterName: earlier.Name,
			Color:         "#ffffff",
			Icon:          "job_01_m",
			Message:       "first",
			InductedAt:    t0,
		},
		{
			Category:      ranking.LegendCategoryJobMastery,
			CharacterID:   sameFirst.ID,
			CharacterName: sameFirst.Name,
			Color:         "#ffffff",
			Icon:          "job_01_m",
			Message:       "second",
			InductedAt:    t1,
		},
		{
			Category:      ranking.LegendCategoryJobMastery,
			CharacterID:   sameSecond.ID,
			CharacterName: sameSecond.Name,
			Color:         "#ffffff",
			Icon:          "job_01_m",
			Message:       "third",
			InductedAt:    t1,
		},
	} {
		if ok, err := rankingRepo.RecordLegend(ctx, entry); err != nil || !ok {
			t.Fatalf("RecordLegend(%s) failed: ok=%v err=%v", entry.CharacterID, ok, err)
		}
	}

	inductees, err := rankingRepo.GetLegendInductees(ctx, ranking.LegendCategoryJobMastery)
	if err != nil {
		t.Fatalf("GetLegendInductees failed: %v", err)
	}
	if len(inductees) != 3 {
		t.Fatalf("expected 3 inductees, got %d", len(inductees))
	}
	wantOrder := []string{sameSecond.ID, sameFirst.ID, earlier.ID}
	for i, wantID := range wantOrder {
		if inductees[i].CharacterID != wantID {
			t.Fatalf("index %d: expected %s, got %s (full order: %s, %s, %s)",
				i, wantID, inductees[i].CharacterID,
				inductees[0].CharacterID, inductees[1].CharacterID, inductees[2].CharacterID)
		}
	}
	if inductees[0].ID <= inductees[1].ID {
		t.Fatalf("expected equal-timestamp tie-break by higher ID: %d <= %d", inductees[0].ID, inductees[1].ID)
	}
}
