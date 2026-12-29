package ranking_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/ranking"
)

func TestRankingServiceIntegration(t *testing.T) {
	db := database.CreateTestDatabase(t, "players", "characters", "character_alchemy", "job_popularity_stats", "ranking_snapshots", "legend_records", "guilds", "guild_members", "casino_accounts", "inventory_items", "character_activity")

	ctx := context.Background()

	rankingRepo, err := database.NewRankingRepository(db, costume.NewMemoryCostumeRepository())
	if err != nil {
		t.Fatal(err)
	}

	svc, err := ranking.NewService(rankingRepo, ranking.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Record job popularity and refresh all snapshots
	if err := svc.RecordJobPopularity(ctx, "job-01", "m", 15); err != nil {
		t.Fatalf("RecordJobPopularity male failed: %v", err)
	}
	if err := svc.RecordJobPopularity(ctx, "job-01", "f", 5); err != nil {
		t.Fatalf("RecordJobPopularity female failed: %v", err)
	}

	if err := svc.RefreshAllSnapshots(ctx); err != nil {
		t.Fatalf("RefreshAllSnapshots failed: %v", err)
	}

	pvpPage, err := svc.GetPvPVictoryRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetPvPVictoryRanking failed: %v", err)
	}
	if pvpPage.RankingType != ranking.RankingTypePvPVictory || !pvpPage.IsSnapshot {
		t.Errorf("expected pvp_victory snapshot page, got %+v", pvpPage)
	}

	helpPage, err := svc.GetHelperRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetHelperRanking failed: %v", err)
	}
	if helpPage.RankingType != ranking.RankingTypeHelper || !helpPage.IsSnapshot {
		t.Errorf("expected helper snapshot page, got %+v", helpPage)
	}

	mkPage, err := svc.GetMonsterKillsRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetMonsterKillsRanking failed: %v", err)
	}
	if mkPage.RankingType != ranking.RankingTypeMonsterKills || !mkPage.IsSnapshot {
		t.Errorf("expected monster_kills snapshot page, got %+v", mkPage)
	}

	maoPage, err := svc.GetMaoCountRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetMaoCountRanking failed: %v", err)
	}
	if maoPage.RankingType != ranking.RankingTypeMaoCount || !maoPage.IsSnapshot {
		t.Errorf("expected mao_count snapshot page, got %+v", maoPage)
	}

	heroPage, err := svc.GetHeroCountRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetHeroCountRanking failed: %v", err)
	}
	if heroPage.RankingType != ranking.RankingTypeHeroCount || !heroPage.IsSnapshot {
		t.Errorf("expected hero_count snapshot page, got %+v", heroPage)
	}

	jobPopPage, err := svc.GetJobPopularityRanking(ctx)
	if err != nil {
		t.Fatalf("GetJobPopularityRanking failed: %v", err)
	}
	if jobPopPage.RankingType != ranking.RankingTypeJobPopularity || !jobPopPage.IsSnapshot {
		t.Errorf("expected job_popularity snapshot page, got %+v", jobPopPage)
	}
	if len(jobPopPage.Entries) == 0 {
		t.Errorf("expected at least 1 job popularity entry")
	}
	var foundJob01 bool
	for _, e := range jobPopPage.Entries {
		if e.JobID == "job-01" {
			foundJob01 = true
			if e.TotalCount != 20 || e.MaleCount != 15 || e.FemaleCount != 5 {
				t.Errorf("expected job-01 counts (total 20, male 15, female 5), got total %d, male %d, female %d", e.TotalCount, e.MaleCount, e.FemaleCount)
			}
		}
	}
	if !foundJob01 {
		t.Errorf("expected job-01 in job popularity entries")
	}

	// 2. Snapshot retrieval
	snap, err := svc.GetSnapshot(ctx, ranking.RankingTypeMonsterKills)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if snap.RankingType != ranking.RankingTypeMonsterKills {
		t.Errorf("expected ranking type monster_kills, got %s", snap.RankingType)
	}

	allSnaps, err := svc.GetAllSnapshots(ctx)
	if err != nil {
		t.Fatalf("GetAllSnapshots failed: %v", err)
	}
	if len(allSnaps) < 8 {
		t.Errorf("expected at least 8 snapshots, got %d", len(allSnaps))
	}

	// 3b. Casino wins and Alchemy rankings
	casPage, err := svc.GetCasinoWinsRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetCasinoWinsRanking failed: %v", err)
	}
	if casPage.RankingType != ranking.RankingTypeCasinoWins || !casPage.IsSnapshot {
		t.Errorf("expected casino_wins snapshot page, got %+v", casPage)
	}

	alcPage, err := svc.GetAlchemyRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetAlchemyRanking failed: %v", err)
	}
	if alcPage.RankingType != ranking.RankingTypeAlchemy || !alcPage.IsSnapshot {
		t.Errorf("expected alchemy snapshot page, got %+v", alcPage)
	}

	// 3c. Weekly job changes and rotation
	weeklyDB, weeklyRepo := weeklyRotationDB(t)
	weeklySvc, err := ranking.NewService(weeklyRepo, ranking.WithTransactionProvider(database.NewTransactionProvider(weeklyDB)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := weeklySvc.RotateWeeklyJobChangeRanking(ctx); err != nil {
		t.Fatalf("RotateWeeklyJobChangeRanking failed: %v", err)
	}
	weeklyPage, err := weeklySvc.GetWeeklyJobChangeRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetWeeklyJobChangeRanking failed: %v", err)
	}
	if weeklyPage.RankingType != ranking.RankingTypeWeeklyJobChange {
		t.Errorf("expected weekly_job_change ranking type, got %s", weeklyPage.RankingType)
	}

	// 3d. Hall of Fame
	legends, err := svc.GetLegends(ctx)
	if err != nil {
		t.Fatalf("GetLegends failed: %v", err)
	}
	if len(legends) != 6 {
		t.Fatalf("expected 6 legend categories, got %d", len(legends))
	}
	legPage, err := svc.GetLegendCategory(ctx, ranking.LegendCategoryJobMastery)
	if err != nil {
		t.Fatalf("GetLegendCategory failed: %v", err)
	}
	if legPage.Category != ranking.LegendCategoryJobMastery {
		t.Errorf("expected comp_job category, got %s", legPage.Category)
	}

	// 4. Cold-start Service instance (clean in-memory cache) falls back to database snapshot
	freshSvc, err := ranking.NewService(rankingRepo, ranking.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}

	coldMKPage, err := freshSvc.GetMonsterKillsRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetMonsterKillsRanking (cold snapshot fallback) failed: %v", err)
	}
	if !coldMKPage.IsSnapshot {
		t.Errorf("expected IsSnapshot=true for cold start snapshot query")
	}
}

type interceptingRankingRepo struct {
	ranking.Repository
	onAfterGetActiveWeekly func()
}

func setWeeklyRotationDue(t *testing.T, db *sql.DB, repo *database.RankingRepository, due time.Time) {
	t.Helper()
	if err := database.RunInTx(context.Background(), db, func(ctx context.Context) error {
		if err := repo.LockWeeklyJobChangesForUpdate(ctx); err != nil {
			return err
		}
		return repo.SaveWeeklyRotationDue(ctx, due)
	}); err != nil {
		t.Fatal(err)
	}
}

func (r *interceptingRankingRepo) GetActiveWeeklyJobChangeRanking(ctx context.Context, limit, offset int) ([]ranking.CharacterRankingEntry, int, error) {
	entries, total, err := r.Repository.GetActiveWeeklyJobChangeRanking(ctx, limit, offset)
	if err == nil && r.onAfterGetActiveWeekly != nil {
		r.onAfterGetActiveWeekly()
	}
	return entries, total, err
}

func TestWeeklyJobChange_DeterministicInterleaving_RealDB(t *testing.T) {
	t.Parallel()
	db, rankingRepo := weeklyRotationDB(t)
	ctx := context.Background()

	// Create two test characters
	charA, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("WJCA_%d", time.Now().UnixNano()%100000))
	if err != nil {
		t.Fatal(err)
	}
	charB, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("WJCB_%d", time.Now().UnixNano()%100000))
	if err != nil {
		t.Fatal(err)
	}

	setWeeklyRotationDue(t, db, rankingRepo, weeklyIntegrationClock().Add(-time.Hour))

	// Record 2 initial job changes for charA before rotation starts
	baseSvc, err := ranking.NewService(rankingRepo, ranking.WithTransactionProvider(database.NewTransactionProvider(db)), ranking.WithNowFunc(weeklyIntegrationClock))
	if err != nil {
		t.Fatal(err)
	}
	if err := baseSvc.RecordJobChange(ctx, charA.ID, "job-01"); err != nil {
		t.Fatalf("RecordJobChange charA 1 failed: %v", err)
	}
	if err := baseSvc.RecordJobChange(ctx, charA.ID, "job-01"); err != nil {
		t.Fatalf("RecordJobChange charA 2 failed: %v", err)
	}

	readDone := make(chan struct{})
	resumeReset := make(chan struct{})
	var intercepted atomic.Bool

	interceptedRepo := &interceptingRankingRepo{
		Repository: rankingRepo,
		onAfterGetActiveWeekly: func() {
			if intercepted.CompareAndSwap(false, true) {
				close(readDone)
				<-resumeReset
			}
		},
	}

	rotSvc, err := ranking.NewService(interceptedRepo, ranking.WithTransactionProvider(database.NewTransactionProvider(db)), ranking.WithNowFunc(weeklyIntegrationClock))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Run RotateWeeklyJobChangeRanking in background goroutine.
	// It acquires LockWeeklyJobChangesForUpdate, reads active changes, and pauses on readDone.
	rotErr := make(chan error, 1)
	go func() {
		_, err := rotSvc.RotateWeeklyJobChangeRanking(ctx)
		rotErr <- err
	}()

	select {
	case <-readDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for active ranking read")
	}

	// 2. Concurrently record a job change for charB while rotation is paused between read and reset.
	// Because rotation holds LockWeeklyJobChangesForUpdate under its transaction,
	// this call MUST wait on the row lock and not finish until rotation commits!
	writerDone := make(chan error, 1)
	go func() {
		writerDone <- rotSvc.RecordJobChange(ctx, charB.ID, "job-01")
	}()

	// Verify that writer is blocked while rotation transaction holds the lock
	select {
	case err := <-writerDone:
		t.Fatalf("RecordJobChange completed prematurely while rotation held lock: %v", err)
	case <-time.After(150 * time.Millisecond):
		// Expected: writer is waiting for rotation lock to be released
	}

	// 3. Resume rotation: saves snapshot and executes ResetWeeklyJobChanges, then commits.
	close(resumeReset)

	select {
	case err := <-rotErr:
		if err != nil {
			t.Fatalf("RotateWeeklyJobChangeRanking failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for rotation to complete")
	}

	// 4. Now writer must unblock, write its increment into the new week, and complete successfully.
	select {
	case err := <-writerDone:
		if err != nil {
			t.Fatalf("RecordJobChange failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for RecordJobChange to complete after rotation")
	}

	// 5. Verify Invariants:
	// - Snapshot contains charA with count 1 (the first change of a week is uncounted), and charB is NOT in snapshot.
	snap, err := rotSvc.GetSnapshot(ctx, ranking.RankingTypeWeeklyJobChange)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	var snapEntries []ranking.CharacterRankingEntry
	if err := json.Unmarshal([]byte(snap.SnapshotData), &snapEntries); err != nil {
		t.Fatalf("unmarshal snapshot failed: %v", err)
	}

	var foundCharA, foundCharB bool
	for _, entry := range snapEntries {
		if entry.CharacterID == charA.ID {
			foundCharA = true
			if entry.Score != 1 {
				t.Fatalf("expected charA score 1 in snapshot, got %d", entry.Score)
			}
		}
		if entry.CharacterID == charB.ID {
			foundCharB = true
		}
	}
	if !foundCharA {
		t.Fatal("expected charA in frozen previous-week snapshot")
	}
	if foundCharB {
		t.Fatal("charB should NOT be in previous-week snapshot")
	}

	// - Active weekly job changes lists charB's first change with count 0, and charA has 0 rows (reset).
	activeEntries, total, err := rankingRepo.GetActiveWeeklyJobChangeRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetActiveWeeklyJobChangeRanking failed: %v", err)
	}
	if total != 1 || len(activeEntries) != 1 {
		t.Fatalf("expected exactly 1 active weekly entry for charB in new week, got total=%d, entries=%d", total, len(activeEntries))
	}
	if activeEntries[0].CharacterID != charB.ID || activeEntries[0].Score != 0 {
		t.Fatalf("unexpected active entry in new week: %+v", activeEntries[0])
	}
}

func TestWeeklyJobChange_ConcurrentRace_RealDB(t *testing.T) {
	t.Parallel()
	db, rankingRepo := weeklyRotationDB(t)
	ctx := context.Background()

	svc, err := ranking.NewService(rankingRepo, ranking.WithTransactionProvider(database.NewTransactionProvider(db)), ranking.WithNowFunc(weeklyIntegrationClock))
	if err != nil {
		t.Fatal(err)
	}

	for iter := 0; iter < 5; iter++ {
		setWeeklyRotationDue(t, db, rankingRepo, weeklyIntegrationClock().Add(-time.Hour))
		char, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("RaceWJC_%d_%d", iter, time.Now().UnixNano()%10000))
		if err != nil {
			t.Fatal(err)
		}

		err1, err2 := database.RunRace2(
			func() error {
				_, err := svc.RotateWeeklyJobChangeRanking(ctx)
				return err
			},
			func() error {
				return svc.RecordJobChange(ctx, char.ID, "job-01")
			},
		)

		if database.IsDeadlockError(err1) || database.IsDeadlockError(err2) {
			t.Fatalf("iter %d: DEADLOCK detected! err1=%v, err2=%v", iter, err1, err2)
		}
		if err1 != nil {
			t.Fatalf("iter %d: RotateWeeklyJobChangeRanking error: %v", iter, err1)
		}
		if err2 != nil {
			t.Fatalf("iter %d: RecordJobChange error: %v", iter, err2)
		}
	}
}

func TestWeeklyJobChange_ReRotationDoesNotOverwriteFinalizedSnapshot_RealDB(t *testing.T) {
	t.Parallel()
	db, rankingRepo := weeklyRotationDB(t)
	ctx := context.Background()

	char, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("ReRotWJC_%d", time.Now().UnixNano()%100000))
	if err != nil {
		t.Fatal(err)
	}

	svc, err := ranking.NewService(rankingRepo, ranking.WithTransactionProvider(database.NewTransactionProvider(db)), ranking.WithNowFunc(weeklyIntegrationClock))
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.RecordJobChange(ctx, char.ID, "job-01"); err != nil {
		t.Fatal(err)
	}

	setWeeklyRotationDue(t, db, rankingRepo, weeklyIntegrationClock().Add(-time.Hour))

	// 1. Initial rotation freezes 1 entry
	if _, err := svc.RotateWeeklyJobChangeRanking(ctx); err != nil {
		t.Fatalf("first RotateWeeklyJobChangeRanking failed: %v", err)
	}

	snap1, err := svc.GetSnapshot(ctx, ranking.RankingTypeWeeklyJobChange)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if snap1.TotalCount < 1 {
		t.Fatalf("expected snapshot total count >= 1, got %d", snap1.TotalCount)
	}

	// 2. Immediate re-rotation when active table is now empty
	if _, err := svc.RotateWeeklyJobChangeRanking(ctx); err != nil {
		t.Fatalf("second RotateWeeklyJobChangeRanking failed: %v", err)
	}

	// Acceptance criteria: rotation再実行で確定済み前週snapshotを空内容へ上書きしない
	snap2, err := svc.GetSnapshot(ctx, ranking.RankingTypeWeeklyJobChange)
	if err != nil {
		t.Fatalf("GetSnapshot after re-rotation failed: %v", err)
	}
	if snap2.TotalCount != snap1.TotalCount {
		t.Fatalf("expected snapshot count preserved (%d), got %d", snap1.TotalCount, snap2.TotalCount)
	}
	if snap2.CalculatedAt != snap1.CalculatedAt {
		t.Fatalf("expected snapshot CalculatedAt preserved (%v), got %v", snap1.CalculatedAt, snap2.CalculatedAt)
	}
}
